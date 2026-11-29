import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState, type SubmitEvent } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import {
  hasCapability,
  type PersonalWorkspace,
  type TaskCard,
  type Team,
  type WorkspaceStatus,
} from "../../api/types.ts";
import {
  CpuIcon,
  ExternalLinkIcon,
  GitBranchIcon,
  MoonIcon,
  PlayIcon,
  PlusIcon,
  ShieldIcon,
  SlidersIcon,
  SquareIcon,
  TerminalIcon,
} from "../../shared/ui/Icons.tsx";

type RightTab = "diff" | "preview" | "docs";

const STATUS_DOT: Record<WorkspaceStatus, string> = {
  running: "bg-emerald-400",
  sleeping: "bg-amber-400",
  creating: "bg-zinc-400",
  stopped: "bg-zinc-600",
  error: "bg-red-400",
};

function policyLabel(ws: PersonalWorkspace): string {
  switch (ws.credentialMountPolicy) {
    case "per_member_volume":
      return "BYOS personal volume";
    case "team_shared_locked_volume":
      return "BYOS team locked volume";
    case "gateway_virtual_key_only":
      return "LiteLLM virtual key only";
  }
}

interface MyDeskViewProps {
  team: Team;
  selectedWorkspaceId: string | null;
  onSelectWorkspace: (workspaceId: string | null) => void;
  onOpenTasks: () => void;
}

export function MyDeskView({
  team,
  selectedWorkspaceId,
  onSelectWorkspace,
  onOpenTasks,
}: MyDeskViewProps) {
  const queryClient = useQueryClient();
  const [rightTab, setRightTab] = useState<RightTab>("diff");
  const [createOpen, setCreateOpen] = useState(false);
  const [newName, setNewName] = useState("");
  const [newBranch, setNewBranch] = useState("feat/desk-work");
  const [limitsDraft, setLimitsDraft] = useState<{
    workspaceId: string;
    cpu: string;
    ram: string;
    idle: string;
  } | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [sleptNotice, setSleptNotice] = useState<string | null>(null);

  const sleepLimitsEnabled = hasCapability(team, "workspace_sleep_limit");
  const taskBoardEnabled = hasCapability(team, "simple_task_board");

  const workspacesQuery = useQuery({
    queryKey: ["team-workspaces", team.id],
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/workspaces", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load workspaces"),
        );
      }
      return res.data.items;
    },
  });

  const tasksQuery = useQuery({
    queryKey: ["team-tasks", team.id],
    enabled: taskBoardEnabled,
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/tasks", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load active tasks"),
        );
      }
      return res.data.items;
    },
  });

  const workspaces = useMemo(
    () => workspacesQuery.data ?? [],
    [workspacesQuery.data],
  );
  const activeWorkspace: PersonalWorkspace | undefined = useMemo(() => {
    if (workspaces.length === 0) {
      return undefined;
    }
    if (selectedWorkspaceId !== null) {
      const match = workspaces.find((w) => w.id === selectedWorkspaceId);
      if (match !== undefined) {
        return match;
      }
    }
    return workspaces[0];
  }, [selectedWorkspaceId, workspaces]);

  const activeWorkspaceId = activeWorkspace?.id;
  const activeWorkspaceStatus = activeWorkspace?.status;
  const activeWorkspaceOwnerMatches =
    activeWorkspace !== undefined &&
    (activeWorkspace.memberId === team.currentMemberId ||
      team.currentMemberIsOwner);

  useEffect(() => {
    if (
      activeWorkspaceId === undefined ||
      activeWorkspaceStatus !== "running" ||
      !activeWorkspaceOwnerMatches
    ) {
      return;
    }
    const timer = window.setInterval(() => {
      void apiClient.POST(
        "/api/v1/teams/{teamId}/workspaces/{workspaceId}/heartbeat",
        { params: { path: { teamId: team.id, workspaceId: activeWorkspaceId } } },
      );
    }, 60_000);
    return () => {
      window.clearInterval(timer);
    };
  }, [
    activeWorkspaceId,
    activeWorkspaceOwnerMatches,
    activeWorkspaceStatus,
    team.id,
  ]);

  const createWorkspaceMutation = useMutation({
    mutationFn: async () => {
      const res = await apiClient.POST("/api/v1/teams/{teamId}/workspaces", {
        params: { path: { teamId: team.id } },
        body: {
          name: newName.trim(),
          branchName: newBranch.trim(),
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to create workspace"),
        );
      }
      return res.data;
    },
    onSuccess: (result) => {
      void queryClient.invalidateQueries({
        queryKey: ["team-workspaces", team.id],
      });
      onSelectWorkspace(result.workspace.id);
      setNewName("");
      setCreateOpen(false);
      setActionError(null);
      if (result.sleptWorkspaceIds.length > 0) {
        setSleptNotice(
          `LRU slept ${String(result.sleptWorkspaceIds.length)} idle workspace(s) to stay within host RAM budget.`,
        );
      }
    },
    onError: (err) => {
      setActionError(
        err instanceof Error ? err.message : "Failed to create workspace",
      );
    },
  });

  const lifecycleMutation = useMutation({
    mutationFn: async (vars: {
      workspaceId: string;
      action: "start" | "sleep" | "stop";
    }) => {
      const pathParams = {
        params: {
          path: { teamId: team.id, workspaceId: vars.workspaceId },
        },
      };
      const res =
        vars.action === "start"
          ? await apiClient.POST(
              "/api/v1/teams/{teamId}/workspaces/{workspaceId}/start",
              pathParams,
            )
          : vars.action === "sleep"
            ? await apiClient.POST(
                "/api/v1/teams/{teamId}/workspaces/{workspaceId}/sleep",
                pathParams,
              )
            : await apiClient.POST(
                "/api/v1/teams/{teamId}/workspaces/{workspaceId}/stop",
                pathParams,
              );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(
            res.error,
            `Failed to ${vars.action} workspace`,
          ),
        );
      }
      return res.data;
    },
    onSuccess: (result) => {
      void queryClient.invalidateQueries({
        queryKey: ["team-workspaces", team.id],
      });
      setActionError(null);
      if (result.sleptWorkspaceIds.length > 0) {
        setSleptNotice(
          `LRU slept ${String(result.sleptWorkspaceIds.length)} workspace(s) to fit RAM budget.`,
        );
      }
    },
    onError: (err) => {
      setActionError(
        err instanceof Error ? err.message : "Workspace action failed",
      );
    },
  });

  const updateLimitsMutation = useMutation({
    mutationFn: async (draft: {
      workspaceId: string;
      cpu: string;
      ram: string;
      idle: string;
    }) => {
      const cpuMillicores = Number.parseInt(draft.cpu, 10);
      const memoryMb = Number.parseInt(draft.ram, 10);
      const idleTimeoutMinutes = Number.parseInt(draft.idle, 10);
      if (
        Number.isNaN(cpuMillicores) ||
        Number.isNaN(memoryMb) ||
        Number.isNaN(idleTimeoutMinutes)
      ) {
        throw new Error("Limits must be valid integers");
      }
      const res = await apiClient.PATCH(
        "/api/v1/teams/{teamId}/workspaces/{workspaceId}/limits",
        {
          params: { path: { teamId: team.id, workspaceId: draft.workspaceId } },
          body: { cpuMillicores, memoryMb, idleTimeoutMinutes },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to update limits"),
        );
      }
      return res.data;
    },
    onSuccess: (updated) => {
      queryClient.setQueryData<PersonalWorkspace[]>(
        ["team-workspaces", team.id],
        (prev) =>
          prev?.map((ws) => (ws.id === updated.id ? updated : ws)) ?? [updated],
      );
      setLimitsDraft(null);
      setActionError(null);
    },
    onError: (err) => {
      setActionError(
        err instanceof Error ? err.message : "Failed to update limits",
      );
    },
  });

  const handleCreateSubmit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (newName.trim() === "" || newBranch.trim() === "") {
      setActionError("Workspace name and branch are required");
      return;
    }
    setActionError(null);
    createWorkspaceMutation.mutate();
  };

  const handleLimitsSubmit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (
      activeWorkspace === undefined ||
      limitsDraft === null ||
      limitsDraft.workspaceId !== activeWorkspace.id
    ) {
      return;
    }
    setActionError(null);
    updateLimitsMutation.mutate(limitsDraft);
  };

  const activeTasks: ReadonlyArray<TaskCard> = (tasksQuery.data ?? [])
    .filter((t) => t.status === "in_progress" || t.status === "todo")
    .slice(0, 4);

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2 border border-zinc-800/80 bg-zinc-900/20 px-3.5 py-2.5 text-xs">
        <div className="flex flex-wrap items-center gap-2.5">
          {workspaces.length > 0 && activeWorkspace !== undefined && (
            <>
              <span
                className={`h-2 w-2 rounded-full ${STATUS_DOT[activeWorkspace.status]}`}
                aria-label={`Workspace status ${activeWorkspace.status}`}
              />
              <select
                aria-label="Active workspace"
                value={activeWorkspace.id}
                onChange={(e) => {
                  onSelectWorkspace(e.target.value);
                }}
                className="max-w-[220px] truncate border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100"
              >
                {workspaces.map((ws) => (
                  <option key={ws.id} value={ws.id}>
                    {ws.name} ({ws.status})
                  </option>
                ))}
              </select>

              {activeWorkspace.name !== activeWorkspace.branchName && (
                <span className="inline-flex items-center gap-1 border border-zinc-800 px-2 py-0.5 font-mono text-[11px] text-zinc-400">
                  <GitBranchIcon className="h-3 w-3" />
                  <span>{activeWorkspace.branchName}</span>
                </span>
              )}

              <span
                title={`directLogin=${String(activeWorkspace.directLoginAllowed)}, upstreamSecrets=${String(activeWorkspace.upstreamSecretsInWorkspace)}`}
                className="inline-flex items-center gap-1 border border-zinc-800 px-2 py-0.5 font-mono text-[11px] text-zinc-300"
              >
                <ShieldIcon className="h-3 w-3 text-zinc-400" />
                <span>{policyLabel(activeWorkspace)}</span>
              </span>
            </>
          )}

          <button
            type="button"
            onClick={() => {
              setCreateOpen((prev) => !prev);
            }}
            className="inline-flex items-center gap-1 border border-zinc-800 px-2.5 py-1 text-zinc-300 hover:bg-zinc-900"
          >
            <PlusIcon className="h-3.5 w-3.5" />
            <span>New Desk</span>
          </button>
        </div>

        {activeWorkspace !== undefined &&
          (activeWorkspaceOwnerMatches ? (
            <div className="flex flex-wrap items-center gap-1.5">
              {activeWorkspace.status !== "running" && (
                <button
                  type="button"
                  disabled={lifecycleMutation.isPending}
                  onClick={() => {
                    lifecycleMutation.mutate({
                      workspaceId: activeWorkspace.id,
                      action: "start",
                    });
                  }}
                  className="inline-flex items-center gap-1 border border-zinc-700 bg-zinc-100 px-2.5 py-1 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                >
                  <PlayIcon className="h-3 w-3" />
                  <span>Start / Wake</span>
                </button>
              )}
              {sleepLimitsEnabled && activeWorkspace.status === "running" && (
                <button
                  type="button"
                  disabled={lifecycleMutation.isPending}
                  onClick={() => {
                    lifecycleMutation.mutate({
                      workspaceId: activeWorkspace.id,
                      action: "sleep",
                    });
                  }}
                  className="inline-flex items-center gap-1 border border-zinc-800 px-2.5 py-1 text-zinc-300 hover:bg-zinc-900 disabled:opacity-50"
                >
                  <MoonIcon className="h-3 w-3" />
                  <span>Sleep</span>
                </button>
              )}
              {activeWorkspace.status !== "stopped" && (
                <button
                  type="button"
                  disabled={lifecycleMutation.isPending}
                  onClick={() => {
                    lifecycleMutation.mutate({
                      workspaceId: activeWorkspace.id,
                      action: "stop",
                    });
                  }}
                  className="inline-flex items-center gap-1 border border-zinc-800 px-2.5 py-1 text-zinc-300 hover:bg-zinc-900 disabled:opacity-50"
                >
                  <SquareIcon className="h-3 w-3" />
                  <span>Stop</span>
                </button>
              )}
              {sleepLimitsEnabled && (
                <button
                  type="button"
                  onClick={() => {
                    setLimitsDraft((prev) =>
                      prev !== null && prev.workspaceId === activeWorkspace.id
                        ? null
                        : {
                            workspaceId: activeWorkspace.id,
                            cpu: String(activeWorkspace.cpuMillicores),
                            ram: String(activeWorkspace.memoryMb),
                            idle: String(activeWorkspace.idleTimeoutMinutes),
                          },
                    );
                  }}
                  className="inline-flex items-center gap-1 border border-zinc-800 px-2.5 py-1 text-zinc-300 hover:bg-zinc-900"
                >
                  <SlidersIcon className="h-3 w-3" />
                  <span>Limits</span>
                </button>
              )}
            </div>
          ) : (
            <span className="border border-zinc-800 px-2 py-0.5 font-mono text-[11px] text-zinc-500">
              Read-only · teammate workspace
            </span>
          ))}
      </div>

      {createOpen && (
        <form
          onSubmit={handleCreateSubmit}
          className="flex flex-wrap items-end gap-2.5 border border-zinc-800 bg-zinc-950 p-3.5 text-xs"
        >
          <div className="min-w-[180px] flex-1">
            <label htmlFor="ws-name" className="block text-zinc-400">
              Desk name
            </label>
            <input
              id="ws-name"
              placeholder="auth-refactor"
              value={newName}
              onChange={(e) => {
                setNewName(e.target.value);
              }}
              className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
            />
          </div>
          <div className="min-w-[200px] flex-1">
            <label htmlFor="ws-branch" className="block text-zinc-400">
              Git branch
            </label>
            <input
              id="ws-branch"
              value={newBranch}
              onChange={(e) => {
                setNewBranch(e.target.value);
              }}
              className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
            />
          </div>
          <button
            type="submit"
            disabled={createWorkspaceMutation.isPending}
            className="border border-zinc-700 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
          >
            Provision T3 Code
          </button>
        </form>
      )}

      {limitsDraft !== null &&
        activeWorkspace !== undefined &&
        activeWorkspaceOwnerMatches &&
        limitsDraft.workspaceId === activeWorkspace.id && (
          <form
            onSubmit={handleLimitsSubmit}
            className="flex flex-wrap items-end gap-3 border border-zinc-800 bg-zinc-950 p-3.5 text-xs"
          >
            <div>
              <label htmlFor="ws-cpu" className="block text-zinc-400">
                CPU (millicores)
              </label>
              <input
                id="ws-cpu"
                type="number"
                min={500}
                max={8000}
                value={limitsDraft.cpu}
                onChange={(e) => {
                  const val = e.target.value;
                  setLimitsDraft((prev) =>
                    prev === null ? null : { ...prev, cpu: val },
                  );
                }}
                className="mt-1 w-28 border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-zinc-100 tabular-nums"
              />
            </div>
            <div>
              <label htmlFor="ws-ram" className="block text-zinc-400">
                RAM (MB)
              </label>
              <input
                id="ws-ram"
                type="number"
                min={512}
                max={8192}
                value={limitsDraft.ram}
                onChange={(e) => {
                  const val = e.target.value;
                  setLimitsDraft((prev) =>
                    prev === null ? null : { ...prev, ram: val },
                  );
                }}
                className="mt-1 w-28 border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-zinc-100 tabular-nums"
              />
            </div>
            <div>
              <label htmlFor="ws-idle" className="block text-zinc-400">
                Idle sleep (min)
              </label>
              <input
                id="ws-idle"
                type="number"
                min={5}
                max={240}
                value={limitsDraft.idle}
                onChange={(e) => {
                  const val = e.target.value;
                  setLimitsDraft((prev) =>
                    prev === null ? null : { ...prev, idle: val },
                  );
                }}
                className="mt-1 w-28 border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-zinc-100 tabular-nums"
              />
            </div>
            <button
              type="submit"
              disabled={updateLimitsMutation.isPending}
              className="border border-zinc-700 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
            >
              Save limits
            </button>
          </form>
        )}

      {sleptNotice !== null && (
        <p className="border border-amber-900/60 bg-amber-950/20 px-3 py-1.5 text-xs text-amber-300">
          {sleptNotice}
        </p>
      )}

      {actionError !== null && (
        <p
          role="alert"
          className="border border-red-900/70 bg-red-950/30 px-3 py-2 text-xs text-red-300"
        >
          {actionError}
        </p>
      )}

      {workspacesQuery.isError && (
        <p role="alert" className="text-xs text-red-400">
          {extractApiErrorMessage(
            workspacesQuery.error,
            "Failed to load workspaces",
          )}
        </p>
      )}

      {workspacesQuery.isPending ? (
        <p className="py-8 text-xs text-zinc-500">Loading My Desk...</p>
      ) : activeWorkspace === undefined ? (
        <div className="border border-zinc-800/80 bg-zinc-900/20 p-6 text-xs text-zinc-400">
          <p className="text-zinc-200">No personal workspace running yet.</p>
          <p className="mt-1 text-zinc-500">
            Provision a T3 Code desk above or launch directly from a task card.
          </p>
          {taskBoardEnabled && (
            <button
              type="button"
              onClick={onOpenTasks}
              className="mt-3 border border-zinc-700 px-3 py-1.5 text-zinc-200 hover:bg-zinc-900"
            >
              Go to Task Board
            </button>
          )}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-3 lg:grid-cols-12">
          <aside className="space-y-2 border border-zinc-800/80 bg-zinc-900/20 p-3 text-xs lg:col-span-3">
            <div className="flex items-center justify-between text-zinc-400">
              <span>Workspaces</span>
              <span className="font-mono tabular-nums">
                {String(workspaces.length)}
              </span>
            </div>
            <ul className="space-y-1">
              {workspaces.map((ws) => (
                <li key={ws.id}>
                  <button
                    type="button"
                    onClick={() => {
                      onSelectWorkspace(ws.id);
                    }}
                    className={`flex w-full items-center justify-between gap-2 border px-2.5 py-1.5 text-left ${
                      ws.id === activeWorkspace.id
                        ? "border-zinc-700 bg-zinc-900 text-zinc-100"
                        : "border-transparent text-zinc-400 hover:bg-zinc-900/50"
                    }`}
                  >
                    <span className="min-w-0 truncate font-mono">{ws.name}</span>
                    <span
                      className={`h-1.5 w-1.5 shrink-0 rounded-full ${STATUS_DOT[ws.status]}`}
                    />
                  </button>
                </li>
              ))}
            </ul>

            <div className="space-y-1.5 border-t border-zinc-800/80 pt-2.5 font-mono text-[11px] text-zinc-400">
              <div className="flex items-center justify-between">
                <span className="inline-flex items-center gap-1">
                  <CpuIcon className="h-3 w-3" />
                  <span>Compute</span>
                </span>
                <span className="tabular-nums">
                  {String(activeWorkspace.cpuMillicores)}m ·{" "}
                  {String(activeWorkspace.memoryMb)}MB
                </span>
              </div>
              <div className="flex items-center justify-between">
                <span>Idle sleep</span>
                <span className="tabular-nums">
                  {String(activeWorkspace.idleTimeoutMinutes)}m
                </span>
              </div>
              <div className="flex items-center justify-between">
                <span>Upstream secrets</span>
                <span>0 in container</span>
              </div>
            </div>
          </aside>

          <section className="flex min-h-[300px] flex-col justify-between border border-zinc-800/80 bg-zinc-950 p-4 text-xs lg:col-span-5">
            <div className="space-y-3">
              <div className="flex items-center justify-between border-b border-zinc-800/80 pb-2.5">
                <div className="flex items-center gap-2">
                  <TerminalIcon className="h-4 w-4 text-zinc-300" />
                  <span className="font-medium text-zinc-100">
                    T3 Code Session
                  </span>
                </div>
                {activeWorkspace.harnessUrl !== "" &&
                  activeWorkspace.status === "running" && (
                    <a
                      href={activeWorkspace.harnessUrl}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex items-center gap-1 font-mono text-[11px] text-zinc-300 hover:text-white"
                    >
                      <span>Open Harness</span>
                      <ExternalLinkIcon className="h-3 w-3" />
                    </a>
                  )}
              </div>

              {activeWorkspace.status === "running" ? (
                <div className="space-y-2">
                  <p className="text-zinc-300">
                    Connected to Coder workspace on{" "}
                    <span className="font-mono text-zinc-100">
                      {activeWorkspace.branchName}
                    </span>
                    .
                  </p>
                  <p className="font-mono text-[11px] text-zinc-500">
                    Direct OAuth login:{" "}
                    {activeWorkspace.directLoginAllowed
                      ? "allowed (BYOS volume)"
                      : "disabled (LiteLLM virtual key enforced)"}
                  </p>
                  {activeWorkspace.harnessUrl !== "" && (
                    <p className="truncate font-mono text-[11px] text-zinc-500">
                      Endpoint: {activeWorkspace.harnessUrl}
                    </p>
                  )}
                </div>
              ) : (
                <div className="space-y-2 py-4 text-zinc-400">
                  <p className="text-zinc-200">
                    {activeWorkspace.status === "error"
                      ? "Workspace encountered a provisioning error."
                      : activeWorkspace.status === "sleeping"
                        ? "Workspace is sleeping."
                        : activeWorkspace.status === "creating"
                          ? "Workspace is provisioning..."
                          : "Workspace is stopped."}
                  </p>
                  <p className="text-zinc-500">
                    {activeWorkspace.status === "error"
                      ? "Verify Coder backend availability and retry Start / Wake."
                      : activeWorkspace.status === "sleeping"
                        ? "Sleeping containers consume 0 MB host RAM while keeping the mounted credential volume intact."
                        : activeWorkspace.status === "creating"
                          ? "Container startup and volume attachment are in progress."
                          : "Start / Wake to resume the T3 Code session and mounted volume."}
                  </p>
                </div>
              )}
            </div>

            <div className="border-t border-zinc-900 pt-2.5 font-mono text-[11px] text-zinc-500">
              Harness: t3_code · Claude Code + Codex + Chrome DevTools MCP
            </div>
          </section>

          <aside className="flex flex-col border border-zinc-800/80 bg-zinc-900/20 text-xs lg:col-span-4">
            <div className="flex border-b border-zinc-800/80">
              {(["diff", "preview", "docs"] as const).map((tab) => (
                <button
                  key={tab}
                  type="button"
                  onClick={() => {
                    setRightTab(tab);
                  }}
                  className={`flex-1 py-2 text-center capitalize transition-colors ${
                    rightTab === tab
                      ? "border-b border-zinc-100 text-zinc-100"
                      : "text-zinc-500 hover:text-zinc-300"
                  }`}
                >
                  {tab === "diff" ? "Diff / Terminal" : tab}
                </button>
              ))}
            </div>
            <div className="flex-1 p-3.5 text-zinc-400">
              {rightTab === "diff" && (
                <p>
                  Git diff & headless terminal attach cleanly once Coder session
                  streams are connected.
                </p>
              )}
              {rightTab === "preview" && (
                <p>
                  Preview artifacts and route checks arrive in Slice 3 (Branch
                  Arena).
                </p>
              )}
              {rightTab === "docs" && (
                <p>
                  Branch context & AGENTS.md guardrails loaded cleanly from team
                  workspace baseline.
                </p>
              )}
            </div>
          </aside>
        </div>
      )}

      {taskBoardEnabled && tasksQuery.isError && (
        <p
          role="alert"
          className="border border-red-900/70 bg-red-950/30 px-3 py-1.5 text-xs text-red-300"
        >
          {extractApiErrorMessage(tasksQuery.error, "Failed to load active tasks")}
        </p>
      )}

      {taskBoardEnabled && activeTasks.length > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-2 border border-zinc-800/80 bg-zinc-900/20 px-3.5 py-2 text-xs">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-zinc-500">Active tasks</span>
            {activeTasks.map((t) => (
              <span
                key={t.id}
                className="border border-zinc-800 bg-zinc-950 px-2 py-0.5 font-mono text-[11px] text-zinc-300"
              >
                #{String(t.seqNumber)} {t.title}
              </span>
            ))}
          </div>
          <button
            type="button"
            onClick={onOpenTasks}
            className="text-zinc-400 hover:text-zinc-200"
          >
            Open Task Board
          </button>
        </div>
      )}
    </div>
  );
}
