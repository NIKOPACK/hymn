import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type { ApprovalDecision, ApprovalRequest } from "../../api/types.ts";
import { CheckIcon, CloseIcon, LockIcon } from "../../shared/ui/Icons.tsx";
import { formatCountdownMmSs } from "../../shared/time.ts";

interface HighRiskApprovalOverlayProps {
  teamId: string;
  approval: ApprovalRequest | null;
  onDismiss: (approvalId: string) => void;
}

export function HighRiskApprovalOverlay({
  teamId,
  approval,
  onDismiss,
}: HighRiskApprovalOverlayProps) {
  const queryClient = useQueryClient();
  const [nowMs, setNowMs] = useState(() => Date.now());
  const [decisionError, setDecisionError] = useState<string | null>(null);

  useEffect(() => {
    if (approval === null) {
      return;
    }
    const timer = window.setInterval(() => {
      setNowMs(Date.now());
    }, 1000);
    return () => {
      window.clearInterval(timer);
    };
  }, [approval]);

  const decideMutation = useMutation({
    mutationFn: async (vars: {
      approvalId: string;
      decision: ApprovalDecision;
    }) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/approvals/{approvalId}/decide",
        {
          params: { path: { teamId, approvalId: vars.approvalId } },
          body: { decision: vars.decision },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to submit approval decision"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setDecisionError(null);
      void queryClient.invalidateQueries({ queryKey: ["team-approvals", teamId] });
      void queryClient.invalidateQueries({ queryKey: ["team-triage", teamId] });
      void queryClient.invalidateQueries({ queryKey: ["proxy-audit", teamId] });
    },
    onError: (err) => {
      setDecisionError(
        extractApiErrorMessage(err, "Failed to submit approval decision"),
      );
    },
  });

  if (approval === null) {
    return null;
  }

  const countdown = formatCountdownMmSs(approval.expiresAt, nowMs);
  const harnessLabel =
    approval.requesterHarness !== "" ? approval.requesterHarness : "manual";

  return (
    <section
      role="region"
      aria-label="High-risk approval request"
      className="fixed bottom-16 right-5 z-30 w-96 max-w-[calc(100vw-2.5rem)] border border-amber-800/70 bg-zinc-950 p-3.5 text-xs text-zinc-100"
    >
      <div className="flex items-center justify-between gap-2 border-b border-zinc-800/80 pb-2">
        <div className="flex items-center gap-1.5 font-medium text-amber-300">
          <LockIcon className="h-3.5 w-3.5 shrink-0" />
          <span>High-risk approval required</span>
        </div>
        <div className="flex items-center gap-2">
          <span
            data-testid="overlay-countdown"
            className={`font-mono text-[11px] tabular-nums ${
              countdown.expired ? "text-red-400" : "text-amber-300"
            }`}
          >
            {countdown.expired ? "expired" : `${countdown.label} auto-deny`}
          </span>
          <button
            type="button"
            aria-label="Dismiss approval overlay"
            onClick={() => {
              onDismiss(approval.id);
            }}
            className="flex h-5 w-5 items-center justify-center text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100"
          >
            <CloseIcon className="h-3.5 w-3.5" />
          </button>
        </div>
      </div>

      <div className="mt-2.5 space-y-1.5">
        <div className="flex items-center justify-between gap-2 text-[11px] text-zinc-400">
          <span className="truncate">
            {approval.requesterName !== "" ? approval.requesterName : "Member"} ·{" "}
            <span className="font-mono text-zinc-300">{harnessLabel}</span>
          </span>
          <span className="shrink-0 font-mono uppercase text-zinc-500">
            {approval.kind}
          </span>
        </div>
        <div className="truncate font-mono text-[11px] text-zinc-300">
          {approval.resourceName} · {approval.permissionNodePath}
        </div>
        <pre className="max-h-24 overflow-x-auto whitespace-pre-wrap border border-zinc-800/90 bg-zinc-900/50 px-2.5 py-2 font-mono text-[11px] text-zinc-100">
          {approval.actionSummary}
        </pre>
      </div>

      {decisionError !== null && (
        <p role="alert" className="mt-2 text-[11px] text-red-400">
          {decisionError}
        </p>
      )}

      <div className="mt-3 flex items-center justify-end gap-2">
        <button
          type="button"
          disabled={decideMutation.isPending || countdown.expired}
          onClick={() => {
            decideMutation.mutate({
              approvalId: approval.id,
              decision: "reject",
            });
          }}
          className="border border-red-900/70 px-2.5 py-1 text-[11px] text-red-300 hover:bg-red-950/30 disabled:opacity-50"
        >
          Reject
        </button>
        <button
          type="button"
          disabled={decideMutation.isPending || countdown.expired}
          onClick={() => {
            decideMutation.mutate({
              approvalId: approval.id,
              decision: "approve",
            });
          }}
          className="inline-flex items-center gap-1 border border-emerald-700/80 bg-emerald-950/50 px-2.5 py-1 text-[11px] font-medium text-emerald-200 hover:bg-emerald-900/50 disabled:opacity-50"
        >
          <CheckIcon className="h-3 w-3" />
          <span>Approve Once</span>
        </button>
      </div>
    </section>
  );
}
