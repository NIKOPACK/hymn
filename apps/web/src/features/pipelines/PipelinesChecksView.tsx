import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import {
  hasCapability,
  type DCOCheckResult,
  type DCOSignoffResponse,
  type PipelineRun,
  type PipelineStage,
  type PipelineStatus,
  type Team,
  type UnsignedCommit,
} from "../../api/types.ts";
import {
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  CopyIcon,
  GitBranchIcon,
  PipelineIcon,
  PlayIcon,
  RefreshIcon,
  ShieldIcon,
  TerminalIcon,
} from "../../shared/ui/Icons.tsx";

interface PipelinesChecksViewProps {
  team: Team;
  onOpenDeskForWorkspace?: (workspaceId: string) => void;
}

interface ParsedDCOMetadata {
  passed?: boolean;
  totalCommits?: number;
  signedCount?: number;
  unsignedCommits?: UnsignedCommit[];
  remediationCommand?: string;
}

const STATUS_DOT_CLASS: Record<PipelineStatus, string> = {
  passed: "bg-emerald-400",
  warning: "bg-amber-400",
  failed: "bg-red-400",
  running: "bg-sky-400 animate-pulse",
  pending: "bg-zinc-500",
};

const STATUS_BADGE_CLASS: Record<PipelineStatus, string> = {
  passed: "border-emerald-800/80 bg-emerald-950/40 text-emerald-300",
  warning: "border-amber-800/80 bg-amber-950/40 text-amber-300",
  failed: "border-red-900/80 bg-red-950/40 text-red-300",
  running: "border-sky-800/80 bg-sky-950/40 text-sky-300",
  pending: "border-zinc-800 bg-zinc-900 text-zinc-400",
};

function parseDCOMetadata(raw: string): ParsedDCOMetadata | null {
  if (raw.trim() === "" || raw.trim() === "{}") {
    return null;
  }
  try {
    const parsed: unknown = JSON.parse(raw);
    if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
      return null;
    }
    const obj = parsed as Record<string, unknown>;
    const unsignedRaw = obj["unsignedCommits"];
    const unsignedCommits: UnsignedCommit[] = [];
    if (Array.isArray(unsignedRaw)) {
      for (const item of unsignedRaw) {
        if (typeof item === "object" && item !== null) {
          const entry = item as Record<string, unknown>;
          unsignedCommits.push({
            sha: typeof entry["sha"] === "string" ? entry["sha"] : "",
            authorName:
              typeof entry["authorName"] === "string" ? entry["authorName"] : "",
            authorEmail:
              typeof entry["authorEmail"] === "string"
                ? entry["authorEmail"]
                : "",
            subject:
              typeof entry["subject"] === "string" ? entry["subject"] : "",
          });
        }
      }
    }
    return {
      ...(typeof obj["passed"] === "boolean" ? { passed: obj["passed"] } : {}),
      ...(typeof obj["totalCommits"] === "number"
        ? { totalCommits: obj["totalCommits"] }
        : {}),
      ...(typeof obj["signedCount"] === "number"
        ? { signedCount: obj["signedCount"] }
        : {}),
      unsignedCommits,
      ...(typeof obj["remediationCommand"] === "string"
        ? { remediationCommand: obj["remediationCommand"] }
        : {}),
    };
  } catch {
    return null;
  }
}

function getDcoStampText(status: PipelineStatus): string {
  switch (status) {
    case "passed":
      return "DCO PASS";
    case "failed":
      return "DCO FAIL";
    case "warning":
      return "DCO WARN";
    case "running":
      return "DCO CHECK";
    case "pending":
      return "DCO WAIT";
  }
}

export function PipelinesChecksView({
  team,
  onOpenDeskForWorkspace,
}: PipelinesChecksViewProps) {
  const queryClient = useQueryClient();
  const pipelineTrackEnabled = hasCapability(team, "pipeline_track");
  const dcoGateEnabled = hasCapability(team, "dco_gate");
  const reposEnabled = hasCapability(team, "simple_task_board");
  const deskEnabled = hasCapability(team, "my_desk_cli");

  const [branchName, setBranchName] = useState("feat/delivery-check");
  const [baseBranch, setBaseBranch] = useState("main");
  const [selectedRepoId, setSelectedRepoId] = useState("");
  const [inlineMessage, setInlineMessage] = useState(
    "feat: prepare delivery check",
  );
  const [rawYamlDraft, setRawYamlDraft] = useState("");
  const [selectedRunId, setSelectedRunId] = useState<string | null>(null);
  const [selectedStageId, setSelectedStageId] = useState<string | null>(null);
  const [selectedWorkspaceId, setSelectedWorkspaceId] = useState("");
  const [rawLogsOpen, setRawLogsOpen] = useState(false);
  const [copiedCmd, setCopiedCmd] = useState(false);
  const [bannerError, setBannerError] = useState<string | null>(null);
  const [signoffResult, setSignoffResult] = useState<DCOSignoffResponse | null>(
    null,
  );
  const [latestDcoOverride, setLatestDcoOverride] =
    useState<DCOCheckResult | null>(null);

  const pipelinesQuery = useQuery({
    queryKey: ["team-pipelines", team.id],
    enabled: pipelineTrackEnabled,
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/pipelines", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load pipeline runs"),
        );
      }
      return res.data.items;
    },
  });

  const dcoChecksQuery = useQuery({
    queryKey: ["dco-checks", team.id],
    enabled: dcoGateEnabled,
    queryFn: async () => {
      const res = await apiClient.GET(
        "/api/v1/teams/{teamId}/pipelines/dco/checks",
        {
          params: { path: { teamId: team.id } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load DCO checks"),
        );
      }
      return res.data.items;
    },
  });

  const reposQuery = useQuery({
    queryKey: ["team-repos", team.id],
    enabled: reposEnabled,
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/repos", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        return [];
      }
      return res.data.items;
    },
  });

  const workspacesQuery = useQuery({
    queryKey: ["team-workspaces", team.id],
    enabled: deskEnabled,
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/workspaces", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        return [];
      }
      return res.data.items;
    },
  });

  const runs = useMemo(() => pipelinesQuery.data ?? [], [pipelinesQuery.data]);
  const dcoChecks = useMemo(
    () => dcoChecksQuery.data ?? [],
    [dcoChecksQuery.data],
  );
  const repos = useMemo(() => reposQuery.data ?? [], [reposQuery.data]);
  const workspaces = useMemo(
    () => workspacesQuery.data ?? [],
    [workspacesQuery.data],
  );

  const activeRun: PipelineRun | undefined = useMemo(() => {
    if (runs.length === 0) {
      return undefined;
    }
    if (selectedRunId !== null) {
      const match = runs.find((r) => r.id === selectedRunId);
      if (match !== undefined) {
        return match;
      }
    }
    return runs[0];
  }, [runs, selectedRunId]);

  const activeStage: PipelineStage | undefined = useMemo(() => {
    if (activeRun === undefined || activeRun.stages.length === 0) {
      return undefined;
    }
    if (selectedStageId !== null) {
      const match = activeRun.stages.find((s) => s.id === selectedStageId);
      if (match !== undefined) {
        return match;
      }
    }
    const failedStage = activeRun.stages.find((s) => s.status === "failed");
    return failedStage ?? activeRun.stages[0];
  }, [activeRun, selectedStageId]);

  const activeDcoResult = useMemo(() => {
    if (latestDcoOverride !== null) {
      return latestDcoOverride;
    }
    if (activeRun !== undefined) {
      const matchingCheck = dcoChecks.find((c) => c.runId === activeRun.id);
      if (matchingCheck !== undefined) {
        return matchingCheck;
      }
    }
    return dcoChecks[0];
  }, [activeRun, dcoChecks, latestDcoOverride]);

  const activeDcoStageMeta = useMemo(() => {
    if (activeStage !== undefined && activeStage.stageKey === "dco_check") {
      return parseDCOMetadata(activeStage.metadataJson);
    }
    const dcoStage = activeRun?.stages.find((s) => s.stageKey === "dco_check");
    if (dcoStage !== undefined) {
      return parseDCOMetadata(dcoStage.metadataJson);
    }
    return null;
  }, [activeRun, activeStage]);

  const remediationUnsignedCommits: UnsignedCommit[] = useMemo(() => {
    if (
      activeDcoStageMeta?.unsignedCommits !== undefined &&
      activeDcoStageMeta.unsignedCommits.length > 0
    ) {
      return activeDcoStageMeta.unsignedCommits;
    }
    if (
      activeDcoResult !== undefined &&
      !activeDcoResult.passed &&
      activeDcoResult.unsignedCommits.length > 0
    ) {
      return activeDcoResult.unsignedCommits;
    }
    return [];
  }, [activeDcoResult, activeDcoStageMeta]);

  const remediationBranch =
    activeRun?.branchName ?? activeDcoResult?.branchName ?? branchName.trim();
  const remediationBaseBranch =
    activeRun?.baseBranch ??
    activeDcoResult?.baseBranch ??
    (baseBranch.trim() || "main");
  const remediationCommand =
    activeDcoStageMeta?.remediationCommand ??
    activeDcoResult?.remediationCommand ??
    `git rebase --signoff ${remediationBaseBranch} && git push --force-with-lease`;

  const dcoStageFailed =
    activeRun?.stages.some(
      (s) => s.stageKey === "dco_check" && s.status === "failed",
    ) ?? false;
  const showRemediationCard =
    dcoGateEnabled &&
    (remediationUnsignedCommits.length > 0 ||
      dcoStageFailed ||
      (activeDcoResult !== undefined && !activeDcoResult.passed));

  const createRunMutation = useMutation({
    mutationFn: async () => {
      const res = await apiClient.POST("/api/v1/teams/{teamId}/pipelines", {
        params: { path: { teamId: team.id } },
        body: {
          branchName: branchName.trim(),
          baseBranch: baseBranch.trim() || "main",
          ...(selectedRepoId !== "" ? { repoId: selectedRepoId } : {}),
          ...(rawYamlDraft.trim() !== ""
            ? { rawConfigYaml: rawYamlDraft }
            : {}),
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to create pipeline run"),
        );
      }
      return res.data;
    },
    onSuccess: (created) => {
      setBannerError(null);
      setSelectedRunId(created.id);
      setSelectedStageId(created.stages[0]?.id ?? null);
      void queryClient.invalidateQueries({
        queryKey: ["team-pipelines", team.id],
      });
    },
    onError: (err) => {
      setBannerError(
        err instanceof Error ? err.message : "Failed to create pipeline run",
      );
    },
  });

  const runDcoCheckMutation = useMutation({
    mutationFn: async () => {
      const targetBranch =
        branchName.trim() || activeRun?.branchName || "feat/delivery-check";
      const targetBase = baseBranch.trim() || activeRun?.baseBranch || "main";
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/pipelines/dco/check",
        {
          params: { path: { teamId: team.id } },
          body: {
            baseBranch: targetBase,
            headBranch: targetBranch,
            ...(activeRun !== undefined ? { runId: activeRun.id } : {}),
            ...(selectedRepoId !== ""
              ? { repoId: selectedRepoId }
              : {
                  commits: [
                    {
                      sha: "HEAD",
                      authorName: "Workspace Author",
                      authorEmail: "dev@hymn.local",
                      message: inlineMessage,
                      parentCount: 1,
                    },
                  ],
                }),
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to run DCO check"),
        );
      }
      return res.data;
    },
    onSuccess: (result) => {
      setBannerError(null);
      setSignoffResult(null);
      setLatestDcoOverride(result);
      if (result.pipelineRun !== undefined) {
        const dcoSt = result.pipelineRun.stages.find(
          (s) => s.stageKey === "dco_check",
        );
        if (dcoSt !== undefined) {
          setSelectedStageId(dcoSt.id);
        }
      }
      void queryClient.invalidateQueries({
        queryKey: ["team-pipelines", team.id],
      });
      void queryClient.invalidateQueries({ queryKey: ["dco-checks", team.id] });
    },
    onError: (err) => {
      setBannerError(
        err instanceof Error ? err.message : "Failed to run DCO check",
      );
    },
  });

  const signoffMutation = useMutation({
    mutationFn: async (dispatchToWorkspace: boolean) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/pipelines/dco/signoff",
        {
          params: { path: { teamId: team.id } },
          body: {
            branchName: remediationBranch,
            baseBranch: remediationBaseBranch,
            ...(selectedWorkspaceId !== ""
              ? { workspaceId: selectedWorkspaceId }
              : {}),
            dispatchToWorkspace,
            unsignedCommits: remediationUnsignedCommits,
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to prepare DCO sign-off"),
        );
      }
      return res.data;
    },
    onSuccess: (resp) => {
      setBannerError(null);
      setSignoffResult(resp);
    },
    onError: (err) => {
      setSignoffResult(null);
      setBannerError(
        err instanceof Error ? err.message : "Failed to prepare DCO sign-off",
      );
    },
  });

  const handleCopyCommand = async () => {
    setBannerError(null);
    if (
      typeof navigator === "undefined" ||
      typeof navigator.clipboard === "undefined"
    ) {
      setBannerError("Clipboard access unavailable in this browser context");
      return;
    }
    try {
      await navigator.clipboard.writeText(remediationCommand);
      setCopiedCmd(true);
    } catch (err) {
      setBannerError(
        extractApiErrorMessage(err, "Failed to copy sign-off command"),
      );
    }
  };

  if (!pipelineTrackEnabled && !dcoGateEnabled) {
    return (
      <div className="border border-zinc-800/80 bg-zinc-900/20 p-5 text-xs text-zinc-400">
        Enable <code className="font-mono text-zinc-200">pipeline_track</code>{" "}
        or <code className="font-mono text-zinc-200">dco_gate</code> in
        Capability Blocks Settings to view delivery pipelines and sign-off
        checks.
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <section className="border border-zinc-800/80 bg-zinc-900/20 p-4">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800/70 pb-3">
          <div className="flex items-center gap-2">
            <PipelineIcon className="h-4 w-4 text-zinc-300" />
            <h2 className="text-[13px] font-medium text-zinc-100">
              Visual Delivery &amp; DCO Gate
            </h2>
          </div>

          <button
            type="button"
            onClick={() => {
              if (pipelineTrackEnabled) {
                void pipelinesQuery.refetch();
              }
              if (dcoGateEnabled) {
                void dcoChecksQuery.refetch();
              }
            }}
            className="inline-flex items-center gap-1.5 border border-zinc-800 bg-zinc-950 px-2.5 py-1 text-xs text-zinc-300 hover:bg-zinc-900"
          >
            <RefreshIcon className="h-3.5 w-3.5" />
            <span>Refresh</span>
          </button>
        </div>

        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (pipelineTrackEnabled) {
              createRunMutation.mutate();
            } else if (dcoGateEnabled) {
              runDcoCheckMutation.mutate();
            }
          }}
          className="mt-3 space-y-3 text-xs"
        >
          <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-4">
            <label className="block">
              <span className="text-zinc-400">Head branch</span>
              <input
                aria-label="Head branch"
                required
                value={branchName}
                onChange={(e) => {
                  setBranchName(e.target.value);
                }}
                placeholder="feat/checkout-v2"
                className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-zinc-100 focus:border-zinc-500 focus:outline-none"
              />
            </label>

            <label className="block">
              <span className="text-zinc-400">Base branch</span>
              <input
                aria-label="Base branch"
                required
                value={baseBranch}
                onChange={(e) => {
                  setBaseBranch(e.target.value);
                }}
                placeholder="main"
                className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-zinc-100 focus:border-zinc-500 focus:outline-none"
              />
            </label>

            <label className="block">
              <span className="text-zinc-400">Repository (optional)</span>
              <select
                aria-label="Pipeline repository"
                value={selectedRepoId}
                onChange={(e) => {
                  setSelectedRepoId(e.target.value);
                }}
                className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 text-zinc-100 focus:border-zinc-500 focus:outline-none"
              >
                <option value="">Inline / local commit check</option>
                {repos.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.name}
                  </option>
                ))}
              </select>
            </label>

            <div className="flex items-end gap-2">
              {pipelineTrackEnabled && (
                <button
                  type="submit"
                  disabled={createRunMutation.isPending}
                  className="inline-flex items-center gap-1.5 border border-zinc-700 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                >
                  <PlayIcon className="h-3.5 w-3.5" />
                  <span>
                    {createRunMutation.isPending
                      ? "Creating..."
                      : "Create Pipeline Run"}
                  </span>
                </button>
              )}

              {dcoGateEnabled && (
                <button
                  type="button"
                  disabled={runDcoCheckMutation.isPending}
                  onClick={() => {
                    runDcoCheckMutation.mutate();
                  }}
                  className="inline-flex items-center gap-1.5 border border-zinc-700 bg-zinc-950 px-3 py-1.5 font-medium text-zinc-200 hover:bg-zinc-900 disabled:opacity-50"
                >
                  <ShieldIcon className="h-3.5 w-3.5" />
                  <span>
                    {runDcoCheckMutation.isPending
                      ? "Checking..."
                      : "Run DCO Check"}
                  </span>
                </button>
              )}
            </div>
          </div>

          {dcoGateEnabled && selectedRepoId === "" && (
            <label className="block">
              <span className="text-zinc-400">
                Inline commit message (used when no repository is selected)
              </span>
              <textarea
                aria-label="Inline commit message"
                rows={2}
                value={inlineMessage}
                onChange={(e) => {
                  setInlineMessage(e.target.value);
                }}
                className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-[11px] text-zinc-100 focus:border-zinc-500 focus:outline-none"
              />
            </label>
          )}

          {pipelineTrackEnabled && (
            <label className="block">
              <span className="text-zinc-400">
                Optional workflow YAML (collapsed in track view)
              </span>
              <input
                aria-label="Workflow YAML"
                value={rawYamlDraft}
                onChange={(e) => {
                  setRawYamlDraft(e.target.value);
                }}
                placeholder="steps: [checkout, build_preview, tests, dco_check, ready]"
                className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2.5 py-1 font-mono text-[11px] text-zinc-200 focus:border-zinc-500 focus:outline-none"
              />
            </label>
          )}
        </form>

        {bannerError !== null && (
          <div
            role="alert"
            className="mt-3 flex items-center gap-2 border border-red-900/70 bg-red-950/30 px-3 py-2 text-xs text-red-300"
          >
            <span className="h-1.5 w-1.5 rounded-full bg-red-400" />
            <span>{bannerError}</span>
          </div>
        )}
      </section>

      {pipelineTrackEnabled && (
        <section className="border border-zinc-800/80 bg-zinc-900/20 p-4 text-xs">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800/70 pb-3">
            <div className="flex items-center gap-2">
              <GitBranchIcon className="h-3.5 w-3.5 text-zinc-400" />
              <span className="text-[13px] font-medium text-zinc-100">
                Pipeline Block Track
              </span>
              {activeRun !== undefined && (
                <span
                  className={`inline-flex items-center gap-1.5 border px-2 py-0.5 font-mono text-[11px] uppercase ${STATUS_BADGE_CLASS[activeRun.status]}`}
                >
                  <span
                    className={`h-1.5 w-1.5 rounded-full ${STATUS_DOT_CLASS[activeRun.status]}`}
                  />
                  <span>{activeRun.status}</span>
                </span>
              )}
            </div>

            {runs.length > 1 && (
              <select
                aria-label="Select pipeline run"
                value={activeRun?.id ?? ""}
                onChange={(e) => {
                  setSelectedRunId(e.target.value || null);
                  setSelectedStageId(null);
                  setLatestDcoOverride(null);
                }}
                className="border border-zinc-800 bg-zinc-950 px-2.5 py-1 font-mono text-[11px] text-zinc-200"
              >
                {runs.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.branchName} ({r.status})
                  </option>
                ))}
              </select>
            )}
          </div>

          {pipelinesQuery.isPending ? (
            <p className="py-4 text-zinc-400">Loading pipeline runs...</p>
          ) : pipelinesQuery.isError ? (
            <p role="alert" className="py-4 text-red-400">
              {extractApiErrorMessage(
                pipelinesQuery.error,
                "Failed to load pipeline runs",
              )}
            </p>
          ) : activeRun === undefined ? (
            <p className="py-4 text-zinc-400">
              No pipeline runs yet. Create one above to inspect its visual stage
              blocks.
            </p>
          ) : (
            <div className="mt-3 space-y-4">
              <div className="flex flex-wrap items-center justify-between gap-2 font-mono text-[11px] text-zinc-400">
                <span>
                  {activeRun.branchName} -&gt; {activeRun.baseBranch}
                </span>
                <span>trigger: {activeRun.triggerSource}</span>
              </div>

              <div
                aria-label="Horizontal pipeline stage track"
                className="flex flex-wrap items-center gap-2 overflow-x-auto pb-1"
              >
                {activeRun.stages.map((stage, idx) => {
                  const isSelected = activeStage?.id === stage.id;
                  const isDcoNode = stage.stageKey === "dco_check";
                  return (
                    <div key={stage.id} className="flex items-center gap-2">
                      {idx > 0 && (
                        <ChevronRightIcon className="h-3.5 w-3.5 shrink-0 text-zinc-600" />
                      )}
                      <button
                        type="button"
                        aria-pressed={isSelected}
                        onClick={() => {
                          setSelectedStageId(stage.id);
                        }}
                        className={`min-w-[148px] border px-3 py-2 text-left transition-colors ${
                          isSelected
                            ? "border-zinc-400 bg-zinc-900 text-zinc-100"
                            : "border-zinc-800 bg-zinc-950 text-zinc-300 hover:border-zinc-700 hover:bg-zinc-900/60"
                        }`}
                      >
                        <div className="flex items-center justify-between gap-2">
                          <span className="inline-flex items-center gap-1.5 font-medium">
                            <span
                              data-status-dot={stage.status}
                              className={`h-1.5 w-1.5 rounded-full ${STATUS_DOT_CLASS[stage.status]}`}
                            />
                            <span>{stage.label}</span>
                          </span>
                          {isDcoNode && (
                            <span
                              className={`border px-1.5 py-0.5 font-mono text-[11px] ${STATUS_BADGE_CLASS[stage.status]}`}
                            >
                              {getDcoStampText(stage.status)}
                            </span>
                          )}
                        </div>
                        <p className="mt-1 truncate text-[11px] text-zinc-400">
                          {stage.summary || stage.status}
                        </p>
                      </button>
                    </div>
                  );
                })}
              </div>

              {activeStage !== undefined && (
                <div className="border-t border-zinc-800/70 pt-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <span
                        className={`h-1.5 w-1.5 rounded-full ${STATUS_DOT_CLASS[activeStage.status]}`}
                      />
                      <span className="font-medium text-zinc-200">
                        {activeStage.label}
                      </span>
                      <span className="font-mono text-[11px] text-zinc-400">
                        ({activeStage.summary || activeStage.status})
                      </span>
                    </div>

                    <button
                      type="button"
                      aria-expanded={rawLogsOpen}
                      onClick={() => {
                        setRawLogsOpen((prev) => !prev);
                      }}
                      className="inline-flex items-center gap-1.5 border border-zinc-800 bg-zinc-950 px-2.5 py-1 font-mono text-[11px] text-zinc-300 hover:bg-zinc-900"
                    >
                      {rawLogsOpen ? (
                        <ChevronDownIcon className="h-3.5 w-3.5" />
                      ) : (
                        <ChevronRightIcon className="h-3.5 w-3.5" />
                      )}
                      <span>Raw build logs &amp; workflow YAML</span>
                    </button>
                  </div>

                  {rawLogsOpen && (
                    <div className="mt-3 grid grid-cols-1 gap-3 md:grid-cols-2">
                      <div>
                        <p className="mb-1 font-mono text-[11px] uppercase text-zinc-500">
                          Stage log ({activeStage.stageKey})
                        </p>
                        <pre className="max-h-48 overflow-auto border border-zinc-800 bg-zinc-950 p-2.5 font-mono text-[11px] text-zinc-300">
                          {activeStage.rawLog || "No raw logs recorded."}
                        </pre>
                      </div>
                      <div>
                        <p className="mb-1 font-mono text-[11px] uppercase text-zinc-500">
                          Workflow YAML
                        </p>
                        <pre className="max-h-48 overflow-auto border border-zinc-800 bg-zinc-950 p-2.5 font-mono text-[11px] text-zinc-300">
                          {activeRun.rawConfigYaml ||
                            "No workflow YAML attached."}
                        </pre>
                      </div>
                    </div>
                  )}
                </div>
              )}
            </div>
          )}
        </section>
      )}

      {showRemediationCard && (
        <section
          aria-label="DCO sign-off remediation"
          className="border border-red-900/70 bg-red-950/15 p-4 text-xs"
        >
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-red-900/50 pb-2.5">
            <div className="flex items-center gap-2">
              <span className="h-1.5 w-1.5 rounded-full bg-red-400" />
              <h3 className="text-[13px] font-medium text-zinc-100">
                DCO Sign-off Required
              </h3>
              <span className="border border-red-900/70 bg-red-950/40 px-1.5 py-0.5 font-mono text-[11px] text-red-300">
                DCO FAIL
              </span>
            </div>
            <span className="font-mono text-[11px] text-zinc-400">
              {remediationBranch} -&gt; {remediationBaseBranch}
            </span>
          </div>

          {remediationUnsignedCommits.length > 0 && (
            <ul className="mt-3 divide-y divide-zinc-800/70 border border-zinc-800 bg-zinc-950">
              {remediationUnsignedCommits.map((c) => (
                <li
                  key={`${c.sha}-${c.subject}`}
                  className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
                >
                  <div className="min-w-0">
                    <span className="font-mono text-[11px] text-red-300">
                      {c.sha.slice(0, 7)}
                    </span>{" "}
                    <span className="text-zinc-200">
                      {c.subject || "(no subject)"}
                    </span>
                  </div>
                  <span className="font-mono text-[11px] text-zinc-400">
                    {c.authorName} &lt;{c.authorEmail}&gt;
                  </span>
                </li>
              ))}
            </ul>
          )}

          <div className="mt-3 space-y-2 border border-zinc-800 bg-zinc-950 p-3">
            <p className="text-zinc-400">Remediation command</p>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <code className="font-mono text-[11px] text-zinc-100">
                {remediationCommand}
              </code>
              <button
                type="button"
                onClick={() => {
                  void handleCopyCommand();
                }}
                className="inline-flex items-center gap-1.5 border border-zinc-700 bg-zinc-900 px-2.5 py-1 font-mono text-[11px] text-zinc-200 hover:bg-zinc-800"
              >
                {copiedCmd ? (
                  <>
                    <CheckIcon className="h-3.5 w-3.5 text-emerald-400" />
                    <span>Copied</span>
                  </>
                ) : (
                  <>
                    <CopyIcon className="h-3.5 w-3.5" />
                    <span>Copy command</span>
                  </>
                )}
              </button>
            </div>
          </div>

          <div className="mt-3 flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2">
              {deskEnabled && workspaces.length > 0 && (
                <select
                  aria-label="Target workspace for DCO sign-off"
                  value={selectedWorkspaceId}
                  onChange={(e) => {
                    setSelectedWorkspaceId(e.target.value);
                  }}
                  className="border border-zinc-800 bg-zinc-950 px-2.5 py-1 text-xs text-zinc-200"
                >
                  <option value="">Prepare command only</option>
                  {workspaces.map((ws) => (
                    <option key={ws.id} value={ws.id}>
                      {ws.name} ({ws.status})
                    </option>
                  ))}
                </select>
              )}

              <button
                type="button"
                disabled={signoffMutation.isPending}
                onClick={() => {
                  signoffMutation.mutate(selectedWorkspaceId !== "");
                }}
                className="inline-flex items-center gap-1.5 border border-zinc-200 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
              >
                <TerminalIcon className="h-3.5 w-3.5" />
                <span>
                  {signoffMutation.isPending
                    ? "Preparing..."
                    : "Sign off in workspace"}
                </span>
              </button>
            </div>

            {selectedWorkspaceId !== "" &&
              onOpenDeskForWorkspace !== undefined && (
                <button
                  type="button"
                  onClick={() => {
                    onOpenDeskForWorkspace(selectedWorkspaceId);
                  }}
                  className="border border-zinc-800 px-2.5 py-1 text-zinc-300 hover:bg-zinc-900"
                >
                  Open My Desk
                </button>
              )}
          </div>

          {signoffResult !== null && (
            <div className="mt-3 border border-zinc-800 bg-zinc-950 px-3 py-2 text-zinc-300">
              <p className="font-mono text-[11px] text-emerald-300">
                {signoffResult.dispatched
                  ? "Workspace verified · remediation ready"
                  : "Remediation plan ready"}
              </p>
              <p className="mt-1 text-zinc-400">{signoffResult.message}</p>
            </div>
          )}
        </section>
      )}

      {dcoGateEnabled && dcoChecks.length > 0 && (
        <section className="border border-zinc-800/80 bg-zinc-900/20 p-4 text-xs">
          <h3 className="border-b border-zinc-800/70 pb-2 text-[13px] font-medium text-zinc-100">
            Recent DCO Checks
          </h3>
          <ul className="divide-y divide-zinc-800/70">
            {dcoChecks.map((chk) => (
              <li
                key={chk.id}
                className="flex flex-wrap items-center justify-between gap-2 py-2"
              >
                <div className="flex items-center gap-2">
                  <span
                    className={`h-1.5 w-1.5 rounded-full ${
                      chk.passed ? "bg-emerald-400" : "bg-red-400"
                    }`}
                  />
                  <span className="font-mono text-zinc-200">
                    {chk.branchName} -&gt; {chk.baseBranch}
                  </span>
                </div>
                <div className="flex items-center gap-3 font-mono text-[11px]">
                  <span className="text-zinc-400">
                    {String(chk.signedCount)}/{String(chk.totalCommits)} signed
                  </span>
                  <span
                    className={
                      chk.passed ? "text-emerald-300" : "text-red-300"
                    }
                  >
                    {chk.passed ? "DCO PASS" : "DCO FAIL"}
                  </span>
                </div>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}
