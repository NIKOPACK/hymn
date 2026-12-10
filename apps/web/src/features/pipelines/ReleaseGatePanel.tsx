import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type {
  PipelineRun,
  ReleaseDecision,
  ReleaseStatus,
} from "../../api/types.ts";
import { CheckIcon, HistoryIcon, PlayIcon } from "../../shared/ui/Icons.tsx";

interface ReleaseGatePanelProps {
  teamId: string;
  activeRun: PipelineRun | undefined;
}

const RELEASE_STATUS_CLASS: Record<ReleaseStatus, string> = {
  waiting_approval: "border-amber-800/80 bg-amber-950/40 text-amber-300",
  released: "border-emerald-800/80 bg-emerald-950/40 text-emerald-300",
  rejected: "border-red-900/80 bg-red-950/40 text-red-300",
  rolled_back: "border-zinc-700 bg-zinc-900 text-zinc-400",
};

export function ReleaseGatePanel({ teamId, activeRun }: ReleaseGatePanelProps) {
  const queryClient = useQueryClient();
  const [targetEnvironment, setTargetEnvironment] = useState("prod");
  const [versionTag, setVersionTag] = useState("v1.0.0");
  const [commitShaDraft, setCommitShaDraft] = useState("deadbeef");
  const [branchNameDraft, setBranchNameDraft] = useState("main");
  const [imageOrArtifactRef, setImageOrArtifactRef] = useState(
    "ghcr.io/acme/hymn:v1.0.0",
  );
  const [rollbackReasons, setRollbackReasons] = useState<
    Record<string, string>
  >({});
  const [panelError, setPanelError] = useState<string | null>(null);

  const effectiveBranchName = activeRun?.branchName ?? branchNameDraft;
  const effectiveCommitSha =
    activeRun !== undefined && activeRun.commitSha !== ""
      ? activeRun.commitSha
      : commitShaDraft;

  const releasesQuery = useQuery({
    queryKey: ["team-releases", teamId],
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/releases", {
        params: { path: { teamId } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load release ledger"),
        );
      }
      return res.data.items;
    },
  });

  const createReleaseMutation = useMutation({
    mutationFn: async () => {
      const res = await apiClient.POST("/api/v1/teams/{teamId}/releases", {
        params: { path: { teamId } },
        body: {
          targetEnvironment: targetEnvironment.trim(),
          versionTag: versionTag.trim(),
          commitSha: effectiveCommitSha.trim(),
          branchName: effectiveBranchName.trim() || "main",
          imageOrArtifactRef: imageOrArtifactRef.trim(),
          ...(activeRun !== undefined ? { pipelineRunId: activeRun.id } : {}),
          ...(activeRun?.repoId !== undefined && activeRun.repoId !== ""
            ? { repoId: activeRun.repoId }
            : {}),
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to request release"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setPanelError(null);
      void queryClient.invalidateQueries({ queryKey: ["team-releases", teamId] });
      void queryClient.invalidateQueries({
        queryKey: ["team-pipelines", teamId],
      });
      void queryClient.invalidateQueries({ queryKey: ["team-triage", teamId] });
    },
    onError: (err) => {
      setPanelError(
        err instanceof Error ? err.message : "Failed to request release",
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
          extractApiErrorMessage(res.error, "Failed to decide release"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setPanelError(null);
      void queryClient.invalidateQueries({ queryKey: ["team-releases", teamId] });
      void queryClient.invalidateQueries({
        queryKey: ["team-pipelines", teamId],
      });
      void queryClient.invalidateQueries({ queryKey: ["team-triage", teamId] });
    },
    onError: (err) => {
      setPanelError(
        err instanceof Error ? err.message : "Failed to decide release",
      );
    },
  });

  const rollbackMutation = useMutation({
    mutationFn: async (vars: { releaseId: string; reason: string }) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/releases/{releaseId}/rollback",
        {
          params: { path: { teamId, releaseId: vars.releaseId } },
          body: {
            ...(vars.reason.trim() !== ""
              ? { reason: vars.reason.trim() }
              : {}),
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to roll back release"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setPanelError(null);
      void queryClient.invalidateQueries({ queryKey: ["team-releases", teamId] });
    },
    onError: (err) => {
      setPanelError(
        err instanceof Error ? err.message : "Failed to roll back release",
      );
    },
  });

  const releases = releasesQuery.data ?? [];

  return (
    <section
      aria-label="Release Gate and Rollback"
      className="space-y-4 border border-zinc-800/80 bg-zinc-900/20 p-4 text-xs"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800/70 pb-3">
        <div className="flex items-center gap-2">
          <HistoryIcon className="h-4 w-4 text-zinc-300" />
          <h3 className="text-[13px] font-medium text-zinc-100">
            Release Gate &amp; Rollback Ledger
          </h3>
        </div>
        <span className="font-mono text-[11px] tabular-nums text-zinc-400">
          {String(releases.length)} record(s)
        </span>
      </div>

      {panelError !== null && (
        <div
          role="alert"
          className="border border-red-900/70 bg-red-950/30 px-3 py-2 text-red-300"
        >
          {panelError}
        </div>
      )}

      {releasesQuery.isError && (
        <p role="alert" className="text-red-400">
          {extractApiErrorMessage(
            releasesQuery.error,
            "Failed to load release ledger",
          )}
        </p>
      )}

      <form
        onSubmit={(e) => {
          e.preventDefault();
          createReleaseMutation.mutate();
        }}
        className="grid grid-cols-1 gap-2.5 border border-zinc-800/70 bg-zinc-950 p-3 sm:grid-cols-6"
      >
        <label className="block">
          <span className="text-zinc-400">Environment</span>
          <input
            aria-label="Target environment"
            required
            value={targetEnvironment}
            onChange={(e) => {
              setTargetEnvironment(e.target.value);
            }}
            className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-zinc-100"
          />
        </label>

        <label className="block">
          <span className="text-zinc-400">Version tag</span>
          <input
            aria-label="Version tag"
            required
            value={versionTag}
            onChange={(e) => {
              setVersionTag(e.target.value);
            }}
            className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-zinc-100"
          />
        </label>

        <label className="block">
          <span className="text-zinc-400">Commit SHA</span>
          <input
            aria-label="Release commit SHA"
            required
            value={effectiveCommitSha}
            disabled={activeRun !== undefined && activeRun.commitSha !== ""}
            onChange={(e) => {
              setCommitShaDraft(e.target.value);
            }}
            className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-zinc-100 disabled:opacity-60"
          />
        </label>

        <label className="block">
          <span className="text-zinc-400">Branch</span>
          <input
            aria-label="Release branch"
            value={effectiveBranchName}
            disabled={activeRun !== undefined}
            onChange={(e) => {
              setBranchNameDraft(e.target.value);
            }}
            className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-zinc-100 disabled:opacity-60"
          />
        </label>

        <label className="block sm:col-span-2">
          <span className="text-zinc-400">Image or artifact ref</span>
          <div className="mt-1 flex gap-2">
            <input
              aria-label="Artifact ref"
              required
              value={imageOrArtifactRef}
              onChange={(e) => {
                setImageOrArtifactRef(e.target.value);
              }}
              className="min-w-0 flex-1 border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-zinc-100"
            />
            <button
              type="submit"
              disabled={createReleaseMutation.isPending}
              className="inline-flex shrink-0 items-center gap-1 border border-zinc-700 bg-zinc-100 px-2.5 py-1 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
            >
              <PlayIcon className="h-3 w-3" />
              <span>Request Release</span>
            </button>
          </div>
        </label>
      </form>

      {releases.length === 0 ? (
        <p className="text-zinc-500">
          No release records yet. Request a gated release above.
        </p>
      ) : (
        <ul className="divide-y divide-zinc-800/80 border border-zinc-800/80 bg-zinc-950">
          {releases.map((rel) => (
            <li
              key={rel.id}
              className="flex flex-wrap items-center justify-between gap-3 px-3.5 py-2.5"
            >
              <div className="min-w-0 space-y-0.5">
                <div className="flex flex-wrap items-center gap-2 font-mono tabular-nums">
                  <span className="font-medium text-zinc-100">
                    {rel.versionTag}
                  </span>
                  <span className="border border-zinc-800 bg-zinc-900 px-1.5 py-0.5 text-[10px] text-zinc-300">
                    {rel.targetEnvironment}
                  </span>
                  <span
                    className={`border px-1.5 py-0.5 text-[10px] uppercase ${RELEASE_STATUS_CLASS[rel.status]}`}
                  >
                    {rel.status}
                  </span>
                  <span className="text-[11px] text-zinc-400">
                    {rel.commitSha.slice(0, 7)} · {rel.branchName}
                  </span>
                </div>
                <p className="truncate font-mono text-[11px] text-zinc-500">
                  {rel.imageOrArtifactRef}
                  {rel.requestedByName !== ""
                    ? ` · req:${rel.requestedByName}`
                    : ""}
                  {rel.approvedByName !== ""
                    ? ` · approved:${rel.approvedByName}`
                    : ""}
                  {rel.decisionNote !== "" ? ` · ${rel.decisionNote}` : ""}
                  {rel.rollbackReason !== "" ? ` · ${rel.rollbackReason}` : ""}
                </p>
              </div>

              <div className="flex flex-wrap items-center gap-2">
                {rel.status === "waiting_approval" && (
                  <>
                    <button
                      type="button"
                      disabled={decideReleaseMutation.isPending}
                      onClick={() => {
                        decideReleaseMutation.mutate({
                          releaseId: rel.id,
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
                      onClick={() => {
                        decideReleaseMutation.mutate({
                          releaseId: rel.id,
                          decision: "approve",
                        });
                      }}
                      className="inline-flex items-center gap-1 border border-emerald-700/80 bg-emerald-950/50 px-2.5 py-1 text-[11px] font-medium text-emerald-200 hover:bg-emerald-900/50 disabled:opacity-50"
                    >
                      <CheckIcon className="h-3 w-3" />
                      <span>Approve Release</span>
                    </button>
                  </>
                )}

                {rel.isActive && (
                  <div className="flex items-center gap-1.5">
                    <input
                      aria-label={`Rollback reason for ${rel.versionTag}`}
                      value={rollbackReasons[rel.id] ?? ""}
                      onChange={(e) => {
                        const val = e.target.value;
                        setRollbackReasons((prev) => ({
                          ...prev,
                          [rel.id]: val,
                        }));
                      }}
                      placeholder="Rollback reason"
                      className="w-36 border border-zinc-800 bg-zinc-900/40 px-2 py-1 text-[11px] text-zinc-200"
                    />
                    <button
                      type="button"
                      disabled={rollbackMutation.isPending}
                      onClick={() => {
                        rollbackMutation.mutate({
                          releaseId: rel.id,
                          reason: rollbackReasons[rel.id] ?? "",
                        });
                      }}
                      className="inline-flex items-center gap-1 border border-amber-800/80 bg-amber-950/30 px-2.5 py-1 text-[11px] text-amber-200 hover:bg-amber-900/40 disabled:opacity-50"
                    >
                      <HistoryIcon className="h-3 w-3" />
                      <span>Rollback</span>
                    </button>
                  </div>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
