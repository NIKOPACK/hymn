import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type {
  ApprovalDecision,
  ApprovalExecutionResponse,
  ApprovalRequest,
  ReleaseDecision,
  RuleProposalDecision,
  TriageInboxItem,
  TriageInboxItemKind,
} from "../../api/types.ts";
import {
  BellIcon,
  BotIcon,
  BugIcon,
  CameraIcon,
  CheckIcon,
  CloseIcon,
  FileCheckIcon,
  FileTextIcon,
  LockIcon,
  PlayIcon,
  RefreshIcon,
  ShieldIcon,
} from "../../shared/ui/Icons.tsx";
import { formatCountdownMmSs } from "../../shared/time.ts";

interface TriageInboxDrawerProps {
  open: boolean;
  teamId: string;
  teamName: string;
  items: ReadonlyArray<TriageInboxItem>;
  approvals: ReadonlyArray<ApprovalRequest>;
  isLoading: boolean;
  errorMessage: string | null;
  onRefresh: () => void;
  onNavigateDesk: () => void;
  onOpenBugDetail: (bugId: string) => void;
  onClose: () => void;
}

function renderKindIcon(kind: TriageInboxItemKind) {
  switch (kind) {
    case "approval":
      return <LockIcon className="h-3.5 w-3.5 text-amber-300" />;
    case "snapshot":
      return <CameraIcon className="h-3.5 w-3.5 text-zinc-300" />;
    case "bug":
      return <BugIcon className="h-3.5 w-3.5 text-red-300" />;
    case "rule_proposal":
      return <FileTextIcon className="h-3.5 w-3.5 text-zinc-200" />;
    case "release_gate":
      return <FileCheckIcon className="h-3.5 w-3.5 text-amber-300" />;
    default:
      return <ShieldIcon className="h-3.5 w-3.5 text-zinc-400" />;
  }
}

function triageItemKey(item: TriageInboxItem): string {
  return `${item.kind}:${item.targetId}`;
}

export function TriageInboxDrawer({
  open,
  teamId,
  teamName,
  items,
  approvals,
  isLoading,
  errorMessage,
  onRefresh,
  onNavigateDesk,
  onOpenBugDetail,
  onClose,
}: TriageInboxDrawerProps) {
  const queryClient = useQueryClient();
  const [selectedItemKey, setSelectedItemKey] = useState<string | null>(null);
  const [nowMs, setNowMs] = useState(() => Date.now());
  const [actionError, setActionError] = useState<string | null>(null);
  const [lastExecResult, setLastExecResult] =
    useState<ApprovalExecutionResponse | null>(null);

  const approvalsById = useMemo(
    () => new Map(approvals.map((a) => [a.id, a])),
    [approvals],
  );

  const hasExpiringItems = useMemo(
    () => items.some((it) => it.expiresAt !== undefined),
    [items],
  );
  const hasRuleProposals = useMemo(
    () => items.some((it) => it.kind === "rule_proposal"),
    [items],
  );

  const ruleProposalsQuery = useQuery({
    queryKey: ["rule-proposals", teamId],
    enabled: open && hasRuleProposals,
    queryFn: async () => {
      const res = await apiClient.GET(
        "/api/v1/teams/{teamId}/rule-proposals",
        {
          params: { path: { teamId } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load rule proposals"),
        );
      }
      return res.data.items;
    },
  });

  const proposalsById = useMemo(
    () => new Map((ruleProposalsQuery.data ?? []).map((p) => [p.id, p])),
    [ruleProposalsQuery.data],
  );

  useEffect(() => {
    if (!open || !hasExpiringItems) {
      return;
    }
    const timer = window.setInterval(() => {
      setNowMs(Date.now());
    }, 1000);
    return () => {
      window.clearInterval(timer);
    };
  }, [hasExpiringItems, open]);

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
          extractApiErrorMessage(res.error, "Failed to decide approval"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setActionError(null);
      void queryClient.invalidateQueries({ queryKey: ["team-approvals", teamId] });
      void queryClient.invalidateQueries({ queryKey: ["team-triage", teamId] });
      void queryClient.invalidateQueries({ queryKey: ["proxy-audit", teamId] });
    },
    onError: (err) => {
      setActionError(extractApiErrorMessage(err, "Failed to decide approval"));
    },
  });

  const executeMutation = useMutation({
    mutationFn: async (approvalId: string) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/approvals/{approvalId}/execute",
        {
          params: { path: { teamId, approvalId } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to execute approved action"),
        );
      }
      return res.data;
    },
    onSuccess: (data) => {
      setActionError(null);
      setLastExecResult(data);
      void queryClient.invalidateQueries({ queryKey: ["team-approvals", teamId] });
      void queryClient.invalidateQueries({ queryKey: ["team-triage", teamId] });
      void queryClient.invalidateQueries({ queryKey: ["proxy-audit", teamId] });
    },
    onError: (err) => {
      setActionError(
        extractApiErrorMessage(err, "Failed to execute approved action"),
      );
    },
  });

  const decideRuleProposalMutation = useMutation({
    mutationFn: async (vars: {
      proposalId: string;
      decision: RuleProposalDecision;
    }) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/rule-proposals/{proposalId}/decide",
        {
          params: { path: { teamId, proposalId: vars.proposalId } },
          body: { decision: vars.decision },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to decide rule proposal"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setActionError(null);
      void queryClient.invalidateQueries({ queryKey: ["team-triage", teamId] });
      void queryClient.invalidateQueries({
        queryKey: ["rule-proposals", teamId],
      });
    },
    onError: (err) => {
      setActionError(
        extractApiErrorMessage(err, "Failed to decide rule proposal"),
      );
    },
  });

  const decideReleaseMutation = useMutation({
    mutationFn: async (vars: {
      releaseId: string;
      decision: ReleaseDecision;
    }) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/releases/{releaseId}/decide",
        {
          params: { path: { teamId, releaseId: vars.releaseId } },
          body: { decision: vars.decision },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to decide release gate"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setActionError(null);
      void queryClient.invalidateQueries({ queryKey: ["team-triage", teamId] });
      void queryClient.invalidateQueries({
        queryKey: ["team-releases", teamId],
      });
      void queryClient.invalidateQueries({
        queryKey: ["team-pipelines", teamId],
      });
    },
    onError: (err) => {
      setActionError(
        extractApiErrorMessage(err, "Failed to decide release gate"),
      );
    },
  });

  const boundedIndex = useMemo(() => {
    if (items.length === 0) {
      return -1;
    }
    if (selectedItemKey !== null) {
      return items.findIndex((it) => triageItemKey(it) === selectedItemKey);
    }
    return 0;
  }, [items, selectedItemKey]);

  useEffect(() => {
    if (!open || isLoading || errorMessage !== null || items.length === 0) {
      return;
    }
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.metaKey || event.ctrlKey || event.altKey) {
        return;
      }
      if (
        event.target instanceof HTMLElement &&
        (event.target.isContentEditable ||
          ["input", "textarea", "select"].includes(
            event.target.tagName.toLowerCase(),
          ))
      ) {
        return;
      }
      if (event.key === "ArrowDown") {
        event.preventDefault();
        const nextIdx =
          boundedIndex < 0 ? 0 : Math.min(items.length - 1, boundedIndex + 1);
        const nextItem = items[nextIdx];
        if (nextItem !== undefined) {
          setSelectedItemKey(triageItemKey(nextItem));
        }
        return;
      }
      if (event.key === "ArrowUp") {
        event.preventDefault();
        const prevIdx =
          boundedIndex < 0 ? 0 : Math.max(0, boundedIndex - 1);
        const prevItem = items[prevIdx];
        if (prevItem !== undefined) {
          setSelectedItemKey(triageItemKey(prevItem));
        }
        return;
      }
      const activeItem = boundedIndex >= 0 ? items[boundedIndex] : undefined;
      if (activeItem === undefined) {
        return;
      }
      if (event.key === "3" && activeItem.kind === "approval") {
        const ar = approvalsById.get(activeItem.targetId);
        const expiresMs = ar !== undefined ? Date.parse(ar.expiresAt) : NaN;
        const isExpired = Number.isFinite(expiresMs) && expiresMs <= Date.now();
        if (ar?.canDecide && !isExpired && !decideMutation.isPending) {
          event.preventDefault();
          decideMutation.mutate({
            approvalId: ar.id,
            decision: "approve",
          });
        }
        return;
      }
      if (event.key === "3" && activeItem.kind === "rule_proposal") {
        if (activeItem.canApprove && !decideRuleProposalMutation.isPending) {
          event.preventDefault();
          decideRuleProposalMutation.mutate({
            proposalId: activeItem.targetId,
            decision: "accept",
          });
        }
        return;
      }
      if (event.key === "3" && activeItem.kind === "release_gate") {
        if (activeItem.canApprove && !decideReleaseMutation.isPending) {
          event.preventDefault();
          decideReleaseMutation.mutate({
            releaseId: activeItem.targetId,
            decision: "approve",
          });
        }
        return;
      }
      if (event.key === "1") {
        if (activeItem.kind === "snapshot") {
          event.preventDefault();
          onNavigateDesk();
          onClose();
        } else if (activeItem.kind === "bug") {
          event.preventDefault();
          onOpenBugDetail(activeItem.targetId);
        }
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => {
      window.removeEventListener("keydown", handleKeyDown);
    };
  }, [
    approvalsById,
    boundedIndex,
    decideMutation,
    decideReleaseMutation,
    decideRuleProposalMutation,
    errorMessage,
    isLoading,
    items,
    onClose,
    onNavigateDesk,
    onOpenBugDetail,
    open,
  ]);

  if (!open) {
    return null;
  }

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Triage inbox"
      className="fixed inset-0 z-40 flex justify-end bg-black/55"
      onClick={onClose}
    >
      <div
        className="flex h-full w-full max-w-xl flex-col border-l border-zinc-800 bg-zinc-950 text-zinc-100"
        onClick={(e) => {
          e.stopPropagation();
        }}
      >
        <header className="flex items-center justify-between border-b border-zinc-800/80 px-5 py-3.5">
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <BellIcon className="h-4 w-4 shrink-0 text-zinc-200" />
              <h2 className="text-[15px] font-semibold tracking-tight text-zinc-100">
                Triage Inbox ({String(items.length)})
              </h2>
            </div>
            <p className="mt-0.5 font-mono text-[11px] text-zinc-500">
              {teamName} · ArrowUp/Down · 1 Open · 3 Approve
            </p>
          </div>

          <div className="flex items-center gap-1.5">
            <button
              type="button"
              aria-label="Refresh triage inbox"
              onClick={onRefresh}
              className="flex h-7 w-7 items-center justify-center border border-zinc-800 text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100"
            >
              <RefreshIcon className="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              aria-label="Close triage inbox"
              onClick={onClose}
              className="flex h-7 w-7 items-center justify-center text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100"
            >
              <CloseIcon className="h-4 w-4" />
            </button>
          </div>
        </header>

        <div className="flex-1 space-y-3 overflow-y-auto px-5 py-4 text-xs">
          {actionError !== null && (
            <p
              role="alert"
              className="border border-red-900/70 bg-red-950/30 px-3 py-2 text-red-300"
            >
              {actionError}
            </p>
          )}

          {ruleProposalsQuery.isError && (
            <p
              role="alert"
              className="border border-red-900/70 bg-red-950/30 px-3 py-2 text-red-300"
            >
              {extractApiErrorMessage(
                ruleProposalsQuery.error,
                "Failed to load rule proposals",
              )}
            </p>
          )}

          {lastExecResult !== null && (
            <div className="border border-emerald-800/70 bg-emerald-950/25 px-3 py-2 font-mono text-[11px] text-emerald-300">
              Executed {lastExecResult.approval.kind} ·{" "}
              {lastExecResult.approval.executionStatus || "unknown"}
            </div>
          )}

          {isLoading ? (
            <p className="text-zinc-500">Loading triage queue...</p>
          ) : errorMessage !== null ? (
            <p role="alert" className="text-red-400">
              {errorMessage}
            </p>
          ) : items.length === 0 ? (
            <div className="border border-zinc-800/70 bg-zinc-900/20 px-4 py-6 text-center text-zinc-500">
              Queue clear. No pending approvals, handoff snapshots, or open bugs.
            </div>
          ) : (
            <ul className="divide-y divide-zinc-900 border border-zinc-800/80">
              {items.map((item, idx) => {
                const approval =
                  item.kind === "approval"
                    ? approvalsById.get(item.targetId)
                    : undefined;
                const proposal =
                  item.kind === "rule_proposal"
                    ? proposalsById.get(item.targetId)
                    : undefined;
                const proposalTargetFile =
                  proposal?.targetFile ??
                  item.title.replace(/^Rule proposal ·\s*/i, "");
                const proposalSummary = proposal?.summary ?? item.subtitle;
                const countdown =
                  item.expiresAt !== undefined
                    ? formatCountdownMmSs(item.expiresAt, nowMs)
                    : null;
                const isSelected = idx === boundedIndex;
                return (
                  <li
                    key={item.id}
                    onClick={() => {
                      setSelectedItemKey(triageItemKey(item));
                    }}
                    className={`space-y-2 px-3.5 py-3 transition-colors ${
                      isSelected ? "bg-zinc-900/45" : "bg-transparent"
                    }`}
                  >
                    <div className="flex items-start justify-between gap-3">
                      <div className="flex min-w-0 items-center gap-2">
                        {renderKindIcon(item.kind)}
                        <span className="truncate font-medium text-zinc-100">
                          {item.title}
                        </span>
                      </div>

                      <div className="flex shrink-0 items-center gap-2">
                        {countdown !== null && (
                          <span
                            className={`font-mono text-[11px] tabular-nums ${
                              countdown.expired
                                ? "text-red-400"
                                : "text-amber-300"
                            }`}
                          >
                            {countdown.expired ? "expired" : countdown.label}
                          </span>
                        )}
                        <span className="border border-zinc-800 bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300">
                          {item.status}
                        </span>
                      </div>
                    </div>

                    <div className="truncate text-[11px] text-zinc-400">
                      {item.subtitle}
                      {item.resourcePath !== undefined && item.resourcePath !== ""
                        ? ` · ${item.resourcePath}`
                        : ""}
                    </div>

                    {approval !== undefined && (
                      <pre className="max-h-24 overflow-x-auto whitespace-pre-wrap border border-zinc-800/80 bg-zinc-950 px-2.5 py-1.5 font-mono text-[11px] text-zinc-200">
                        {approval.actionSummary}
                      </pre>
                    )}

                    {item.kind === "rule_proposal" && (
                      <div className="space-y-1 border border-zinc-800/80 bg-zinc-950 px-2.5 py-1.5 text-[11px]">
                        <div className="flex items-center gap-1.5 font-mono text-zinc-200">
                          <BotIcon className="h-3 w-3 shrink-0 text-zinc-400" />
                          <span>{proposalTargetFile}</span>
                        </div>
                        <p className="text-zinc-400">{proposalSummary}</p>
                        {proposal !== undefined &&
                          proposal.diffSnippet !== "" && (
                            <pre className="max-h-20 overflow-x-auto whitespace-pre-wrap border-t border-zinc-900 pt-1 font-mono text-[10px] text-zinc-300">
                              {proposal.diffSnippet}
                            </pre>
                          )}
                      </div>
                    )}

                    <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
                      <span className="font-mono text-[11px] text-zinc-500">
                        {item.actionHint}
                      </span>

                      <div className="flex items-center gap-2">
                        {item.kind === "approval" &&
                          approval !== undefined &&
                          approval.canDecide &&
                          !(countdown?.expired ?? false) && (
                            <>
                              <button
                                type="button"
                                disabled={decideMutation.isPending}
                                onClick={(e) => {
                                  e.stopPropagation();
                                  decideMutation.mutate({
                                    approvalId: approval.id,
                                    decision: "reject",
                                  });
                                }}
                                className="border border-red-900/70 px-2 py-1 text-[11px] text-red-300 hover:bg-red-950/30 disabled:opacity-50"
                              >
                                Reject
                              </button>
                              <button
                                type="button"
                                disabled={decideMutation.isPending}
                                onClick={(e) => {
                                  e.stopPropagation();
                                  decideMutation.mutate({
                                    approvalId: approval.id,
                                    decision: "approve",
                                  });
                                }}
                                className="inline-flex items-center gap-1 border border-emerald-700/80 bg-emerald-950/50 px-2 py-1 text-[11px] font-medium text-emerald-200 hover:bg-emerald-900/50 disabled:opacity-50"
                              >
                                <CheckIcon className="h-3 w-3" />
                                <span>Approve Once</span>
                              </button>
                            </>
                          )}

                        {item.kind === "approval" &&
                          approval !== undefined &&
                          approval.canExecute &&
                          !(countdown?.expired ?? false) && (
                            <button
                              type="button"
                              disabled={executeMutation.isPending}
                              onClick={(e) => {
                                e.stopPropagation();
                                executeMutation.mutate(approval.id);
                              }}
                              className="inline-flex items-center gap-1 border border-zinc-700 bg-zinc-100 px-2.5 py-1 text-[11px] font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                            >
                              <PlayIcon className="h-3 w-3" />
                              <span>Run Approved</span>
                            </button>
                          )}

                        {item.kind === "snapshot" && (
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation();
                              onNavigateDesk();
                              onClose();
                            }}
                            className="border border-zinc-800 px-2 py-1 text-[11px] text-zinc-200 hover:bg-zinc-900"
                          >
                            Open My Desk
                          </button>
                        )}

                        {item.kind === "bug" && (
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation();
                              onOpenBugDetail(item.targetId);
                            }}
                            className="border border-zinc-800 px-2 py-1 text-[11px] text-zinc-200 hover:bg-zinc-900"
                          >
                            Inspect Bug
                          </button>
                        )}

                        {item.kind === "rule_proposal" && item.canApprove && (
                          <>
                            <button
                              type="button"
                              disabled={decideRuleProposalMutation.isPending}
                              onClick={(e) => {
                                e.stopPropagation();
                                decideRuleProposalMutation.mutate({
                                  proposalId: item.targetId,
                                  decision: "reject",
                                });
                              }}
                              className="border border-red-900/70 px-2 py-1 text-[11px] text-red-300 hover:bg-red-950/30 disabled:opacity-50"
                            >
                              Reject
                            </button>
                            <button
                              type="button"
                              disabled={decideRuleProposalMutation.isPending}
                              onClick={(e) => {
                                e.stopPropagation();
                                decideRuleProposalMutation.mutate({
                                  proposalId: item.targetId,
                                  decision: "accept",
                                });
                              }}
                              className="inline-flex items-center gap-1 border border-emerald-700/80 bg-emerald-950/50 px-2 py-1 text-[11px] font-medium text-emerald-200 hover:bg-emerald-900/50 disabled:opacity-50"
                            >
                              <CheckIcon className="h-3 w-3" />
                              <span>Accept</span>
                            </button>
                          </>
                        )}

                        {item.kind === "release_gate" && item.canApprove && (
                          <>
                            <button
                              type="button"
                              disabled={decideReleaseMutation.isPending}
                              onClick={(e) => {
                                e.stopPropagation();
                                decideReleaseMutation.mutate({
                                  releaseId: item.targetId,
                                  decision: "reject",
                                });
                              }}
                              className="border border-red-900/70 px-2 py-1 text-[11px] text-red-300 hover:bg-red-950/30 disabled:opacity-50"
                            >
                              Reject
                            </button>
                            <button
                              type="button"
                              disabled={decideReleaseMutation.isPending}
                              onClick={(e) => {
                                e.stopPropagation();
                                decideReleaseMutation.mutate({
                                  releaseId: item.targetId,
                                  decision: "approve",
                                });
                              }}
                              className="inline-flex items-center gap-1 border border-emerald-700/80 bg-emerald-950/50 px-2 py-1 text-[11px] font-medium text-emerald-200 hover:bg-emerald-900/50 disabled:opacity-50"
                            >
                              <CheckIcon className="h-3 w-3" />
                              <span>Approve</span>
                            </button>
                          </>
                        )}
                      </div>
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      </div>
    </div>
  );
}
