import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type SubmitEvent } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import {
  hasCapability,
  type GitRepository,
  type TaskCard,
  type TaskKind,
  type TaskPriority,
  type TaskStatus,
  type Team,
} from "../../api/types.ts";
import {
  BugIcon,
  CloseIcon,
  ExternalLinkIcon,
  FolderGitIcon,
  GitBranchIcon,
  PlayIcon,
  PlusIcon,
  RefreshIcon,
} from "../../shared/ui/Icons.tsx";

const COLUMNS: ReadonlyArray<{ key: TaskStatus; label: string }> = [
  { key: "todo", label: "Todo" },
  { key: "in_progress", label: "In Progress" },
  { key: "in_review", label: "In Review" },
  { key: "done", label: "Done" },
];

const KIND_LABELS: Record<TaskKind, string> = {
  task: "Task",
  bug: "Bug",
  doc: "Doc",
};

const PRIORITY_STYLES: Record<TaskPriority, string> = {
  urgent: "border-red-900/70 text-red-300",
  high: "border-amber-800/70 text-amber-300",
  medium: "border-zinc-700 text-zinc-300",
  low: "border-zinc-800 text-zinc-500",
};

interface CreateTaskModalProps {
  open: boolean;
  teamId: string;
  repos: ReadonlyArray<GitRepository>;
  reposError?: string | null;
  onClose: () => void;
  onCreated?: (task: TaskCard) => void;
}

export function CreateTaskModal({
  open,
  teamId,
  repos,
  reposError = null,
  onClose,
  onCreated,
}: CreateTaskModalProps) {
  const queryClient = useQueryClient();
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [kind, setKind] = useState<TaskKind>("task");
  const [priority, setPriority] = useState<TaskPriority>("medium");
  const [repoId, setRepoId] = useState("");
  const [error, setError] = useState<string | null>(null);

  const createMutation = useMutation({
    mutationFn: async () => {
      const res = await apiClient.POST("/api/v1/teams/{teamId}/tasks", {
        params: { path: { teamId } },
        body: {
          title: title.trim(),
          description: description.trim(),
          kind,
          priority,
          ...(repoId !== "" ? { repoId } : {}),
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to create task"),
        );
      }
      return res.data;
    },
    onSuccess: (created) => {
      queryClient.setQueryData<TaskCard[]>(["team-tasks", teamId], (prev) =>
        prev === undefined ? [created] : [created, ...prev],
      );
      setTitle("");
      setDescription("");
      setKind("task");
      setPriority("medium");
      setError(null);
      onCreated?.(created);
      onClose();
    },
    onError: (err) => {
      setError(err instanceof Error ? err.message : "Failed to create task");
    },
  });

  if (!open) {
    return null;
  }

  const handleSubmit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (title.trim() === "") {
      setError("Task title is required");
      return;
    }
    setError(null);
    createMutation.mutate();
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Create task"
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 px-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-md border border-zinc-800 bg-zinc-950 p-5 text-zinc-100"
        onClick={(e) => {
          e.stopPropagation();
        }}
      >
        <div className="mb-4 flex items-center justify-between border-b border-zinc-800/80 pb-3">
          <h2 className="text-[15px] font-semibold text-zinc-100">New Task</h2>
          <button
            type="button"
            aria-label="Close create task modal"
            onClick={onClose}
            className="flex h-7 w-7 items-center justify-center text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100"
          >
            <CloseIcon className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="space-y-3 text-xs">
          <div>
            <label htmlFor="task-title" className="block text-zinc-400">
              Title
            </label>
            <input
              id="task-title"
              autoFocus
              required
              value={title}
              onChange={(e) => {
                setTitle(e.target.value);
              }}
              placeholder="Implement OAuth PKCE callback"
              className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 text-zinc-100 outline-none focus:border-zinc-500"
            />
          </div>

          <div className="grid grid-cols-2 gap-2.5">
            <div>
              <label htmlFor="task-kind" className="block text-zinc-400">
                Kind
              </label>
              <select
                id="task-kind"
                value={kind}
                onChange={(e) => {
                  setKind(e.target.value as TaskKind);
                }}
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1.5 text-zinc-100"
              >
                <option value="task">Task</option>
                <option value="bug">Bug</option>
                <option value="doc">Doc</option>
              </select>
            </div>
            <div>
              <label htmlFor="task-priority" className="block text-zinc-400">
                Priority
              </label>
              <select
                id="task-priority"
                value={priority}
                onChange={(e) => {
                  setPriority(e.target.value as TaskPriority);
                }}
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1.5 text-zinc-100"
              >
                <option value="low">Low</option>
                <option value="medium">Medium</option>
                <option value="high">High</option>
                <option value="urgent">Urgent</option>
              </select>
            </div>
          </div>

          {repos.length > 0 && (
            <div>
              <label htmlFor="task-repo" className="block text-zinc-400">
                Repository (optional)
              </label>
              <select
                id="task-repo"
                value={repoId}
                onChange={(e) => {
                  setRepoId(e.target.value);
                }}
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1.5 font-mono text-zinc-100"
              >
                <option value="">No linked repository</option>
                {repos.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.owner}/{r.repoName}
                  </option>
                ))}
              </select>
            </div>
          )}

          <div>
            <label htmlFor="task-desc" className="block text-zinc-400">
              Notes
            </label>
            <textarea
              id="task-desc"
              rows={2}
              value={description}
              onChange={(e) => {
                setDescription(e.target.value);
              }}
              placeholder="Acceptance criteria or issue context"
              className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 text-zinc-100 outline-none focus:border-zinc-500"
            />
          </div>

          {reposError !== null && (
            <p role="alert" className="text-red-400">
              {reposError}
            </p>
          )}

          {error !== null && (
            <p role="alert" className="text-red-400">
              {error}
            </p>
          )}

          <div className="flex justify-end gap-2 pt-2">
            <button
              type="button"
              onClick={onClose}
              className="border border-zinc-800 px-3 py-1.5 text-zinc-300 hover:bg-zinc-900"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={createMutation.isPending}
              className="border border-zinc-700 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
            >
              Create Task
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}

interface TaskBoardViewProps {
  team: Team;
  onOpenCreateTask: () => void;
  onOpenDeskForWorkspace: (workspaceId: string) => void;
  onOpenBugDetail?: (taskId: string) => void;
}

export function TaskBoardView({
  team,
  onOpenCreateTask,
  onOpenDeskForWorkspace,
  onOpenBugDetail,
}: TaskBoardViewProps) {
  const queryClient = useQueryClient();
  const [connectOpen, setConnectOpen] = useState(false);
  const [repoRemoteUrl, setRepoRemoteUrl] = useState("");
  const [repoOwner, setRepoOwner] = useState("");
  const [repoName, setRepoName] = useState("");
  const [repoBranch, setRepoBranch] = useState("main");
  const [repoToken, setRepoToken] = useState("");
  const [boardError, setBoardError] = useState<string | null>(null);
  const [syncNotice, setSyncNotice] = useState<string | null>(null);
  const [ciSecretNotice, setCiSecretNotice] = useState<{
    repoLabel: string;
    secret: string;
  } | null>(null);
  const [kindFilter, setKindFilter] = useState<"all" | "bug">("all");
  const [launchingTaskId, setLaunchingTaskId] = useState<string | null>(null);

  const launchAllowed =
    hasCapability(team, "task_branch_launch") &&
    hasCapability(team, "my_desk_cli");
  const bugDetailsAllowed =
    hasCapability(team, "bug_floating_ball") ||
    hasCapability(team, "qa_desk_view");
  const previewArtifactsEnabled = hasCapability(team, "preview_artifacts");

  const reposQuery = useQuery({
    queryKey: ["team-repos", team.id],
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/repos", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load repositories"),
        );
      }
      return res.data.items;
    },
  });

  const tasksQuery = useQuery({
    queryKey: ["team-tasks", team.id],
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/tasks", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load task board"),
        );
      }
      return res.data.items;
    },
  });

  const connectRepoMutation = useMutation({
    mutationFn: async () => {
      const res = await apiClient.POST("/api/v1/teams/{teamId}/repos", {
        params: { path: { teamId: team.id } },
        body: {
          name: `${repoOwner.trim()}/${repoName.trim()}`,
          owner: repoOwner.trim(),
          repoName: repoName.trim(),
          remoteUrl: repoRemoteUrl.trim(),
          defaultBranch: repoBranch.trim() || "main",
          ...(repoToken.trim() !== "" ? { accessToken: repoToken.trim() } : {}),
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to connect repository"),
        );
      }
      return res.data;
    },
    onSuccess: (created) => {
      queryClient.setQueryData<GitRepository[]>(
        ["team-repos", team.id],
        (prev) => (prev === undefined ? [created] : [...prev, created]),
      );
      setRepoRemoteUrl("");
      setRepoOwner("");
      setRepoName("");
      setRepoToken("");
      setConnectOpen(false);
      setBoardError(null);
    },
    onError: (err) => {
      setBoardError(
        err instanceof Error ? err.message : "Failed to connect repository",
      );
    },
  });

  const syncRepoMutation = useMutation({
    mutationFn: async (repoId: string) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/repos/{repoId}/sync",
        { params: { path: { teamId: team.id, repoId } } },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Repository sync failed"),
        );
      }
      return res.data;
    },
    onSuccess: (result) => {
      queryClient.setQueryData<GitRepository[]>(
        ["team-repos", team.id],
        (prev) =>
          prev?.map((r) => (r.id === result.repo.id ? result.repo : r)) ?? [
            result.repo,
          ],
      );
      void queryClient.invalidateQueries({ queryKey: ["team-tasks", team.id] });
      setBoardError(null);
      setSyncNotice(
        `Synced ${result.repo.owner}/${result.repo.repoName}: ${String(result.eventsProcessed)} new, ${String(result.duplicatesSkipped)} skipped`,
      );
    },
    onError: (err) => {
      setBoardError(
        err instanceof Error ? err.message : "Repository sync failed",
      );
    },
  });

  const moveTaskMutation = useMutation({
    mutationFn: async (vars: { taskId: string; status: TaskStatus }) => {
      const res = await apiClient.PATCH(
        "/api/v1/teams/{teamId}/tasks/{taskId}",
        {
          params: { path: { teamId: team.id, taskId: vars.taskId } },
          body: { status: vars.status },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to update task status"),
        );
      }
      return res.data;
    },
    onMutate: (vars) => {
      void queryClient.cancelQueries({ queryKey: ["team-tasks", team.id] });
      const previous = queryClient.getQueryData<TaskCard[]>([
        "team-tasks",
        team.id,
      ]);
      queryClient.setQueryData<TaskCard[]>(["team-tasks", team.id], (old) =>
        old?.map((task) =>
          task.id === vars.taskId ? { ...task, status: vars.status } : task,
        ),
      );
      return { previous };
    },
    onError: (err, _vars, ctx) => {
      if (ctx?.previous !== undefined) {
        queryClient.setQueryData(["team-tasks", team.id], ctx.previous);
      }
      setBoardError(
        err instanceof Error ? err.message : "Failed to update task status",
      );
    },
    onSuccess: (updated) => {
      queryClient.setQueryData<TaskCard[]>(["team-tasks", team.id], (old) =>
        old?.map((task) => (task.id === updated.id ? updated : task)),
      );
      setBoardError(null);
    },
  });

  const launchMutation = useMutation({
    mutationFn: async (taskId: string) => {
      setLaunchingTaskId(taskId);
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/tasks/{taskId}/launch",
        {
          params: { path: { teamId: team.id, taskId } },
          body: {},
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to launch My Desk"),
        );
      }
      return res.data;
    },
    onSuccess: (launched) => {
      queryClient.setQueryData<TaskCard[]>(["team-tasks", team.id], (old) =>
        old?.map((task) => (task.id === launched.task.id ? launched.task : task)),
      );
      void queryClient.invalidateQueries({
        queryKey: ["team-workspaces", team.id],
      });
      setBoardError(null);
      setLaunchingTaskId(null);
      onOpenDeskForWorkspace(launched.workspace.id);
    },
    onError: (err) => {
      setLaunchingTaskId(null);
      setBoardError(
        err instanceof Error ? err.message : "Failed to launch My Desk",
      );
    },
  });

  const rotateCISecretMutation = useMutation({
    mutationFn: async (repo: GitRepository) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/repos/{repoId}/ci-secret",
        { params: { path: { teamId: team.id, repoId: repo.id } } },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to rotate CI secret"),
        );
      }
      return { repo, data: res.data };
    },
    onSuccess: ({ repo, data }) => {
      queryClient.setQueryData<GitRepository[]>(
        ["team-repos", team.id],
        (prev) =>
          prev?.map((r) =>
            r.id === repo.id
              ? { ...r, hasCiWebhookSecret: data.hasCiWebhookSecret }
              : r,
          ),
      );
      setCiSecretNotice({
        repoLabel: `${repo.owner}/${repo.repoName}`,
        secret: data.ciWebhookSecret,
      });
      setBoardError(null);
    },
    onError: (err) => {
      setBoardError(
        err instanceof Error ? err.message : "Failed to rotate CI secret",
      );
    },
  });

  const handleConnectSubmit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (
      repoRemoteUrl.trim() === "" ||
      repoOwner.trim() === "" ||
      repoName.trim() === ""
    ) {
      setBoardError("Remote URL, owner, and repository name are required");
      return;
    }
    setBoardError(null);
    connectRepoMutation.mutate();
  };

  const repos = reposQuery.data ?? [];
  const tasks = tasksQuery.data ?? [];
  const bugCount = tasks.filter((t) => t.kind === "bug").length;
  const visibleTasks =
    kindFilter === "bug" ? tasks.filter((t) => t.kind === "bug") : tasks;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2 border border-zinc-800/80 bg-zinc-900/20 px-3.5 py-2.5 text-xs">
        <div className="flex flex-wrap items-center gap-2">
          <span className="inline-flex items-center gap-1.5 text-zinc-400">
            <FolderGitIcon className="h-3.5 w-3.5" />
            <span>Repos</span>
          </span>
          {reposQuery.isPending ? (
            <span className="text-zinc-500">Loading...</span>
          ) : repos.length === 0 ? (
            <span className="text-zinc-500">No repository connected</span>
          ) : (
            repos.map((r) => (
              <div
                key={r.id}
                className="inline-flex items-center gap-2 border border-zinc-800 bg-zinc-950 px-2 py-1"
              >
                <span className="font-mono text-zinc-200">
                  {r.owner}/{r.repoName}
                </span>
                {r.lastCommitSha !== "" && (
                  <span className="font-mono text-[11px] text-zinc-500">
                    {r.lastCommitSha.slice(0, 7)}
                  </span>
                )}
                <button
                  type="button"
                  aria-label={`Sync ${r.owner}/${r.repoName}`}
                  disabled={syncRepoMutation.isPending}
                  onClick={() => {
                    syncRepoMutation.mutate(r.id);
                  }}
                  className="inline-flex items-center gap-1 text-zinc-400 hover:text-zinc-100 disabled:opacity-50"
                >
                  <RefreshIcon className="h-3 w-3" />
                  <span>Sync</span>
                </button>
                {previewArtifactsEnabled && (
                  <button
                    type="button"
                    aria-label={`Rotate CI secret for ${r.owner}/${r.repoName}`}
                    disabled={rotateCISecretMutation.isPending}
                    onClick={() => {
                      rotateCISecretMutation.mutate(r);
                    }}
                    className="border-l border-zinc-800 pl-2 font-mono text-[10px] text-zinc-400 hover:text-zinc-100 disabled:opacity-50"
                  >
                    CI Secret
                  </button>
                )}
              </div>
            ))
          )}
        </div>

        <div className="flex items-center gap-2">
          <div
            role="group"
            aria-label="Filter task kind"
            className="inline-flex border border-zinc-800 bg-zinc-950 p-0.5"
          >
            <button
              type="button"
              aria-pressed={kindFilter === "all"}
              onClick={() => {
                setKindFilter("all");
              }}
              className={`px-2 py-0.5 ${
                kindFilter === "all"
                  ? "bg-zinc-800 text-zinc-100"
                  : "text-zinc-400 hover:text-zinc-200"
              }`}
            >
              All ({String(tasks.length)})
            </button>
            <button
              type="button"
              aria-pressed={kindFilter === "bug"}
              onClick={() => {
                setKindFilter("bug");
              }}
              className={`inline-flex items-center gap-1 px-2 py-0.5 ${
                kindFilter === "bug"
                  ? "bg-zinc-800 text-zinc-100"
                  : "text-zinc-400 hover:text-zinc-200"
              }`}
            >
              <BugIcon className="h-3 w-3" />
              <span>Bugs ({String(bugCount)})</span>
            </button>
          </div>
          <button
            type="button"
            onClick={() => {
              setConnectOpen((prev) => !prev);
            }}
            className="border border-zinc-800 px-2.5 py-1 text-zinc-300 hover:bg-zinc-900"
          >
            {connectOpen ? "Close repo form" : "Connect repo"}
          </button>
          <button
            type="button"
            onClick={onOpenCreateTask}
            className="inline-flex items-center gap-1 border border-zinc-700 bg-zinc-100 px-2.5 py-1 font-medium text-zinc-950 hover:bg-white"
          >
            <PlusIcon className="h-3.5 w-3.5" />
            <span>New Task</span>
            <span className="font-mono text-[10px] text-zinc-600">C</span>
          </button>
        </div>
      </div>

      {connectOpen && (
        <form
          onSubmit={handleConnectSubmit}
          className="grid grid-cols-1 gap-2.5 border border-zinc-800 bg-zinc-950 p-3.5 text-xs sm:grid-cols-6"
        >
          <input
            aria-label="Repository URL"
            placeholder="https://github.com/acme/web"
            value={repoRemoteUrl}
            onChange={(e) => {
              setRepoRemoteUrl(e.target.value);
            }}
            className="border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100 sm:col-span-2"
          />
          <input
            aria-label="Repository owner"
            placeholder="owner"
            value={repoOwner}
            onChange={(e) => {
              setRepoOwner(e.target.value);
            }}
            className="border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
          />
          <input
            aria-label="Repository name"
            placeholder="repo"
            value={repoName}
            onChange={(e) => {
              setRepoName(e.target.value);
            }}
            className="border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
          />
          <input
            aria-label="Default branch"
            placeholder="main"
            value={repoBranch}
            onChange={(e) => {
              setRepoBranch(e.target.value);
            }}
            className="border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
          />
          <div className="flex gap-2">
            <input
              type="password"
              aria-label="Access token"
              placeholder="Token (optional)"
              value={repoToken}
              onChange={(e) => {
                setRepoToken(e.target.value);
              }}
              className="min-w-0 flex-1 border border-zinc-800 bg-zinc-900/50 px-2 py-1.5 font-mono text-zinc-100"
            />
            <button
              type="submit"
              disabled={connectRepoMutation.isPending}
              className="border border-zinc-700 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
            >
              Add
            </button>
          </div>
        </form>
      )}

      {ciSecretNotice !== null && (
        <div className="flex flex-wrap items-center justify-between gap-2 border border-emerald-900/70 bg-emerald-950/20 px-3 py-2 font-mono text-xs text-emerald-300">
          <span>
            CI HMAC secret for {ciSecretNotice.repoLabel} (shown once):{" "}
            <strong className="text-white">{ciSecretNotice.secret}</strong>
          </span>
          <button
            type="button"
            aria-label="Dismiss CI secret notice"
            onClick={() => {
              setCiSecretNotice(null);
            }}
            className="text-emerald-300 hover:text-white"
          >
            <CloseIcon className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {syncNotice !== null && (
        <p className="border border-zinc-800 bg-zinc-900/40 px-3 py-1.5 font-mono text-xs text-zinc-300">
          {syncNotice}
        </p>
      )}

      {boardError !== null && (
        <p
          role="alert"
          className="border border-red-900/70 bg-red-950/30 px-3 py-2 text-xs text-red-300"
        >
          {boardError}
        </p>
      )}

      {reposQuery.isError && (
        <p role="alert" className="text-xs text-red-400">
          {extractApiErrorMessage(reposQuery.error, "Failed to load repos")}
        </p>
      )}

      {tasksQuery.isError ? (
        <p role="alert" className="text-xs text-red-400">
          {extractApiErrorMessage(tasksQuery.error, "Failed to load tasks")}
        </p>
      ) : tasksQuery.isPending ? (
        <p className="py-6 text-xs text-zinc-500">Loading task board...</p>
      ) : (
        <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-4">
          {COLUMNS.map((col) => {
            const colTasks = visibleTasks.filter((t) => t.status === col.key);
            return (
              <section
                key={col.key}
                aria-label={`${col.label} column`}
                className="flex min-h-[260px] flex-col border border-zinc-800/80 bg-zinc-900/20"
              >
                <div className="flex items-center justify-between border-b border-zinc-800/80 px-3 py-2 text-xs">
                  <span className="font-medium text-zinc-200">{col.label}</span>
                  <span className="font-mono text-zinc-500 tabular-nums">
                    {String(colTasks.length)}
                  </span>
                </div>

                <div className="flex-1 space-y-2 p-2.5">
                  {colTasks.length === 0 ? (
                    <p className="py-4 text-center text-[11px] text-zinc-600">
                      Empty
                    </p>
                  ) : (
                    colTasks.map((task) => (
                      <article
                        key={task.id}
                        className="space-y-2 border border-zinc-800 bg-zinc-950 p-2.5 text-xs"
                      >
                        <div className="flex items-center justify-between gap-2">
                          <span className="font-mono text-[11px] text-zinc-500 tabular-nums">
                            #{String(task.seqNumber)} · {KIND_LABELS[task.kind]}
                          </span>
                          <span
                            className={`border px-1.5 py-0.5 font-mono text-[10px] uppercase ${PRIORITY_STYLES[task.priority]}`}
                          >
                            {task.priority}
                          </span>
                        </div>

                        <h3 className="font-medium leading-snug text-zinc-100">
                          {task.title}
                        </h3>

                        {task.branchName !== "" && (
                          <div className="flex items-center gap-1.5 font-mono text-[11px] text-zinc-400">
                            <GitBranchIcon className="h-3 w-3 shrink-0" />
                            <span className="truncate">{task.branchName}</span>
                          </div>
                        )}

                        {task.prUrl !== "" && (
                          <a
                            href={task.prUrl}
                            target="_blank"
                            rel="noreferrer"
                            className="inline-flex items-center gap-1 font-mono text-[11px] text-zinc-400 hover:text-zinc-200"
                          >
                            <ExternalLinkIcon className="h-3 w-3" />
                            <span>{task.prStatus}</span>
                          </a>
                        )}

                        <div className="flex items-center justify-between gap-2 border-t border-zinc-900 pt-2">
                          <select
                            aria-label={`Status for ${task.title}`}
                            value={task.status}
                            onChange={(e) => {
                              moveTaskMutation.mutate({
                                taskId: task.id,
                                status: e.target.value as TaskStatus,
                              });
                            }}
                            className="border border-zinc-800 bg-zinc-900/50 px-1.5 py-0.5 text-[11px] text-zinc-300"
                          >
                            {COLUMNS.map((opt) => (
                              <option key={opt.key} value={opt.key}>
                                {opt.label}
                              </option>
                            ))}
                          </select>

                          <div className="flex items-center gap-1.5">
                            {task.kind === "bug" &&
                              bugDetailsAllowed &&
                              onOpenBugDetail !== undefined && (
                                <button
                                  type="button"
                                  onClick={() => {
                                    onOpenBugDetail(task.id);
                                  }}
                                  className="inline-flex items-center gap-1 border border-zinc-800 px-2 py-0.5 text-[11px] text-zinc-300 hover:bg-zinc-900"
                                >
                                  <BugIcon className="h-3 w-3" />
                                  <span>Bug Detail</span>
                                </button>
                              )}

                            {launchAllowed && (
                              <button
                                type="button"
                                disabled={
                                  launchMutation.isPending &&
                                  launchingTaskId === task.id
                                }
                                onClick={() => {
                                  launchMutation.mutate(task.id);
                                }}
                                className="inline-flex items-center gap-1 border border-zinc-700 px-2 py-0.5 text-[11px] text-zinc-200 hover:bg-zinc-900 disabled:opacity-50"
                              >
                                <PlayIcon className="h-3 w-3" />
                                <span>
                                  {task.workspaceId !== undefined
                                    ? "Open Desk"
                                    : "Launch Desk"}
                                </span>
                              </button>
                            )}
                          </div>
                        </div>
                      </article>
                    ))
                  )}
                </div>
              </section>
            );
          })}
        </div>
      )}
    </div>
  );
}
