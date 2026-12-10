import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type {
  SkillshareAuditStatus,
  SkillshareTarget,
} from "../../api/types.ts";
import { useCloseFeatureModals } from "../../shared/hooks/useCloseFeatureModals.ts";
import { LockIcon, RefreshIcon, ShieldIcon } from "../../shared/ui/Icons.tsx";

const AUDIT_DOT: Record<SkillshareAuditStatus, string> = {
  passed: "bg-emerald-400",
  warning: "bg-amber-400",
  blocked: "bg-red-400",
  unchecked: "bg-zinc-500",
};

const TARGET_LABELS: Record<SkillshareTarget, string> = {
  claude_code: "Claude Code",
  codex: "Codex",
  local_ide: "Local IDE",
};

interface SkillshareStatusPillProps {
  teamId: string;
}

export function SkillshareStatusPill({ teamId }: SkillshareStatusPillProps) {
  const queryClient = useQueryClient();
  const [open, setOpen] = useState(false);
  const [syncError, setSyncError] = useState<string | null>(null);
  const [syncMessage, setSyncMessage] = useState<string | null>(null);

  useCloseFeatureModals(() => {
    setOpen(false);
  });

  const configQuery = useQuery({
    queryKey: ["skillshare-config", teamId],
    queryFn: async () => {
      const res = await apiClient.GET(
        "/api/v1/teams/{teamId}/skillshare/config",
        {
          params: { path: { teamId } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load Skillshare config"),
        );
      }
      return res.data;
    },
  });

  const syncMutation = useMutation({
    mutationFn: async () => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/skillshare/sync",
        {
          params: { path: { teamId } },
          body: {},
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Skillshare sync failed"),
        );
      }
      return res.data;
    },
    onSuccess: (data) => {
      setSyncError(null);
      setSyncMessage(data.message);
      queryClient.setQueryData(["skillshare-config", teamId], data.config);
      void queryClient.invalidateQueries({
        queryKey: ["skillshare-audits", teamId],
      });
    },
    onError: (err) => {
      setSyncMessage(null);
      setSyncError(
        extractApiErrorMessage(err, "Skillshare sync failed"),
      );
    },
  });

  const cfg = configQuery.data;
  const dotClass = configQuery.isError
    ? "bg-red-400"
    : cfg !== undefined
      ? AUDIT_DOT[cfg.lastAuditStatus]
      : "bg-zinc-500";
  const targetCount = cfg?.targets.length ?? 0;

  return (
    <div className="relative">
      <button
        type="button"
        aria-expanded={open}
        aria-label="Skillshare sync status"
        onClick={() => {
          setOpen((prev) => !prev);
        }}
        className="inline-flex items-center gap-1.5 border border-zinc-800 px-2.5 py-1 text-zinc-300 hover:bg-zinc-900"
      >
        <ShieldIcon className="h-3.5 w-3.5 text-zinc-400" />
        <span
          className={`h-1.5 w-1.5 rounded-full ${dotClass}`}
          aria-hidden="true"
        />
        <span className="font-mono text-[11px]">
          {configQuery.isError
            ? "Skillshare error"
            : cfg !== undefined
              ? `Skillshare · ${String(targetCount)}`
              : "Skillshare"}
        </span>
      </button>

      {open && (
        <div
          role="region"
          aria-label="Skillshare sync details"
          className="absolute left-0 top-full z-30 mt-1.5 w-80 border border-zinc-800 bg-zinc-950 p-3 text-xs text-zinc-200"
        >
          {configQuery.isError ? (
            <p role="alert" className="text-red-400">
              {extractApiErrorMessage(
                configQuery.error,
                "Failed to load Skillshare config",
              )}
            </p>
          ) : configQuery.isPending || cfg === undefined ? (
            <p className="text-zinc-500">Loading Skillshare status...</p>
          ) : (
            <div className="space-y-2.5">
              <div className="flex items-center justify-between border-b border-zinc-800/80 pb-2">
                <div className="flex items-center gap-1.5">
                  <span
                    className={`h-1.5 w-1.5 rounded-full ${AUDIT_DOT[cfg.lastAuditStatus]}`}
                  />
                  <span className="font-medium text-zinc-100">
                    {cfg.sourceDir}
                  </span>
                  <span className="font-mono text-[11px] text-zinc-500">
                    {cfg.lastAuditStatus}
                  </span>
                </div>
                <span className="font-mono text-[11px] text-zinc-400">
                  {cfg.lastSyncedCommitSha !== ""
                    ? cfg.lastSyncedCommitSha.slice(0, 7)
                    : "unsynced"}
                </span>
              </div>

              <div className="space-y-1">
                <div className="text-[11px] text-zinc-500">Targets</div>
                <div className="flex flex-wrap gap-1.5">
                  {cfg.targets.map((t) => (
                    <span
                      key={t}
                      className="border border-zinc-800 bg-zinc-900/60 px-2 py-0.5 font-mono text-[11px] text-zinc-200"
                    >
                      {TARGET_LABELS[t]}
                    </span>
                  ))}
                </div>
              </div>

              <div className="flex items-center justify-between border-t border-zinc-900 pt-2 text-[11px] text-zinc-400">
                <span className="inline-flex items-center gap-1">
                  <LockIcon className="h-3 w-3" />
                  <span>
                    {cfg.rulesReadonlyLocked
                      ? "Rules read-only locked"
                      : "Rules writable"}
                  </span>
                </span>
                <span className="font-mono text-zinc-500">
                  {cfg.configured ? "configured" : "default"}
                </span>
              </div>

              {cfg.lastAuditFindings.length > 0 && (
                <ul className="space-y-1 border-t border-zinc-900 pt-2">
                  {cfg.lastAuditFindings.slice(0, 3).map((f, idx) => (
                    <li
                      key={`${f.target}-${f.category}-${String(idx)}`}
                      className={`border px-2 py-1 text-[11px] ${
                        f.severity === "block"
                          ? "border-red-900/60 bg-red-950/20 text-red-300"
                          : "border-amber-900/60 bg-amber-950/20 text-amber-300"
                      }`}
                    >
                      <span className="font-mono uppercase">{f.severity}</span>{" "}
                      · {f.message}
                    </li>
                  ))}
                </ul>
              )}

              {syncError !== null && (
                <p role="alert" className="text-[11px] text-red-400">
                  {syncError}
                </p>
              )}
              {syncMessage !== null && (
                <p className="text-[11px] text-emerald-400">{syncMessage}</p>
              )}

              <div className="flex justify-end border-t border-zinc-900 pt-2">
                <button
                  type="button"
                  disabled={syncMutation.isPending}
                  onClick={() => {
                    syncMutation.mutate();
                  }}
                  className="inline-flex items-center gap-1 border border-zinc-700 bg-zinc-100 px-2.5 py-1 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                >
                  <RefreshIcon className="h-3 w-3" />
                  <span>
                    {syncMutation.isPending ? "Syncing..." : "Sync Now"}
                  </span>
                </button>
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
