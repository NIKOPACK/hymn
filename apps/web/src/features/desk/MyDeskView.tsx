import { safeHttpUrl } from "../../shared/url.ts";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState, type SubmitEvent } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import {
  hasCapability,
  type BlueprintRolePreset,
  type CloneWorkspaceSnapshotResponse,
  type CreateWorkspaceIDESessionResponse,
  type IDEClientKind,
  type PersonalWorkspace,
  type QAPreviewCandidate,
  type TaskCard,
  type Team,
  type WorkspaceSnapshot,
  type WorkspaceStatus,
} from "../../api/types.ts";
import type { BugReportContext } from "../../shared/bugs.ts";
import { useCloseFeatureModals } from "../../shared/hooks/useCloseFeatureModals.ts";
import {
  BugIcon,
  CameraIcon,
  CheckIcon,
  CloseIcon,
  CopyIcon,
  CpuIcon,
  DownloadIcon,
  ExternalLinkIcon,
  GitBranchIcon,
  LaptopIcon,
  LayersIcon,
  MonitorIcon,
  MoonIcon,
  PlayIcon,
  PlusIcon,
  ShieldIcon,
  SlidersIcon,
  SmartphoneIcon,
  SquareIcon,
  TerminalIcon,
  VideoIcon,
} from "../../shared/ui/Icons.tsx";
import { BotQueueStrip } from "./BotQueueStrip.tsx";
import { ContextFreshnessDocsPanel } from "./ContextFreshnessDocsPanel.tsx";
import { FileLaneCollisionPill } from "./FileLaneCollisionPill.tsx";
import { SkillshareStatusPill } from "./SkillshareStatusPill.tsx";

type RightTab = "diff" | "preview" | "docs";
type DeskMode = "workbench" | "qa_previews";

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
  onOpenReportBug?: (ctx: BugReportContext) => void;
  onOpenBugDetail?: (target: { bugId?: string; taskId?: string }) => void;
}

export function MyDeskView({
  team,
  selectedWorkspaceId,
  onSelectWorkspace,
  onOpenTasks,
  onOpenReportBug,
  onOpenBugDetail,
}: MyDeskViewProps) {
  const queryClient = useQueryClient();
  const [deskMode, setDeskMode] = useState<DeskMode>("workbench");
  const [selectedQaCandidateId, setSelectedQaCandidateId] = useState<
    string | null
  >(null);
  const [qaHeatmap, setQaHeatmap] = useState(false);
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
  const [selectedBlueprintId, setSelectedBlueprintId] = useState("");

  const [snapshotModalOpen, setSnapshotModalOpen] = useState(false);
  const [snapRecipientId, setSnapRecipientId] = useState("");
  const [snapNote, setSnapNote] = useState("");
  const [snapCommitSha, setSnapCommitSha] = useState("");
  const [snapDiff, setSnapDiff] = useState("");
  const [snapUntracked, setSnapUntracked] = useState("");
  const [snapUntrackedContents, setSnapUntrackedContents] = useState<
    Record<string, string>
  >({});
  const [snapT3State, setSnapT3State] = useState<
    Record<string, unknown> | undefined
  >(undefined);
  const [snapCaptureJson, setSnapCaptureJson] = useState("");
  const [snapCaptureNotice, setSnapCaptureNotice] = useState<string | null>(
    null,
  );
  const [cloneNotice, setCloneNotice] = useState<CloneWorkspaceSnapshotResponse | null>(null);
  const [promoteSnap, setPromoteSnap] = useState<WorkspaceSnapshot | null>(null);
  const [promoteName, setPromoteName] = useState("");
  const [promotePreset, setPromotePreset] = useState<BlueprintRolePreset>("dev");

  const [ideModalOpen, setIdeModalOpen] = useState(false);
  const [ideClientKind, setIdeClientKind] = useState<IDEClientKind>("vscode");
  const [idePublicKeyDraft, setIdePublicKeyDraft] = useState<{
    workspaceId: string;
    value: string;
  } | null>(null);
  const [latestIdeBridge, setLatestIdeBridge] = useState<{
    workspaceId: string;
    data: CreateWorkspaceIDESessionResponse;
  } | null>(null);
  const [copiedSshSessionId, setCopiedSshSessionId] = useState<string | null>(
    null,
  );

  useCloseFeatureModals(() => {
    setSnapshotModalOpen(false);
    setPromoteSnap(null);
    setIdeModalOpen(false);
  });

  const sleepLimitsEnabled = hasCapability(team, "workspace_sleep_limit");
  const taskBoardEnabled = hasCapability(team, "simple_task_board");
  const blueprintsEnabled = hasCapability(team, "workspace_blueprints");
  const snapshotHandoffEnabled = hasCapability(team, "workspace_snapshot_handoff");
  const ideBridgeEnabled = hasCapability(team, "local_ide_bridge");
  const qaDeskEnabled = hasCapability(team, "qa_desk_view");
  const skillshareEnabled = hasCapability(team, "skillshare_sync");
  const contextFreshnessEnabled = hasCapability(team, "context_freshness");
  const fileLaneGuardEnabled = hasCapability(team, "file_lane_guard");
  const teamBotsEnabled = hasCapability(team, "team_bots");

  const qaPreviewsQuery = useQuery({
    queryKey: ["qa-previews", team.id],
    enabled: qaDeskEnabled,
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/qa/previews", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load QA previews"),
        );
      }
      return res.data.items;
    },
  });

  const qaBugsQuery = useQuery({
    queryKey: ["team-bugs", team.id],
    enabled: qaDeskEnabled && deskMode === "qa_previews",
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/bugs", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load bug reports"),
        );
      }
      return res.data.items;
    },
  });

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

  const blueprintsQuery = useQuery({
    queryKey: ["team-blueprints", team.id],
    enabled: blueprintsEnabled,
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/blueprints", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load blueprints"),
        );
      }
      return res.data.items;
    },
  });

  const snapshotsQuery = useQuery({
    queryKey: ["team-snapshots", team.id],
    enabled: snapshotHandoffEnabled,
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/snapshots", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load snapshots"),
        );
      }
      return res.data.items;
    },
  });

  const membersQuery = useQuery({
    queryKey: ["team-members", team.id],
    enabled: snapshotHandoffEnabled && snapshotModalOpen,
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/members", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        return [];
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

  const ideSessionsQuery = useQuery({
    queryKey: ["ide-sessions", team.id, activeWorkspaceId ?? ""],
    enabled:
      ideBridgeEnabled &&
      ideModalOpen &&
      activeWorkspaceId !== undefined &&
      activeWorkspaceOwnerMatches,
    queryFn: async () => {
      if (activeWorkspaceId === undefined) {
        return [];
      }
      const res = await apiClient.GET(
        "/api/v1/teams/{teamId}/workspaces/{workspaceId}/ide-bridge",
        {
          params: { path: { teamId: team.id, workspaceId: activeWorkspaceId } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load IDE sessions"),
        );
      }
      return res.data.items;
    },
  });

  const visibleIdeBridge =
    latestIdeBridge !== null && latestIdeBridge.workspaceId === activeWorkspaceId
      ? latestIdeBridge.data
      : null;

  const idePublicKey =
    idePublicKeyDraft !== null &&
    idePublicKeyDraft.workspaceId === activeWorkspaceId
      ? idePublicKeyDraft.value
      : "";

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
          ...(selectedBlueprintId !== ""
            ? { blueprintId: selectedBlueprintId }
            : {}),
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
      setSelectedBlueprintId("");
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

  const handleLoadCaptureJson = () => {
    const trimmed = snapCaptureJson.trim();
    if (trimmed === "") {
      setSnapCaptureNotice("Paste JSON output from hymn-snapshot-capture first");
      return;
    }
    let parsed: unknown;
    try {
      parsed = JSON.parse(trimmed);
    } catch {
      setSnapCaptureNotice("Invalid JSON in capture payload");
      return;
    }
    if (
      typeof parsed !== "object" ||
      parsed === null ||
      Array.isArray(parsed)
    ) {
      setSnapCaptureNotice("Capture payload must be a JSON object");
      return;
    }
    const obj = parsed as Record<string, unknown>;
    if (typeof obj["commitSha"] === "string") {
      setSnapCommitSha(obj["commitSha"].trim());
    }
    if (typeof obj["dirtyDiffSummary"] === "string") {
      setSnapDiff(obj["dirtyDiffSummary"]);
    }
    let loadedUntrackedCount = 0;
    const nextContents: Record<string, string> = {};
    const rawContents = obj["untrackedFileContents"];
    if (
      typeof rawContents === "object" &&
      rawContents !== null &&
      !Array.isArray(rawContents)
    ) {
      for (const [k, v] of Object.entries(
        rawContents as Record<string, unknown>,
      )) {
        if (typeof v === "string") {
          nextContents[k] = v;
        }
      }
      loadedUntrackedCount = Object.keys(nextContents).length;
    }
    setSnapUntrackedContents(nextContents);

    const rawUntracked = obj["untrackedFiles"];
    if (Array.isArray(rawUntracked)) {
      const files = rawUntracked
        .filter((item): item is string => typeof item === "string")
        .map((item) => item.trim())
        .filter((item) => item !== "");
      setSnapUntracked(files.join(", "));
    } else if (loadedUntrackedCount > 0) {
      setSnapUntracked(Object.keys(nextContents).join(", "));
    }

    const rawT3 = obj["t3State"];
    if (
      typeof rawT3 === "object" &&
      rawT3 !== null &&
      !Array.isArray(rawT3)
    ) {
      setSnapT3State(rawT3 as Record<string, unknown>);
    } else {
      setSnapT3State(undefined);
    }
    setSnapCaptureNotice(
      `Loaded capture (${String(loadedUntrackedCount)} file content(s))`,
    );
  };

  const createSnapshotMutation = useMutation({
    mutationFn: async () => {
      const untracked = snapUntracked
        .split(",")
        .map((s) => s.trim())
        .filter((s) => s !== "");
      const allowedUntracked = new Set(untracked);
      const filteredUntrackedContents = Object.fromEntries(
        Object.entries(snapUntrackedContents).filter(([filePath]) =>
          allowedUntracked.has(filePath),
        ),
      );
      const encoder = new TextEncoder();
      const contentBytes = Object.values(filteredUntrackedContents).reduce(
        (sum, text) => sum + encoder.encode(text).length,
        0,
      );
      const res = await apiClient.POST("/api/v1/teams/{teamId}/snapshots", {
        params: { path: { teamId: team.id } },
        body: {
          ...(activeWorkspace !== undefined
            ? {
                sourceWorkspaceId: activeWorkspace.id,
                branchName: activeWorkspace.branchName,
              }
            : {}),
          ...(snapRecipientId !== ""
            ? { recipientMemberId: snapRecipientId }
            : {}),
          ...(snapCommitSha.trim() !== ""
            ? { commitSha: snapCommitSha.trim() }
            : {}),
          handoffNote: snapNote.trim(),
          dirtyDiffSummary: snapDiff,
          untrackedFiles: untracked,
          ...(Object.keys(filteredUntrackedContents).length > 0
            ? { untrackedFileContents: filteredUntrackedContents }
            : {}),
          ...(snapT3State !== undefined ? { t3State: snapT3State } : {}),
          sizeBytes: encoder.encode(snapDiff).length + contentBytes,
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to freeze snapshot"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: ["team-snapshots", team.id],
      });
      setSnapshotModalOpen(false);
      setSnapRecipientId("");
      setSnapNote("");
      setSnapCommitSha("");
      setSnapDiff("");
      setSnapUntracked("");
      setSnapUntrackedContents({});
      setSnapT3State(undefined);
      setSnapCaptureJson("");
      setSnapCaptureNotice(null);
      setActionError(null);
    },
    onError: (err) => {
      setActionError(
        err instanceof Error ? err.message : "Failed to freeze snapshot",
      );
    },
  });

  const cloneSnapshotMutation = useMutation({
    mutationFn: async (snapshotId: string) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/snapshots/{snapshotId}/clone",
        {
          params: { path: { teamId: team.id, snapshotId } },
          body: {},
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to clone snapshot"),
        );
      }
      return res.data;
    },
    onSuccess: (result) => {
      void queryClient.invalidateQueries({
        queryKey: ["team-workspaces", team.id],
      });
      onSelectWorkspace(result.workspace.id);
      setCloneNotice(result);
      setActionError(null);
    },
    onError: (err) => {
      setActionError(
        err instanceof Error ? err.message : "Failed to clone snapshot",
      );
    },
  });

  const promoteSnapshotMutation = useMutation({
    mutationFn: async (vars: {
      snapshotId: string;
      name: string;
      rolePreset: BlueprintRolePreset;
    }) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/snapshots/{snapshotId}/promote",
        {
          params: { path: { teamId: team.id, snapshotId: vars.snapshotId } },
          body: {
            name: vars.name.trim(),
            rolePreset: vars.rolePreset,
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to promote snapshot"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: ["team-blueprints", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["team-snapshots", team.id],
      });
      setPromoteSnap(null);
      setPromoteName("");
      setActionError(null);
    },
    onError: (err) => {
      setActionError(
        err instanceof Error ? err.message : "Failed to promote snapshot",
      );
    },
  });

  const createIdeSessionMutation = useMutation({
    mutationFn: async () => {
      if (activeWorkspace === undefined) {
        throw new Error("No active workspace");
      }
      const trimmedPublicKey = idePublicKey.trim();
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/workspaces/{workspaceId}/ide-bridge",
        {
          params: {
            path: { teamId: team.id, workspaceId: activeWorkspace.id },
          },
          body: {
            clientKind: ideClientKind,
            ttlMinutes: 120,
            ...(trimmedPublicKey !== "" ? { publicKey: trimmedPublicKey } : {}),
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to open IDE bridge"),
        );
      }
      return res.data;
    },
    onSuccess: (result) => {
      if (activeWorkspace !== undefined) {
        setLatestIdeBridge({ workspaceId: activeWorkspace.id, data: result });
      }
      setCopiedSshSessionId(null);
      setActionError(null);
      void queryClient.invalidateQueries({
        queryKey: ["ide-sessions", team.id, activeWorkspace?.id ?? ""],
      });
    },
    onError: (err) => {
      setActionError(
        err instanceof Error ? err.message : "Failed to open IDE bridge",
      );
    },
  });

  const revokeIdeSessionMutation = useMutation({
    mutationFn: async (sessionId: string) => {
      if (activeWorkspace === undefined) {
        throw new Error("No active workspace");
      }
      const res = await apiClient.DELETE(
        "/api/v1/teams/{teamId}/workspaces/{workspaceId}/ide-bridge/{sessionId}",
        {
          params: {
            path: {
              teamId: team.id,
              workspaceId: activeWorkspace.id,
              sessionId,
            },
          },
        },
      );
      if (!res.response.ok) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to revoke IDE session"),
        );
      }
      return sessionId;
    },
    onSuccess: (revokedSessionId) => {
      setLatestIdeBridge((prev) =>
        prev !== null && prev.data.session.id === revokedSessionId
          ? null
          : prev,
      );
      setCopiedSshSessionId((prev) =>
        prev === revokedSessionId ? null : prev,
      );
      void queryClient.invalidateQueries({
        queryKey: ["ide-sessions", team.id, activeWorkspace?.id ?? ""],
      });
    },
    onError: (err) => {
      setActionError(
        err instanceof Error ? err.message : "Failed to revoke IDE session",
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

  const launchQaDeskMutation = useMutation({
    mutationFn: async (cand: QAPreviewCandidate) => {
      const candRepoId = cand.repoId ?? "";
      const existing = workspaces.find(
        (ws) =>
          ws.memberId === team.currentMemberId &&
          ws.branchName === cand.branchName &&
          (ws.repoId ?? "") === candRepoId,
      );
      if (existing !== undefined) {
        if (existing.status !== "running") {
          const wakeRes = await apiClient.POST(
            "/api/v1/teams/{teamId}/workspaces/{workspaceId}/start",
            { params: { path: { teamId: team.id, workspaceId: existing.id } } },
          );
          if (!wakeRes.response.ok || wakeRes.data === undefined) {
            throw new Error(
              extractApiErrorMessage(
                wakeRes.error,
                "Failed to wake QA workspace",
              ),
            );
          }
          return wakeRes.data;
        }
        return { workspace: existing, sleptWorkspaceIds: [] as string[] };
      }

      const qaBlueprint = (blueprintsQuery.data ?? []).find(
        (bp) => bp.rolePreset === "qa",
      );
      const rawSlug =
        cand.previewRouteSlug !== ""
          ? cand.previewRouteSlug
          : cand.branchName.replace(/[^a-zA-Z0-9-]/g, "-");
      const qaName = `qa-${rawSlug}`.slice(0, 48);
      const res = await apiClient.POST("/api/v1/teams/{teamId}/workspaces", {
        params: { path: { teamId: team.id } },
        body: {
          name: qaName,
          branchName: cand.branchName,
          ...(cand.repoId !== undefined && cand.repoId !== ""
            ? { repoId: cand.repoId }
            : {}),
          ...(qaBlueprint !== undefined
            ? { blueprintId: qaBlueprint.id }
            : {}),
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to launch QA desk"),
        );
      }
      return res.data;
    },
    onSuccess: (result) => {
      void queryClient.invalidateQueries({
        queryKey: ["team-workspaces", team.id],
      });
      onSelectWorkspace(result.workspace.id);
      setDeskMode("workbench");
      setActionError(null);
      if (result.sleptWorkspaceIds.length > 0) {
        setSleptNotice(
          `LRU slept ${String(result.sleptWorkspaceIds.length)} idle workspace(s) to fit RAM budget.`,
        );
      }
    },
    onError: (err) => {
      setActionError(
        err instanceof Error ? err.message : "Failed to launch QA desk",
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

  const qaPreviews = qaPreviewsQuery.data ?? [];
  const selectedQaCandidate =
    qaPreviews.find((c) => c.candidateId === selectedQaCandidateId) ??
    qaPreviews[0];
  const qaPreviewUrl = safeHttpUrl(selectedQaCandidate?.previewUrl ?? "");
  const qaLink = qaPreviewUrl ?? safeHttpUrl(selectedQaCandidate?.installBinaryUrl ?? "");
  const harnessLink = safeHttpUrl(activeWorkspace?.harnessUrl ?? "");
  const candidateBugs = (qaBugsQuery.data ?? []).filter((b) => {
    if (selectedQaCandidate === undefined) {
      return false;
    }
    if (b.candidateId !== undefined && b.candidateId !== "") {
      return b.candidateId === selectedQaCandidate.candidateId;
    }
    return (
      b.branchName !== "" && b.branchName === selectedQaCandidate.branchName
    );
  });

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2 border border-zinc-800/80 bg-zinc-900/20 px-3.5 py-2.5 text-xs">
        <div className="flex flex-wrap items-center gap-2.5">
          {qaDeskEnabled && (
            <div
              role="tablist"
              aria-label="My Desk mode"
              className="inline-flex border border-zinc-800 bg-zinc-950 p-0.5"
            >
              <button
                type="button"
                role="tab"
                aria-selected={deskMode === "workbench"}
                onClick={() => {
                  setDeskMode("workbench");
                }}
                className={`px-2.5 py-1 ${
                  deskMode === "workbench"
                    ? "bg-zinc-800 text-zinc-100"
                    : "text-zinc-400 hover:text-zinc-200"
                }`}
              >
                Workbench
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={deskMode === "qa_previews"}
                onClick={() => {
                  setDeskMode("qa_previews");
                }}
                className={`px-2.5 py-1 ${
                  deskMode === "qa_previews"
                    ? "bg-zinc-800 text-zinc-100"
                    : "text-zinc-400 hover:text-zinc-200"
                }`}
              >
                QA Previews ({String(qaPreviews.length)})
              </button>
            </div>
          )}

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

          {snapshotHandoffEnabled && (
            <button
              type="button"
              onClick={() => {
                setSnapshotModalOpen(true);
              }}
              className="inline-flex items-center gap-1 border border-zinc-800 px-2.5 py-1 text-zinc-300 hover:bg-zinc-900"
            >
              <CameraIcon className="h-3.5 w-3.5" />
              <span>Snapshot / Handoff</span>
            </button>
          )}

          {skillshareEnabled && <SkillshareStatusPill teamId={team.id} />}
          {fileLaneGuardEnabled && (
            <FileLaneCollisionPill
              teamId={team.id}
              currentMemberId={team.currentMemberId}
              currentMemberIsOwner={team.currentMemberIsOwner}
              activeWorkspace={activeWorkspace}
            />
          )}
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
              {ideBridgeEnabled && (
                <button
                  type="button"
                  onClick={() => {
                    setIdePublicKeyDraft(null);
                    setIdeModalOpen(true);
                  }}
                  className="inline-flex items-center gap-1 border border-zinc-800 px-2.5 py-1 text-zinc-300 hover:bg-zinc-900"
                >
                  <LaptopIcon className="h-3 w-3" />
                  <span>IDE / SSH</span>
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
          {blueprintsEnabled && (
            <div className="min-w-[180px] flex-1">
              <label htmlFor="ws-blueprint" className="block text-zinc-400">
                Blueprint
              </label>
              <select
                id="ws-blueprint"
                aria-label="Workspace blueprint"
                value={selectedBlueprintId}
                onChange={(e) => {
                  setSelectedBlueprintId(e.target.value);
                }}
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
              >
                <option value="">Default (2000m / 2048MB)</option>
                {(blueprintsQuery.data ?? []).map((bp) => (
                  <option key={bp.id} value={bp.id}>
                    {bp.name} ({bp.rolePreset})
                  </option>
                ))}
              </select>
            </div>
          )}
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

      {cloneNotice !== null && (
        <div className="flex flex-wrap items-center justify-between gap-2 border border-emerald-900/70 bg-emerald-950/20 px-3.5 py-2 text-xs text-emerald-300">
          <div className="space-y-0.5">
            <p className="font-medium">
              Cloned snapshot to your My Desk ({cloneNotice.workspace.name})
            </p>
            <p className="font-mono text-[11px] text-emerald-400/90">
              Rebound to caller Tree ACL ({String(cloneNotice.authorizedResourcePaths.length)} authorized resource(s)) ·{" "}
              {cloneNotice.credentialMountPolicy} · staticCredentialCopyForbidden=
              {String(cloneNotice.staticCredentialCopyForbidden)}
              {cloneNotice.strippedSecretPaths.length > 0
                ? ` · ${String(cloneNotice.strippedSecretPaths.length)} secret path(s) stripped`
                : ""}
            </p>
          </div>
          <button
            type="button"
            aria-label="Dismiss clone notice"
            onClick={() => {
              setCloneNotice(null);
            }}
            className="text-emerald-300 hover:text-white"
          >
            <CloseIcon className="h-3.5 w-3.5" />
          </button>
        </div>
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

      {qaDeskEnabled && deskMode === "qa_previews" ? (
        <section
          aria-label="QA Dual Desk Previews"
          className="space-y-3 border border-zinc-800/80 bg-zinc-900/20 p-4 text-xs"
        >
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800/70 pb-2.5">
            <div>
              <h2 className="text-[14px] font-semibold text-zinc-100">
                QA Dual Desk Previews (F5.1)
              </h2>
              <p className="text-[11px] text-zinc-400">
                Active preview builds across open exploration topics · launch a
                QA desk or capture annotated bugs directly
              </p>
            </div>
            <span className="font-mono text-[11px] text-zinc-500">
              {String(qaPreviews.length)} candidate(s)
            </span>
          </div>

          {qaPreviewsQuery.isError ? (
            <p role="alert" className="text-red-400">
              {extractApiErrorMessage(
                qaPreviewsQuery.error,
                "Failed to load QA previews",
              )}
            </p>
          ) : qaPreviewsQuery.isPending ? (
            <p className="py-6 text-zinc-500">Loading QA previews...</p>
          ) : qaPreviews.length === 0 ? (
            <p className="py-6 text-zinc-500">
              No ready or exploring candidates across open topics yet.
            </p>
          ) : (
            <div className="grid grid-cols-1 gap-3 lg:grid-cols-12">
              <div className="space-y-1.5 lg:col-span-5">
                {qaPreviews.map((cand) => {
                  const selected =
                    selectedQaCandidate?.candidateId === cand.candidateId;
                  return (
                    <button
                      key={cand.candidateId}
                      type="button"
                      onClick={() => {
                        setSelectedQaCandidateId(cand.candidateId);
                        setQaHeatmap(false);
                      }}
                      className={`w-full space-y-1 border p-3 text-left transition-colors ${
                        selected
                          ? "border-zinc-500 bg-zinc-900 text-zinc-100"
                          : "border-zinc-800/80 bg-zinc-950 text-zinc-300 hover:border-zinc-700"
                      }`}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="font-medium text-zinc-100">
                          {cand.label}
                        </span>
                        <span className="border border-zinc-800 px-1.5 py-0.5 font-mono text-[10px] uppercase text-zinc-300">
                          {cand.artifactType} · {cand.artifactStatus}
                        </span>
                      </div>
                      <p className="truncate font-mono text-[11px] text-zinc-400">
                        {cand.topicTitle} · {cand.branchName}
                      </p>
                      <div className="flex items-center justify-between text-[11px] text-zinc-500">
                        <span>by {cand.memberDisplayName || "teammate"}</span>
                        <span className="font-mono">
                          {String(cand.openBugCount)} open bug(s)
                        </span>
                      </div>
                    </button>
                  );
                })}
              </div>

              {selectedQaCandidate !== undefined && (
                <div className="space-y-3 border border-zinc-800 bg-zinc-950 p-3.5 lg:col-span-7">
                  <div className="flex flex-wrap items-start justify-between gap-2 border-b border-zinc-800/80 pb-2.5">
                    <div className="space-y-0.5">
                      <div className="flex items-center gap-2">
                        {selectedQaCandidate.artifactType === "mobile" ? (
                          <SmartphoneIcon className="h-4 w-4 text-zinc-300" />
                        ) : selectedQaCandidate.artifactType === "desktop" ? (
                          <MonitorIcon className="h-4 w-4 text-zinc-300" />
                        ) : (
                          <TerminalIcon className="h-4 w-4 text-zinc-300" />
                        )}
                        <h3 className="text-sm font-medium text-zinc-100">
                          {selectedQaCandidate.label}
                        </h3>
                      </div>
                      <p className="font-mono text-[11px] text-zinc-400">
                        {selectedQaCandidate.branchName}
                        {selectedQaCandidate.platform !== ""
                          ? ` · ${selectedQaCandidate.platform}`
                          : ""}
                        {selectedQaCandidate.commitSha !== ""
                          ? ` · ${selectedQaCandidate.commitSha.slice(0, 8)}`
                          : ""}
                      </p>
                    </div>

                    <div className="flex flex-wrap items-center gap-1.5">
                      {qaLink !== null && (
                        <a
                          href={qaLink}
                          target="_blank"
                          rel="noreferrer"
                          className="inline-flex items-center gap-1 border border-zinc-700 px-2.5 py-1 text-zinc-200 hover:bg-zinc-900"
                        >
                          {qaPreviewUrl === null ? (
                            <DownloadIcon className="h-3 w-3" />
                          ) : (
                            <ExternalLinkIcon className="h-3 w-3" />
                          )}
                          <span>Open Preview</span>
                        </a>
                      )}
                      <button
                        type="button"
                        disabled={launchQaDeskMutation.isPending}
                        onClick={() => {
                          launchQaDeskMutation.mutate(selectedQaCandidate);
                        }}
                        className="inline-flex items-center gap-1 border border-zinc-300 bg-zinc-100 px-2.5 py-1 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                      >
                        <PlayIcon className="h-3 w-3" />
                        <span>Launch QA Desk</span>
                      </button>
                      {onOpenReportBug !== undefined && (
                          <button
                            type="button"
                            onClick={() => {
                              onOpenReportBug({
                                candidateId: selectedQaCandidate.candidateId,
                                branchName: selectedQaCandidate.branchName,
                                ...(selectedQaCandidate.repoId !== undefined
                                  ? { repoId: selectedQaCandidate.repoId }
                                  : {}),
                                ...(selectedQaCandidate.commitSha !== ""
                                  ? { commitSha: selectedQaCandidate.commitSha }
                                  : {}),
                                ...(selectedQaCandidate.previewUrl !== ""
                                  ? {
                                      previewUrl:
                                        selectedQaCandidate.previewUrl,
                                    }
                                  : {}),
                                ...(selectedQaCandidate.screenshotUrl !== ""
                                  ? {
                                      screenshotUrl:
                                        selectedQaCandidate.screenshotUrl,
                                    }
                                  : {}),
                                defaultTitle: `Bug on ${selectedQaCandidate.label}`,
                              });
                            }}
                            className="inline-flex items-center gap-1 border border-zinc-700 px-2.5 py-1 text-zinc-200 hover:bg-zinc-900"
                          >
                            <BugIcon className="h-3 w-3" />
                            <span>Report Bug</span>
                          </button>
                        )}
                    </div>
                  </div>

                  {selectedQaCandidate.pixelDiffHeatmapUrl !== "" && (
                    <div className="flex items-center justify-end">
                      <button
                        type="button"
                        onClick={() => {
                          setQaHeatmap((prev) => !prev);
                        }}
                        className="border border-zinc-800 px-2 py-0.5 font-mono text-[10px] text-zinc-300 hover:bg-zinc-900"
                      >
                        {qaHeatmap ? "Hide Pixel Diff" : "Show Pixel Diff"}
                      </button>
                    </div>
                  )}

                  {selectedQaCandidate.recordingUrl !== "" ? (
                    <div className="space-y-1 border border-zinc-800 bg-black p-2">
                      <div className="flex items-center gap-1.5 font-mono text-[10px] text-zinc-400">
                        <VideoIcon className="h-3 w-3" />
                        <span>Recording Playback</span>
                      </div>
                      <video
                        controls
                        src={selectedQaCandidate.recordingUrl}
                        className="max-h-48 w-full"
                      />
                    </div>
                  ) : (qaHeatmap &&
                      selectedQaCandidate.pixelDiffHeatmapUrl !== "") ||
                    selectedQaCandidate.screenshots.length > 0 ||
                    selectedQaCandidate.screenshotUrl !== "" ? (
                    <img
                      src={
                        qaHeatmap &&
                        selectedQaCandidate.pixelDiffHeatmapUrl !== ""
                          ? selectedQaCandidate.pixelDiffHeatmapUrl
                          : (selectedQaCandidate.screenshots[0] ??
                            selectedQaCandidate.screenshotUrl)
                      }
                      alt={`${selectedQaCandidate.label} QA preview`}
                      className="max-h-56 w-full border border-zinc-800 bg-zinc-900 object-contain"
                    />
                  ) : (
                    <div className="border border-zinc-800/80 bg-zinc-900/30 p-3 font-mono text-[11px] text-zinc-400">
                      Host: {selectedQaCandidate.canonicalPreviewHost || "n/a"} ·
                      Workspace status: {selectedQaCandidate.workspaceStatus}
                    </div>
                  )}

                  <div className="space-y-1.5 border-t border-zinc-800/80 pt-2.5">
                    <div className="flex items-center justify-between text-zinc-400">
                      <span>Linked Bug Reports</span>
                      <span className="font-mono">
                        {String(candidateBugs.length)}
                      </span>
                    </div>
                    {candidateBugs.length === 0 ? (
                      <p className="text-zinc-500">
                        No bugs recorded for this candidate yet.
                      </p>
                    ) : (
                      <ul className="divide-y divide-zinc-800/70 border border-zinc-800/70">
                        {candidateBugs.map((bug) => (
                          <li
                            key={bug.id}
                            className="flex items-center justify-between gap-2 px-2.5 py-1.5"
                          >
                            <span className="min-w-0 truncate text-zinc-200">
                              <span className="mr-1.5 font-mono text-zinc-500">
                                #{String(bug.taskSeqNumber)}
                              </span>
                              {bug.taskTitle}
                            </span>
                            {onOpenBugDetail !== undefined && (
                              <button
                                type="button"
                                onClick={() => {
                                  onOpenBugDetail({ bugId: bug.id });
                                }}
                                className="shrink-0 border border-zinc-800 px-2 py-0.5 font-mono text-[10px] text-zinc-300 hover:bg-zinc-900"
                              >
                                Inspect
                              </button>
                            )}
                          </li>
                        ))}
                      </ul>
                    )}
                  </div>
                </div>
              )}
            </div>
          )}
        </section>
      ) : workspacesQuery.isPending ? (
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
                {harnessLink !== null &&
                  activeWorkspace.status === "running" && (
                    <a
                      href={harnessLink}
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
                <div className="space-y-2">
                  <p>
                    Preview artifacts and side-by-side comparison live in Branch
                    Arena.
                  </p>
                  {qaDeskEnabled && (
                    <button
                      type="button"
                      onClick={() => {
                        setDeskMode("qa_previews");
                      }}
                      className="border border-zinc-700 px-2.5 py-1 text-zinc-200 hover:bg-zinc-900"
                    >
                      Open QA Previews ({String(qaPreviews.length)})
                    </button>
                  )}
                </div>
              )}
              {rightTab === "docs" &&
                (contextFreshnessEnabled ? (
                  <ContextFreshnessDocsPanel teamId={team.id} />
                ) : (
                  <p>
                    Branch context &amp; AGENTS.md guardrails loaded cleanly from
                    team workspace baseline.
                  </p>
                ))}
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

      {teamBotsEnabled && <BotQueueStrip teamId={team.id} />}

      {snapshotHandoffEnabled && (
        <section className="space-y-2 border border-zinc-800/80 bg-zinc-900/20 p-3.5 text-xs">
          <div className="flex items-center justify-between border-b border-zinc-800/70 pb-2">
            <div className="flex items-center gap-2">
              <CameraIcon className="h-3.5 w-3.5 text-zinc-400" />
              <span className="font-medium text-zinc-200">
                Snapshot Relay (F1.4)
              </span>
            </div>
            <span className="font-mono text-[11px] text-zinc-500">
              Zero-secret sanitized · caller privilege rebound on clone
            </span>
          </div>

          {snapshotsQuery.isPending ? (
            <p className="text-zinc-500">Loading snapshots...</p>
          ) : snapshotsQuery.isError ? (
            <p role="alert" className="text-red-400">
              {extractApiErrorMessage(
                snapshotsQuery.error,
                "Failed to load snapshots",
              )}
            </p>
          ) : snapshotsQuery.data.length === 0 ? (
            <p className="text-zinc-500">
              No frozen handoff snapshots yet. Use Snapshot / Handoff above to freeze dirty worktree & T3 context.
            </p>
          ) : (
            <ul className="divide-y divide-zinc-800/70">
              {snapshotsQuery.data.map((snap) => (
                <li
                  key={snap.id}
                  className="flex flex-wrap items-center justify-between gap-2 py-2"
                >
                  <div className="min-w-0 space-y-0.5">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-mono text-zinc-100">
                        {snap.branchName || "workspace"}
                      </span>
                      {snap.commitSha !== "" && (
                        <span className="font-mono text-[11px] text-zinc-500">
                          {snap.commitSha.slice(0, 8)}
                        </span>
                      )}
                      <span className="border border-zinc-800 bg-zinc-950 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
                        {snap.status}
                      </span>
                      {snap.strippedSecretPaths.length > 0 && (
                        <span className="border border-emerald-900/60 bg-emerald-950/30 px-1.5 py-0.5 font-mono text-[10px] text-emerald-300">
                          {String(snap.strippedSecretPaths.length)} secret(s) stripped
                        </span>
                      )}
                    </div>
                    {snap.handoffNote !== "" && (
                      <p className="truncate text-zinc-400">{snap.handoffNote}</p>
                    )}
                  </div>
                  <div className="flex items-center gap-1.5">
                    <button
                      type="button"
                      disabled={cloneSnapshotMutation.isPending}
                      onClick={() => {
                        cloneSnapshotMutation.mutate(snap.id);
                      }}
                      className="border border-zinc-700 bg-zinc-100 px-2.5 py-1 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                    >
                      Clone to My Desk
                    </button>
                    {blueprintsEnabled && (
                      <button
                        type="button"
                        onClick={() => {
                          setPromoteSnap(snap);
                          setPromoteName(
                            snap.branchName !== ""
                              ? `${snap.branchName}-blueprint`
                              : "snapshot-blueprint",
                          );
                        }}
                        className="inline-flex items-center gap-1 border border-zinc-800 px-2.5 py-1 text-zinc-300 hover:bg-zinc-900"
                      >
                        <LayersIcon className="h-3 w-3" />
                        <span>Promote</span>
                      </button>
                    )}
                  </div>
                </li>
              ))}
            </ul>
          )}
        </section>
      )}

      {snapshotModalOpen && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Freeze workspace snapshot"
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 px-4"
          onClick={() => {
            setSnapshotModalOpen(false);
          }}
        >
          <div
            className="max-h-[90vh] w-full max-w-md overflow-y-auto border border-zinc-800 bg-zinc-950 p-5 text-xs text-zinc-100"
            onClick={(e) => {
              e.stopPropagation();
            }}
          >
            <div className="mb-3 flex items-center justify-between border-b border-zinc-800/80 pb-2.5">
              <h2 className="text-[14px] font-semibold">
                Freeze Workspace Snapshot
              </h2>
              <button
                type="button"
                aria-label="Close snapshot modal"
                onClick={() => {
                  setSnapshotModalOpen(false);
                }}
                className="flex h-6 w-6 items-center justify-center text-zinc-400 hover:text-zinc-100"
              >
                <CloseIcon className="h-4 w-4" />
              </button>
            </div>
            <p className="mb-3 border border-zinc-800 bg-zinc-900/40 px-2.5 py-2 text-[11px] text-zinc-400">
              Strips ~/.claude, ~/.codex, ~/.ssh, .env, and *_KEY/*_TOKEN/*_SECRET variables. Clones strictly rebind to the recipient&apos;s own Tree ACL &amp; credentials.
            </p>
            <form
              className="space-y-3"
              onSubmit={(e) => {
                e.preventDefault();
                createSnapshotMutation.mutate();
              }}
            >
              <div>
                <label htmlFor="snap-recipient" className="block text-zinc-400">
                  Target teammate (optional)
                </label>
                <select
                  id="snap-recipient"
                  value={snapRecipientId}
                  onChange={(e) => {
                    setSnapRecipientId(e.target.value);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1.5 font-mono text-zinc-100"
                >
                  <option value="">Any team member</option>
                  {(membersQuery.data ?? []).map((m) => (
                    <option key={m.id} value={m.id}>
                      {m.displayName} ({m.email})
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label htmlFor="snap-note" className="block text-zinc-400">
                  Handoff note
                </label>
                <input
                  id="snap-note"
                  value={snapNote}
                  onChange={(e) => {
                    setSnapNote(e.target.value);
                  }}
                  placeholder="Debugged OAuth callback; ready for QA"
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1.5 text-zinc-100"
                />
              </div>
              <div>
                <label
                  htmlFor="snap-capture-json"
                  className="block text-zinc-400"
                >
                  Paste hymn-snapshot-capture JSON (optional)
                </label>
                <textarea
                  id="snap-capture-json"
                  rows={2}
                  value={snapCaptureJson}
                  onChange={(e) => {
                    setSnapCaptureJson(e.target.value);
                  }}
                  placeholder='{"commitSha":"abc1234","untrackedFileContents":{"notes.md":"..."}}'
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1.5 font-mono text-zinc-100"
                />
                <div className="mt-1 flex items-center justify-between gap-2">
                  <button
                    type="button"
                    onClick={handleLoadCaptureJson}
                    className="border border-zinc-800 px-2 py-1 font-mono text-[11px] text-zinc-200 hover:bg-zinc-900"
                  >
                    Load Capture JSON
                  </button>
                  {snapCaptureNotice !== null && (
                    <span className="font-mono text-[11px] text-zinc-400">
                      {snapCaptureNotice}
                    </span>
                  )}
                </div>
              </div>
              <div>
                <label htmlFor="snap-commit-sha" className="block text-zinc-400">
                  Commit SHA (optional)
                </label>
                <input
                  id="snap-commit-sha"
                  value={snapCommitSha}
                  onChange={(e) => {
                    setSnapCommitSha(e.target.value);
                  }}
                  placeholder="a1b2c3d4"
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1.5 font-mono text-zinc-100"
                />
              </div>
              <div>
                <label htmlFor="snap-diff" className="block text-zinc-400">
                  Dirty diff summary
                </label>
                <textarea
                  id="snap-diff"
                  rows={3}
                  value={snapDiff}
                  onChange={(e) => {
                    setSnapDiff(e.target.value);
                  }}
                  placeholder="diff --git a/main.go b/main.go"
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1.5 font-mono text-zinc-100"
                />
              </div>
              <div>
                <label htmlFor="snap-untracked" className="block text-zinc-400">
                  Untracked files (comma-separated)
                </label>
                <input
                  id="snap-untracked"
                  value={snapUntracked}
                  onChange={(e) => {
                    setSnapUntracked(e.target.value);
                  }}
                  placeholder="notes.md, tmp/trace.log"
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1.5 font-mono text-zinc-100"
                />
              </div>
              <div className="flex justify-end gap-2 pt-1">
                <button
                  type="button"
                  onClick={() => {
                    setSnapshotModalOpen(false);
                  }}
                  className="border border-zinc-800 px-3 py-1.5 text-zinc-300 hover:bg-zinc-900"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={createSnapshotMutation.isPending}
                  className="border border-zinc-700 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                >
                  Freeze Snapshot
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {promoteSnap !== null && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Promote snapshot to blueprint"
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 px-4"
          onClick={() => {
            setPromoteSnap(null);
          }}
        >
          <div
            className="w-full max-w-sm border border-zinc-800 bg-zinc-950 p-5 text-xs text-zinc-100"
            onClick={(e) => {
              e.stopPropagation();
            }}
          >
            <h2 className="mb-3 border-b border-zinc-800/80 pb-2 text-[14px] font-semibold">
              Promote Snapshot to Blueprint
            </h2>
            <form
              className="space-y-3"
              onSubmit={(e) => {
                e.preventDefault();
                promoteSnapshotMutation.mutate({
                  snapshotId: promoteSnap.id,
                  name: promoteName,
                  rolePreset: promotePreset,
                });
              }}
            >
              <div>
                <label htmlFor="promote-bp-name" className="block text-zinc-400">
                  Blueprint name
                </label>
                <input
                  id="promote-bp-name"
                  required
                  value={promoteName}
                  onChange={(e) => {
                    setPromoteName(e.target.value);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1.5 font-mono text-zinc-100"
                />
              </div>
              <div>
                <label
                  htmlFor="promote-bp-preset"
                  className="block text-zinc-400"
                >
                  Role preset
                </label>
                <select
                  id="promote-bp-preset"
                  value={promotePreset}
                  onChange={(e) => {
                    setPromotePreset(e.target.value as BlueprintRolePreset);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1.5 font-mono text-zinc-100"
                >
                  <option value="dev">dev</option>
                  <option value="qa">qa</option>
                  <option value="doc">doc</option>
                  <option value="general">general</option>
                </select>
              </div>
              <div className="flex justify-end gap-2">
                <button
                  type="button"
                  onClick={() => {
                    setPromoteSnap(null);
                  }}
                  className="border border-zinc-800 px-3 py-1.5 text-zinc-300"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={promoteSnapshotMutation.isPending}
                  className="border border-zinc-700 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950"
                >
                  Confirm Promote
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {ideModalOpen && activeWorkspace !== undefined && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Local IDE Bridge"
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 px-4"
          onClick={() => {
            setIdeModalOpen(false);
          }}
        >
          <div
            className="w-full max-w-md border border-zinc-800 bg-zinc-950 p-5 text-xs text-zinc-100"
            onClick={(e) => {
              e.stopPropagation();
            }}
          >
            <div className="mb-3 flex items-center justify-between border-b border-zinc-800/80 pb-2.5">
              <h2 className="text-[14px] font-semibold">
                Local IDE Bridge · {activeWorkspace.name}
              </h2>
              <button
                type="button"
                aria-label="Close IDE bridge modal"
                onClick={() => {
                  setIdeModalOpen(false);
                }}
                className="flex h-6 w-6 items-center justify-center text-zinc-400 hover:text-zinc-100"
              >
                <CloseIcon className="h-4 w-4" />
              </button>
            </div>

            <div className="space-y-3">
              <div>
                <span className="block text-zinc-400">Select local client</span>
                <div className="mt-1 grid grid-cols-4 gap-1.5">
                  {(["vscode", "cursor", "jetbrains", "ssh_cli"] as const).map(
                    (kind) => (
                      <button
                        key={kind}
                        type="button"
                        aria-pressed={ideClientKind === kind}
                        onClick={() => {
                          setIdeClientKind(kind);
                        }}
                        className={`border px-2 py-1.5 font-mono ${
                          ideClientKind === kind
                            ? "border-zinc-500 bg-zinc-800 text-zinc-100"
                            : "border-zinc-800 bg-zinc-900/40 text-zinc-400"
                        }`}
                      >
                        {kind}
                      </button>
                    ),
                  )}
                </div>
              </div>

              <div>
                <label
                  htmlFor="ide-bridge-public-key"
                  className="block text-zinc-400"
                >
                  SSH Public Key (for workspace sshd)
                </label>
                <textarea
                  id="ide-bridge-public-key"
                  rows={2}
                  value={idePublicKey}
                  onChange={(e) => {
                    setIdePublicKeyDraft({
                      workspaceId: activeWorkspace.id,
                      value: e.target.value,
                    });
                  }}
                  placeholder="ssh-ed25519 AAAA... you@laptop"
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-[11px] text-zinc-100"
                />
                <p className="mt-1 text-[11px] text-zinc-500">
                  Paste output of{" "}
                  <code className="font-mono text-zinc-400">
                    cat ~/.ssh/id_ed25519.pub
                  </code>{" "}
                  to authorize SSH / IDE login on this workspace.
                </p>
              </div>

              <button
                type="button"
                disabled={createIdeSessionMutation.isPending}
                onClick={() => {
                  createIdeSessionMutation.mutate();
                }}
                className="w-full border border-zinc-700 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
              >
                {createIdeSessionMutation.isPending
                  ? "Opening bridge..."
                  : "Generate Bridge Session"}
              </button>

              {visibleIdeBridge !== null && (
                <div className="space-y-2 border border-zinc-800 bg-zinc-900/40 p-3">
                  <div className="flex items-center justify-between text-[11px]">
                    <span className="text-emerald-300">
                      Zero-secret verified:{" "}
                      {String(visibleIdeBridge.zeroSecretVerified)}
                    </span>
                    <span className="font-mono text-zinc-500">
                      {String(visibleIdeBridge.mountedSecretPaths.length)} secrets mounted
                    </span>
                  </div>
                  <p className="text-[11px] text-zinc-400">
                    Workspace-scoped{" "}
                    <code className="font-mono text-zinc-300">
                      HYMN_IDE_TOKEN
                    </code>{" "}
                    tunnels through the Hymn control plane only (zero Coder
                    service keys).
                  </p>
                  <div className="flex items-center gap-1.5">
                    <code className="min-w-0 flex-1 truncate border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-[11px] text-zinc-200">
                      {visibleIdeBridge.sshCommand}
                    </code>
                    <button
                      type="button"
                      aria-label="Copy SSH command"
                      onClick={() => {
                        if (
                          typeof navigator === "undefined" ||
                          typeof navigator.clipboard === "undefined"
                        ) {
                          setActionError(
                            "Clipboard access unavailable in this browser context",
                          );
                          return;
                        }
                        void navigator.clipboard
                          .writeText(visibleIdeBridge.sshCommand)
                          .then(() => {
                            setActionError(null);
                            setCopiedSshSessionId(visibleIdeBridge.session.id);
                          })
                          .catch((err: unknown) => {
                            setActionError(
                              extractApiErrorMessage(
                                err,
                                "Failed to copy SSH command",
                              ),
                            );
                          });
                      }}
                      className="border border-zinc-800 p-1.5 text-zinc-300 hover:bg-zinc-900"
                    >
                      {copiedSshSessionId === visibleIdeBridge.session.id ? (
                        <CheckIcon className="h-3.5 w-3.5 text-emerald-400" />
                      ) : (
                        <CopyIcon className="h-3.5 w-3.5" />
                      )}
                    </button>
                  </div>
                  <div className="flex flex-wrap gap-2 font-mono text-[11px]">
                    <a
                      href={visibleIdeBridge.vscodeUri}
                      className="border border-zinc-800 px-2 py-1 text-zinc-300 hover:bg-zinc-900"
                    >
                      VS Code URI
                    </a>
                    <a
                      href={visibleIdeBridge.cursorUri}
                      className="border border-zinc-800 px-2 py-1 text-zinc-300 hover:bg-zinc-900"
                    >
                      Cursor URI
                    </a>
                    <a
                      href={visibleIdeBridge.jetbrainsUri}
                      className="border border-zinc-800 px-2 py-1 text-zinc-300 hover:bg-zinc-900"
                    >
                      JetBrains URI
                    </a>
                  </div>
                </div>
              )}

              <div className="border-t border-zinc-800/80 pt-2.5">
                <div className="mb-1.5 flex items-center justify-between text-zinc-400">
                  <span>Bridge sessions</span>
                  <span className="font-mono">
                    {String(ideSessionsQuery.data?.length ?? 0)}
                  </span>
                </div>
                {(ideSessionsQuery.data ?? []).length === 0 ? (
                  <p className="text-zinc-500">No sessions issued yet.</p>
                ) : (
                  <ul className="divide-y divide-zinc-900 border border-zinc-800/70">
                    {(ideSessionsQuery.data ?? []).map((sess) => (
                      <li
                        key={sess.id}
                        className="flex items-center justify-between px-2.5 py-1.5 font-mono text-[11px]"
                      >
                        <span className="text-zinc-300">
                          {sess.clientKind} ·{" "}
                          {sess.revoked ? "revoked" : "active"}
                        </span>
                        {!sess.revoked && (
                          <button
                            type="button"
                            onClick={() => {
                              revokeIdeSessionMutation.mutate(sess.id);
                            }}
                            className="border border-zinc-800 px-2 py-0.5 text-zinc-300 hover:border-red-900 hover:text-red-300"
                          >
                            Revoke
                          </button>
                        )}
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
