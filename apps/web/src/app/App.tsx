import {
  QueryClient,
  QueryClientProvider,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { useCallback, useMemo, useState } from "react";
import { apiClient, extractApiErrorMessage } from "../api/client.ts";
import {
  hasCapability,
  type AuthSessionResponse,
  type EffectivePermission,
  type Team,
} from "../api/types.ts";
import { AccessResourceMapView } from "../features/access/AccessResourceMapView.tsx";
import { HighRiskApprovalOverlay } from "../features/approvals/HighRiskApprovalOverlay.tsx";
import { TriageInboxDrawer } from "../features/approvals/TriageInboxDrawer.tsx";
import { AuthScreen } from "../features/auth/AuthScreen.tsx";
import { BranchArenaView } from "../features/arena/BranchArenaView.tsx";
import { PublicReviewView } from "../features/arena/PublicReviewView.tsx";
import {
  BugCaptureModal,
  BugDetailDrawer,
} from "../features/bugs/BugModals.tsx";
import { MyDeskView } from "../features/desk/MyDeskView.tsx";
import { HealthStatusCard } from "../features/health/HealthStatusCard.tsx";
import {
  CreateTeamForm,
  JoinTeamForm,
  TeamOnboardingScreen,
} from "../features/onboarding/TeamOnboardingScreen.tsx";
import { PipelinesChecksView } from "../features/pipelines/PipelinesChecksView.tsx";
import {
  SettingsDrawer,
  type SettingsTab,
} from "../features/settings/SettingsDrawer.tsx";
import {
  CreateTaskModal,
  TaskBoardView,
} from "../features/tasks/TaskBoardView.tsx";
import { TeamSwitcher } from "../features/teams/TeamSwitcher.tsx";
import type { BugReportContext } from "../shared/bugs.ts";
import { dispatchCloseFeatureModals } from "../shared/hooks/useCloseFeatureModals.ts";
import { useKeyboardShortcuts } from "../shared/hooks/useKeyboardShortcuts.ts";
import { BudgetRing } from "../shared/ui/BudgetRing.tsx";
import {
  CommandPalette,
  type CommandItem,
} from "../shared/ui/CommandPalette.tsx";
import {
  ArenaIcon,
  BellIcon,
  CloseIcon,
  CommandIcon,
  DeskIcon,
  LogOutIcon,
  PipelineIcon,
  SettingsIcon,
  ShieldIcon,
} from "../shared/ui/Icons.tsx";

type ViewKey = "desk" | "arena" | "access" | "pipelines";
type ArenaSubView = "tasks" | "arena";
type TeamModalMode = "create" | "join" | null;

function hasEffectiveViewAccess(
  items: ReadonlyArray<EffectivePermission> | undefined,
  targetPath: string,
): boolean {
  if (items === undefined || items.length === 0) {
    return false;
  }
  const byPath = new Map(items.map((it) => [it.nodePath, it.permission]));
  const direct = byPath.get(targetPath);
  if (direct !== undefined) {
    return direct !== "deny";
  }
  if (targetPath === "/team/governance/acl") {
    const gov = byPath.get("/team/governance");
    if (gov !== undefined) {
      return gov !== "deny";
    }
  }
  return false;
}

class UnauthenticatedError extends Error {
  constructor() {
    super("unauthenticated");
  }
}

function createQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
      },
    },
  });
}

function readStoredTeamId(userId: string): string | null {
  try {
    return window.localStorage.getItem(`hymn.activeTeamId.${userId}`);
  } catch {
    return null;
  }
}

function writeStoredTeamId(userId: string, teamId: string): void {
  try {
    window.localStorage.setItem(`hymn.activeTeamId.${userId}`, teamId);
  } catch {
    // Ignore storage quota or sandbox restrictions.
  }
}

function AuthenticatedShell({
  session,
  onSessionReplaced,
  onLoggedOut,
}: {
  session: AuthSessionResponse;
  onSessionReplaced: (next: AuthSessionResponse) => void;
  onLoggedOut: () => void;
}) {
  const queryClient = useQueryClient();
  const [activeView, setActiveView] = useState<ViewKey>("desk");
  const [arenaSubView, setArenaSubView] = useState<ArenaSubView>("tasks");
  const [selectedTeamId, setSelectedTeamId] = useState<string | null>(() =>
    readStoredTeamId(session.user.id),
  );
  const [selectedWorkspaceId, setSelectedWorkspaceId] = useState<string | null>(
    null,
  );
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [settingsTab, setSettingsTab] = useState<SettingsTab>("capabilities");
  const [teamModal, setTeamModal] = useState<TeamModalMode>(null);
  const [createTaskOpen, setCreateTaskOpen] = useState(false);
  const [commandOpen, setCommandOpen] = useState(false);
  const [bugCaptureCtx, setBugCaptureCtx] = useState<BugReportContext | null>(
    null,
  );
  const [bugDetailTarget, setBugDetailTarget] = useState<{
    bugId: string | null;
    taskId: string | null;
  } | null>(null);
  const [triageOpen, setTriageOpen] = useState(false);
  const [dismissedOverlayIds, setDismissedOverlayIds] = useState<string[]>([]);

  const activeTeam: Team | undefined = useMemo(() => {
    if (session.teams.length === 0) {
      return undefined;
    }
    if (selectedTeamId !== null) {
      const match = session.teams.find((t) => t.id === selectedTeamId);
      if (match !== undefined) {
        return match;
      }
    }
    return session.teams[0];
  }, [selectedTeamId, session.teams]);

  const deskEnabled =
    activeTeam !== undefined && hasCapability(activeTeam, "my_desk_cli");
  const arenaEnabled =
    activeTeam !== undefined && hasCapability(activeTeam, "branch_arena_core");
  const taskBoardEnabled =
    activeTeam !== undefined && hasCapability(activeTeam, "simple_task_board");
  const view2Enabled = arenaEnabled || taskBoardEnabled;
  const accessEnabled =
    activeTeam !== undefined &&
    (hasCapability(activeTeam, "tree_acl") ||
      hasCapability(activeTeam, "access_resource_map"));
  const pipelinesEnabled =
    activeTeam !== undefined &&
    (hasCapability(activeTeam, "pipeline_track") ||
      hasCapability(activeTeam, "dco_gate") ||
      hasCapability(activeTeam, "doc_check") ||
      hasCapability(activeTeam, "release_gate_rollback") ||
      hasCapability(activeTeam, "trust_proof_card"));
  const modelAuthEnabled =
    activeTeam !== undefined && hasCapability(activeTeam, "model_auth_core");
  const blueprintsEnabled =
    activeTeam !== undefined &&
    hasCapability(activeTeam, "workspace_blueprints");
  const skillshareEnabled =
    activeTeam !== undefined && hasCapability(activeTeam, "skillshare_sync");
  const highRiskApprovalEnabled =
    activeTeam !== undefined && hasCapability(activeTeam, "high_risk_approval");
  const snapshotHandoffEnabled =
    activeTeam !== undefined &&
    hasCapability(activeTeam, "workspace_snapshot_handoff");
  const bugBallEnabled =
    activeTeam !== undefined && hasCapability(activeTeam, "bug_floating_ball");
  const qaDeskEnabled =
    activeTeam !== undefined && hasCapability(activeTeam, "qa_desk_view");
  const rrwebReplayEnabled =
    activeTeam !== undefined && hasCapability(activeTeam, "rrweb_replay");
  const bugToAiFixEnabled =
    activeTeam !== undefined && hasCapability(activeTeam, "bug_to_ai_fix");
  const teamBotsEnabled =
    activeTeam !== undefined && hasCapability(activeTeam, "team_bots");
  const releaseGateEnabled =
    activeTeam !== undefined &&
    hasCapability(activeTeam, "release_gate_rollback");
  const triageEnabled =
    highRiskApprovalEnabled ||
    snapshotHandoffEnabled ||
    bugBallEnabled ||
    qaDeskEnabled ||
    teamBotsEnabled ||
    releaseGateEnabled;

  const callerEffectiveQuery = useQuery({
    queryKey: [
      "acl-effective",
      activeTeam?.id ?? "",
      activeTeam?.currentMemberId ?? "",
    ],
    enabled: activeTeam !== undefined && activeTeam.aclMode === "tree_acl",
    queryFn: async () => {
      if (activeTeam === undefined) {
        return null;
      }
      const res = await apiClient.GET("/api/v1/teams/{teamId}/acl/effective", {
        params: {
          path: { teamId: activeTeam.id },
          query: { memberId: activeTeam.currentMemberId },
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(
            res.error,
            "Failed to load effective permissions",
          ),
        );
      }
      return res.data;
    },
  });

  const callerItems = callerEffectiveQuery.data?.items;
  const shouldClipByTreeACL =
    activeTeam !== undefined &&
    activeTeam.aclMode === "tree_acl" &&
    (!activeTeam.currentMemberIsOwner || callerItems !== undefined);

  const canSeeDesk =
    deskEnabled &&
    (!shouldClipByTreeACL ||
      hasEffectiveViewAccess(callerItems, "/team/workspaces"));
  const canSeeArena =
    view2Enabled &&
    (!shouldClipByTreeACL ||
      hasEffectiveViewAccess(callerItems, "/team/code"));
  const canSeeAccess =
    accessEnabled &&
    (!shouldClipByTreeACL ||
      hasEffectiveViewAccess(callerItems, "/team/resources") ||
      hasEffectiveViewAccess(callerItems, "/team/governance/acl"));
  const canSeePipelines =
    pipelinesEnabled &&
    (!shouldClipByTreeACL ||
      hasEffectiveViewAccess(callerItems, "/team/delivery"));

  const effectiveView: ViewKey | null = useMemo(() => {
    if (activeView === "desk" && canSeeDesk) {
      return "desk";
    }
    if (activeView === "arena" && canSeeArena) {
      return "arena";
    }
    if (activeView === "access" && canSeeAccess) {
      return "access";
    }
    if (activeView === "pipelines" && canSeePipelines) {
      return "pipelines";
    }
    if (canSeeDesk) {
      return "desk";
    }
    if (canSeeArena) {
      return "arena";
    }
    if (canSeeAccess) {
      return "access";
    }
    if (canSeePipelines) {
      return "pipelines";
    }
    return null;
  }, [activeView, canSeeAccess, canSeeArena, canSeeDesk, canSeePipelines]);

  const effectiveArenaTab: ArenaSubView = useMemo(() => {
    if (arenaSubView === "tasks" && taskBoardEnabled) {
      return "tasks";
    }
    if (arenaSubView === "arena" && arenaEnabled) {
      return "arena";
    }
    if (taskBoardEnabled) {
      return "tasks";
    }
    return "arena";
  }, [arenaEnabled, arenaSubView, taskBoardEnabled]);

  const quickReposQuery = useQuery({
    queryKey: ["team-repos", activeTeam?.id ?? ""],
    enabled: activeTeam !== undefined && createTaskOpen && taskBoardEnabled,
    queryFn: async () => {
      if (activeTeam === undefined) {
        return [];
      }
      const res = await apiClient.GET("/api/v1/teams/{teamId}/repos", {
        params: { path: { teamId: activeTeam.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load repositories"),
        );
      }
      return res.data.items;
    },
  });

  const headerBudgetQuery = useQuery({
    queryKey: ["team-model-budget", activeTeam?.id ?? ""],
    enabled: activeTeam !== undefined && modelAuthEnabled,
    queryFn: async () => {
      if (activeTeam === undefined) {
        return null;
      }
      const res = await apiClient.GET(
        "/api/v1/teams/{teamId}/model-auth/budget",
        {
          params: { path: { teamId: activeTeam.id } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        return null;
      }
      return res.data;
    },
  });

  const triageQuery = useQuery({
    queryKey: ["team-triage", activeTeam?.id ?? ""],
    enabled: activeTeam !== undefined && triageEnabled,
    refetchInterval: highRiskApprovalEnabled ? 15000 : false,
    queryFn: async () => {
      if (activeTeam === undefined) {
        return { pendingApprovalsCount: 0, items: [] };
      }
      const res = await apiClient.GET("/api/v1/teams/{teamId}/triage", {
        params: { path: { teamId: activeTeam.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load triage inbox"),
        );
      }
      if (!Array.isArray(res.data.items)) {
        return { pendingApprovalsCount: 0, items: [] };
      }
      return res.data;
    },
  });

  const approvalsQuery = useQuery({
    queryKey: ["team-approvals", activeTeam?.id ?? ""],
    enabled: activeTeam !== undefined && highRiskApprovalEnabled,
    refetchInterval: highRiskApprovalEnabled ? 15000 : false,
    queryFn: async () => {
      if (activeTeam === undefined) {
        return [];
      }
      const res = await apiClient.GET("/api/v1/teams/{teamId}/approvals", {
        params: { path: { teamId: activeTeam.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load approval requests"),
        );
      }
      if (!Array.isArray(res.data.items)) {
        return [];
      }
      return res.data.items;
    },
  });

  const handleSelectTeam = useCallback(
    (teamId: string) => {
      setSelectedTeamId(teamId);
      setSelectedWorkspaceId(null);
      setBugCaptureCtx(null);
      setBugDetailTarget(null);
      setTriageOpen(false);
      setDismissedOverlayIds([]);
      writeStoredTeamId(session.user.id, teamId);
      void queryClient.invalidateQueries({ queryKey: ["team-members"] });
      void queryClient.invalidateQueries({ queryKey: ["team-invites"] });
      void queryClient.invalidateQueries({ queryKey: ["team-model-auth"] });
      void queryClient.invalidateQueries({ queryKey: ["team-repos"] });
      void queryClient.invalidateQueries({ queryKey: ["team-tasks"] });
      void queryClient.invalidateQueries({ queryKey: ["team-workspaces"] });
      void queryClient.invalidateQueries({ queryKey: ["arena-topics"] });
      void queryClient.invalidateQueries({ queryKey: ["arena-topic"] });
      void queryClient.invalidateQueries({ queryKey: ["acl-overview"] });
      void queryClient.invalidateQueries({ queryKey: ["acl-effective"] });
      void queryClient.invalidateQueries({ queryKey: ["managed-resources"] });
      void queryClient.invalidateQueries({ queryKey: ["proxy-audit"] });
      void queryClient.invalidateQueries({ queryKey: ["team-model-budget"] });
      void queryClient.invalidateQueries({ queryKey: ["local-llm-providers"] });
      void queryClient.invalidateQueries({ queryKey: ["team-blueprints"] });
      void queryClient.invalidateQueries({ queryKey: ["team-snapshots"] });
      void queryClient.invalidateQueries({ queryKey: ["ide-sessions"] });
      void queryClient.invalidateQueries({ queryKey: ["qa-previews"] });
      void queryClient.invalidateQueries({ queryKey: ["team-bugs"] });
      void queryClient.invalidateQueries({ queryKey: ["bug-detail"] });
      void queryClient.invalidateQueries({ queryKey: ["bug-by-task"] });
      void queryClient.invalidateQueries({ queryKey: ["team-pipelines"] });
      void queryClient.invalidateQueries({ queryKey: ["dco-checks"] });
      void queryClient.invalidateQueries({ queryKey: ["team-triage"] });
      void queryClient.invalidateQueries({ queryKey: ["team-approvals"] });
      void queryClient.invalidateQueries({ queryKey: ["skillshare-config"] });
      void queryClient.invalidateQueries({ queryKey: ["skillshare-audits"] });
      void queryClient.invalidateQueries({ queryKey: ["context-freshness"] });
      void queryClient.invalidateQueries({ queryKey: ["file-lanes"] });
      void queryClient.invalidateQueries({ queryKey: ["arena-syntheses"] });
      void queryClient.invalidateQueries({ queryKey: ["arena-share-links"] });
      void queryClient.invalidateQueries({
        queryKey: ["arena-guest-feedback"],
      });
      void queryClient.invalidateQueries({ queryKey: ["team-bots"] });
      void queryClient.invalidateQueries({ queryKey: ["bot-jobs"] });
      void queryClient.invalidateQueries({ queryKey: ["rule-proposals"] });
      void queryClient.invalidateQueries({ queryKey: ["proof-cards"] });
      void queryClient.invalidateQueries({ queryKey: ["doc-check-rules"] });
      void queryClient.invalidateQueries({ queryKey: ["doc-check-results"] });
      void queryClient.invalidateQueries({ queryKey: ["team-releases"] });
    },
    [queryClient, session.user.id],
  );

  const handleTeamAdded = useCallback(
    (team: Team) => {
      const exists = session.teams.some((t) => t.id === team.id);
      const nextTeams = exists
        ? session.teams.map((t) => (t.id === team.id ? team : t))
        : [...session.teams, team];
      onSessionReplaced({
        ...session,
        teams: nextTeams,
      });
      setSelectedTeamId(team.id);
      setSelectedWorkspaceId(null);
      writeStoredTeamId(session.user.id, team.id);
      setTeamModal(null);
      void queryClient.invalidateQueries({ queryKey: ["auth-me"] });
    },
    [onSessionReplaced, queryClient, session],
  );

  const handleTeamUpdated = useCallback(
    (updated: Team) => {
      onSessionReplaced({
        ...session,
        teams: session.teams.map((t) => (t.id === updated.id ? updated : t)),
      });
    },
    [onSessionReplaced, session],
  );

  const handleLogout = useCallback(async () => {
    try {
      await apiClient.POST("/api/v1/auth/logout");
    } finally {
      onLoggedOut();
    }
  }, [onLoggedOut]);

  const closeAllModals = useCallback(() => {
    setCommandOpen(false);
    setCreateTaskOpen(false);
    setTeamModal(null);
    setSettingsOpen(false);
    setBugCaptureCtx(null);
    setBugDetailTarget(null);
    setTriageOpen(false);
    dispatchCloseFeatureModals();
  }, []);

  const toggleCommandPalette = useCallback(() => {
    if (commandOpen) {
      setCommandOpen(false);
      return;
    }
    closeAllModals();
    setCommandOpen(true);
  }, [closeAllModals, commandOpen]);

  const openCreateTask = useCallback(() => {
    closeAllModals();
    setCreateTaskOpen(true);
  }, [closeAllModals]);

  const openSettings = useCallback(
    (tab: SettingsTab) => {
      closeAllModals();
      setSettingsTab(tab);
      setSettingsOpen(true);
    },
    [closeAllModals],
  );

  const openTeamModal = useCallback(
    (mode: Exclude<TeamModalMode, null>) => {
      closeAllModals();
      setTeamModal(mode);
    },
    [closeAllModals],
  );

  const modalOpen =
    settingsOpen ||
    commandOpen ||
    teamModal !== null ||
    createTaskOpen ||
    bugCaptureCtx !== null ||
    bugDetailTarget !== null ||
    triageOpen;

  const shortcutOptions = useMemo(
    () => ({
      enabled: activeTeam !== undefined,
      triageOpen,
      onToggleCommandPalette: toggleCommandPalette,
      onNavigateDesk: () => {
        if (canSeeDesk) {
          setActiveView("desk");
        }
      },
      onNavigateArena: () => {
        if (canSeeArena) {
          setActiveView("arena");
        }
      },
      onNavigateAccess: () => {
        if (canSeeAccess) {
          setActiveView("access");
        }
      },
      onNavigatePipelines: () => {
        if (canSeePipelines) {
          setActiveView("pipelines");
        }
      },
      ...(taskBoardEnabled && canSeeArena && !modalOpen
        ? {
            onCreateTask: openCreateTask,
          }
        : {}),
      onEscape: () => {
        if (commandOpen) {
          setCommandOpen(false);
          return;
        }
        if (createTaskOpen) {
          setCreateTaskOpen(false);
          return;
        }
        if (teamModal !== null) {
          setTeamModal(null);
          return;
        }
        if (settingsOpen) {
          setSettingsOpen(false);
          return;
        }
        if (bugCaptureCtx !== null) {
          setBugCaptureCtx(null);
          return;
        }
        if (bugDetailTarget !== null) {
          setBugDetailTarget(null);
          return;
        }
        if (triageOpen) {
          setTriageOpen(false);
          return;
        }
        dispatchCloseFeatureModals();
      },
    }),
    [
      activeTeam,
      bugCaptureCtx,
      bugDetailTarget,
      canSeeAccess,
      canSeeArena,
      canSeeDesk,
      canSeePipelines,
      commandOpen,
      createTaskOpen,
      modalOpen,
      openCreateTask,
      settingsOpen,
      taskBoardEnabled,
      teamModal,
      toggleCommandPalette,
      triageOpen,
    ],
  );

  useKeyboardShortcuts(shortcutOptions);

  const commands: CommandItem[] = useMemo(() => {
    const base: CommandItem[] = [];
    if (taskBoardEnabled && canSeeArena) {
      base.push({
        id: "create-task",
        label: "Create task",
        hint: "C",
        onSelect: () => {
          openCreateTask();
        },
      });
    }
    if (canSeeDesk) {
      base.push({
        id: "nav-desk",
        label: "Go to My Desk",
        hint: "G 1",
        onSelect: () => {
          setActiveView("desk");
        },
      });
    }
    if (canSeeArena) {
      base.push({
        id: "nav-arena",
        label: "Go to Branch Arena",
        hint: "G 2",
        onSelect: () => {
          setActiveView("arena");
        },
      });
    }
    if (canSeeAccess) {
      base.push({
        id: "nav-access",
        label: "Go to Access & Resource Map",
        hint: "G 3",
        onSelect: () => {
          setActiveView("access");
        },
      });
    }
    if (canSeePipelines) {
      base.push({
        id: "nav-pipelines",
        label: "Go to Pipelines & Checks",
        hint: "G 4",
        onSelect: () => {
          setActiveView("pipelines");
        },
      });
    }
    if (arenaEnabled && canSeeArena) {
      base.push({
        id: "open-arena-gallery",
        label: "Open Branch Arena gallery",
        hint: "F4.1",
        onSelect: () => {
          setActiveView("arena");
          setArenaSubView("arena");
        },
      });
    }

    base.push({
      id: "open-capabilities",
      label: "Open Capability Blocks",
      hint: "Settings",
      onSelect: () => {
        openSettings("capabilities");
      },
    });

    if (modelAuthEnabled) {
      base.push({
        id: "open-model-auth",
        label: "Open Model Gateway Policy",
        hint: "F2.5",
        onSelect: () => {
          openSettings("model_auth");
        },
      });
    }

    if (blueprintsEnabled) {
      base.push({
        id: "open-blueprints",
        label: "Open Workspace Blueprints",
        hint: "F1.2",
        onSelect: () => {
          openSettings("blueprints");
        },
      });
    }

    if (skillshareEnabled) {
      base.push({
        id: "open-skillshare",
        label: "Open Skillshare Sync",
        hint: "F1.6",
        onSelect: () => {
          openSettings("skillshare");
        },
      });
    }

    if (triageEnabled) {
      base.push({
        id: "open-triage",
        label: "Open Triage Inbox",
        hint: "F2.6",
        onSelect: () => {
          closeAllModals();
          setTriageOpen(true);
        },
      });
    }

    base.push(
      {
        id: "open-members",
        label: "Open Team & Invites",
        hint: "F1.1",
        onSelect: () => {
          openSettings("members");
        },
      },
      {
        id: "create-team",
        label: "Create team space",
        onSelect: () => {
          openTeamModal("create");
        },
      },
      {
        id: "join-team",
        label: "Join team with invite code",
        onSelect: () => {
          openTeamModal("join");
        },
      },
    );

    for (const t of session.teams) {
      base.push({
        id: `switch-team-${t.id}`,
        label: `Switch team: ${t.name}`,
        hint: t.gitProvider,
        onSelect: () => {
          handleSelectTeam(t.id);
        },
      });
    }

    return base;
  }, [
    arenaEnabled,
    blueprintsEnabled,
    canSeeAccess,
    canSeeArena,
    canSeeDesk,
    canSeePipelines,
    closeAllModals,
    handleSelectTeam,
    modelAuthEnabled,
    openCreateTask,
    openSettings,
    openTeamModal,
    session.teams,
    skillshareEnabled,
    taskBoardEnabled,
    triageEnabled,
  ]);

  const activeOverlayApproval = useMemo(() => {
    if (!highRiskApprovalEnabled || triageOpen) {
      return null;
    }
    const list = approvalsQuery.data ?? [];
    return (
      list.find(
        (a) =>
          a.status === "pending" &&
          a.canDecide &&
          !dismissedOverlayIds.includes(a.id),
      ) ?? null
    );
  }, [
    approvalsQuery.data,
    dismissedOverlayIds,
    highRiskApprovalEnabled,
    triageOpen,
  ]);

  const triageItems = triageQuery.data?.items ?? [];
  const triagePendingCount = triageQuery.data?.pendingApprovalsCount ?? 0;
  const triageBadgeCount =
    triagePendingCount > 0 ? triagePendingCount : triageItems.length;
  const triageErrorMessage = triageQuery.isError
    ? extractApiErrorMessage(triageQuery.error, "Failed to load triage inbox")
    : highRiskApprovalEnabled && approvalsQuery.isError
      ? extractApiErrorMessage(
          approvalsQuery.error,
          "Failed to load approval requests",
        )
      : null;

  if (activeTeam === undefined) {
    return (
      <TeamOnboardingScreen
        user={session.user}
        onTeamSelected={handleTeamAdded}
        onLogout={() => {
          void handleLogout();
        }}
      />
    );
  }

  return (
    <div className="flex min-h-screen bg-zinc-950 text-zinc-100">
      <aside
        aria-label="Primary navigation"
        className="flex w-14 flex-col items-center justify-between border-r border-zinc-800/80 bg-zinc-950 py-3"
      >
        <div className="flex flex-col items-center gap-2">
          {canSeeDesk && (
            <button
              type="button"
              aria-label="My Desk"
              title="My Desk (G 1)"
              aria-pressed={effectiveView === "desk"}
              onClick={() => {
                setActiveView("desk");
              }}
              className={`flex h-9 w-9 items-center justify-center rounded-md transition-colors ${
                effectiveView === "desk"
                  ? "bg-zinc-800 text-zinc-50"
                  : "text-zinc-400 hover:bg-zinc-900 hover:text-zinc-200"
              }`}
            >
              <DeskIcon className="h-4 w-4" />
            </button>
          )}

          {canSeeArena && (
            <button
              type="button"
              aria-label="Branch Arena"
              title="Branch Arena (G 2)"
              aria-pressed={effectiveView === "arena"}
              onClick={() => {
                setActiveView("arena");
              }}
              className={`flex h-9 w-9 items-center justify-center rounded-md transition-colors ${
                effectiveView === "arena"
                  ? "bg-zinc-800 text-zinc-50"
                  : "text-zinc-400 hover:bg-zinc-900 hover:text-zinc-200"
              }`}
            >
              <ArenaIcon className="h-4 w-4" />
            </button>
          )}

          {canSeeAccess && (
            <button
              type="button"
              aria-label="Access & Resource Map"
              title="Access & Resource Map (G 3)"
              aria-pressed={effectiveView === "access"}
              onClick={() => {
                setActiveView("access");
              }}
              className={`flex h-9 w-9 items-center justify-center rounded-md transition-colors ${
                effectiveView === "access"
                  ? "bg-zinc-800 text-zinc-50"
                  : "text-zinc-400 hover:bg-zinc-900 hover:text-zinc-200"
              }`}
            >
              <ShieldIcon className="h-4 w-4" />
            </button>
          )}

          {canSeePipelines && (
            <button
              type="button"
              aria-label="Pipelines & Checks"
              title="Pipelines & Checks (G 4)"
              aria-pressed={effectiveView === "pipelines"}
              onClick={() => {
                setActiveView("pipelines");
              }}
              className={`flex h-9 w-9 items-center justify-center rounded-md transition-colors ${
                effectiveView === "pipelines"
                  ? "bg-zinc-800 text-zinc-50"
                  : "text-zinc-400 hover:bg-zinc-900 hover:text-zinc-200"
              }`}
            >
              <PipelineIcon className="h-4 w-4" />
            </button>
          )}
        </div>

        <button
          type="button"
          aria-label="Capability Blocks Settings"
          title="Capability Blocks & Settings"
          onClick={() => {
            openSettings("capabilities");
          }}
          className="flex h-9 w-9 items-center justify-center rounded-md text-zinc-400 transition-colors hover:bg-zinc-900 hover:text-zinc-200"
        >
          <SettingsIcon className="h-4 w-4" />
        </button>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-12 items-center justify-between border-b border-zinc-800/80 px-5">
          <div className="flex items-center gap-3">
            <TeamSwitcher
              teams={session.teams}
              activeTeam={activeTeam}
              onSelectTeam={handleSelectTeam}
              onOpenCreateTeam={() => {
                openTeamModal("create");
              }}
              onOpenJoinTeam={() => {
                openTeamModal("join");
              }}
            />
            <span className="hidden font-mono text-xs text-zinc-500 sm:inline">
              {activeTeam.aclMode} · {activeTeam.byosAccountSharing}
            </span>
          </div>

          <div className="flex items-center gap-2">
            {headerBudgetQuery.data !== undefined &&
              headerBudgetQuery.data !== null &&
              typeof headerBudgetQuery.data.limitCents === "number" &&
              headerBudgetQuery.data.limitCents > 0 && (
                <BudgetRing
                  percentUsed={headerBudgetQuery.data.percentUsed}
                  status={headerBudgetQuery.data.status}
                  usedCents={headerBudgetQuery.data.usedCents}
                  limitCents={headerBudgetQuery.data.limitCents}
                  currentRpm={headerBudgetQuery.data.currentRpm}
                  rpmLimit={headerBudgetQuery.data.rpmLimit}
                  onClick={() => {
                    openSettings("model_auth");
                  }}
                />
              )}

            <button
              type="button"
              aria-label="Command palette"
              onClick={toggleCommandPalette}
              className="inline-flex items-center gap-1.5 border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-xs text-zinc-400 hover:border-zinc-700 hover:text-zinc-200"
            >
              <CommandIcon className="h-3.5 w-3.5" />
              <span>K</span>
            </button>

            <span className="hidden text-xs text-zinc-400 md:inline">
              {session.user.displayName}
            </span>

            <button
              type="button"
              aria-label="Sign out"
              title="Sign out"
              onClick={() => {
                void handleLogout();
              }}
              className="flex h-7 w-7 items-center justify-center border border-zinc-800 text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100"
            >
              <LogOutIcon className="h-3.5 w-3.5" />
            </button>
          </div>
        </header>

        <main className="flex-1 p-6">
          <div className="mx-auto max-w-6xl space-y-5">
            <div className="flex flex-wrap items-center justify-between gap-3 border-b border-zinc-800/70 pb-3">
              <div>
                <h1 className="text-[15px] font-semibold tracking-tight text-zinc-100">
                  {effectiveView === "desk"
                    ? "My Desk"
                    : effectiveView === "arena"
                      ? "Branch Arena"
                      : effectiveView === "access"
                        ? "Access & Resource Map"
                        : effectiveView === "pipelines"
                          ? "Pipelines & Checks"
                          : "Team Space"}
                </h1>
                <p className="mt-0.5 text-xs text-zinc-400">
                  {effectiveView === "desk"
                    ? `${activeTeam.name} · T3 Code container workbench & sleep limits`
                    : effectiveView === "arena"
                      ? `${activeTeam.name} · task board & branch exploration`
                      : effectiveView === "access"
                        ? `${activeTeam.name} · tree ACL, custom roles & zero-secret resource topology`
                        : effectiveView === "pipelines"
                          ? `${activeTeam.name} · visual delivery blocks & DCO sign-off gate`
                          : `${activeTeam.name} · enable My Desk or Branch Arena in Capability Blocks`}
                </p>
              </div>

              <div className="flex items-center gap-3">
                {effectiveView === "arena" &&
                  taskBoardEnabled &&
                  arenaEnabled && (
                    <div
                      role="tablist"
                      aria-label="Branch Arena mode"
                      className="inline-flex border border-zinc-800 bg-zinc-950 p-0.5 text-xs"
                    >
                      <button
                        type="button"
                        role="tab"
                        aria-selected={effectiveArenaTab === "tasks"}
                        onClick={() => {
                          setArenaSubView("tasks");
                        }}
                        className={`px-2.5 py-1 ${
                          effectiveArenaTab === "tasks"
                            ? "bg-zinc-800 text-zinc-100"
                            : "text-zinc-400 hover:text-zinc-200"
                        }`}
                      >
                        Tasks
                      </button>
                      <button
                        type="button"
                        role="tab"
                        aria-selected={effectiveArenaTab === "arena"}
                        onClick={() => {
                          setArenaSubView("arena");
                        }}
                        className={`px-2.5 py-1 ${
                          effectiveArenaTab === "arena"
                            ? "bg-zinc-800 text-zinc-100"
                            : "text-zinc-400 hover:text-zinc-200"
                        }`}
                      >
                        Arena
                      </button>
                    </div>
                  )}

                <span className="font-mono text-xs text-zinc-500">
                  {String(activeTeam.enabledCapabilities.length)} blocks active
                </span>
              </div>
            </div>

            {effectiveView === "desk" ? (
              <MyDeskView
                key={activeTeam.id}
                team={activeTeam}
                selectedWorkspaceId={selectedWorkspaceId}
                onSelectWorkspace={setSelectedWorkspaceId}
                onOpenTasks={() => {
                  setActiveView("arena");
                  setArenaSubView("tasks");
                }}
                onOpenReportBug={(ctx) => {
                  closeAllModals();
                  setBugCaptureCtx(ctx);
                }}
                onOpenBugDetail={(target) => {
                  closeAllModals();
                  setBugDetailTarget({
                    bugId: target.bugId ?? null,
                    taskId: target.taskId ?? null,
                  });
                }}
              />
            ) : effectiveView === "arena" ? (
              effectiveArenaTab === "tasks" ? (
                <TaskBoardView
                  key={activeTeam.id}
                  team={activeTeam}
                  onOpenCreateTask={openCreateTask}
                  onOpenDeskForWorkspace={(workspaceId) => {
                    setSelectedWorkspaceId(workspaceId);
                    setActiveView("desk");
                  }}
                  onOpenBugDetail={(taskId) => {
                    closeAllModals();
                    setBugDetailTarget({ bugId: null, taskId });
                  }}
                />
              ) : (
                <BranchArenaView
                  key={activeTeam.id}
                  team={activeTeam}
                  onOpenDeskForWorkspace={(workspaceId) => {
                    setSelectedWorkspaceId(workspaceId);
                    setActiveView("desk");
                  }}
                  onOpenReportBug={(ctx) => {
                    closeAllModals();
                    setBugCaptureCtx(ctx);
                  }}
                  onOpenPipelines={
                    canSeePipelines
                      ? () => {
                          setActiveView("pipelines");
                        }
                      : undefined
                  }
                />
              )
            ) : effectiveView === "access" ? (
              <AccessResourceMapView key={activeTeam.id} team={activeTeam} />
            ) : effectiveView === "pipelines" ? (
              <PipelinesChecksView
                key={activeTeam.id}
                team={activeTeam}
                onOpenDeskForWorkspace={(workspaceId) => {
                  setSelectedWorkspaceId(workspaceId);
                  setActiveView("desk");
                }}
              />
            ) : (
              <div className="max-w-xl space-y-4">
                <HealthStatusCard />

                <section className="border border-zinc-800/80 bg-zinc-900/20 px-4 py-3">
                  <div className="flex items-center justify-between text-xs">
                    <span className="text-zinc-400">Team isolation boundary</span>
                    <span className="font-mono text-zinc-200">
                      {activeTeam.gitProvider} · {activeTeam.modelAuthMode}
                    </span>
                  </div>
                  <div className="mt-2 flex items-center justify-between border-t border-zinc-800/70 pt-2 text-xs">
                    <span className="text-zinc-400">Governance role</span>
                    <span className="font-mono text-zinc-300">
                      {activeTeam.currentMemberIsOwner
                        ? "Team Owner"
                        : "Egalitarian member"}
                    </span>
                  </div>
                </section>
              </div>
            )}
          </div>
        </main>
      </div>

      <SettingsDrawer
        key={`settings-${activeTeam.id}`}
        open={settingsOpen}
        activeTab={settingsTab}
        onTabChange={setSettingsTab}
        team={activeTeam}
        onTeamUpdated={handleTeamUpdated}
        statusSlot={<HealthStatusCard />}
        onClose={() => {
          setSettingsOpen(false);
        }}
      />

      {taskBoardEnabled && (
        <CreateTaskModal
          key={activeTeam.id}
          open={createTaskOpen}
          teamId={activeTeam.id}
          repos={quickReposQuery.data ?? []}
          reposError={
            quickReposQuery.isError
              ? extractApiErrorMessage(
                  quickReposQuery.error,
                  "Failed to load repositories",
                )
              : null
          }
          onClose={() => {
            setCreateTaskOpen(false);
          }}
        />
      )}

      <CommandPalette
        open={commandOpen}
        items={commands}
        onClose={() => {
          setCommandOpen(false);
        }}
      />

      {bugCaptureCtx !== null && (
        <BugCaptureModal
          key={`${activeTeam.id}-${bugCaptureCtx.candidateId ?? ""}-${bugCaptureCtx.branchName ?? ""}-${bugCaptureCtx.defaultTitle ?? ""}`}
          open
          teamId={activeTeam.id}
          initialContext={bugCaptureCtx}
          rrwebReplayEnabled={rrwebReplayEnabled}
          onClose={() => {
            setBugCaptureCtx(null);
          }}
        />
      )}

      <BugDetailDrawer
        key={`bug-drawer-${activeTeam.id}-${bugDetailTarget?.bugId ?? ""}-${bugDetailTarget?.taskId ?? ""}`}
        open={bugDetailTarget !== null}
        teamId={activeTeam.id}
        bugId={bugDetailTarget?.bugId ?? null}
        taskId={bugDetailTarget?.taskId ?? null}
        rrwebReplayEnabled={rrwebReplayEnabled}
        bugToAiFixEnabled={bugToAiFixEnabled}
        myDeskEnabled={deskEnabled}
        onOpenWorkspace={(workspaceId) => {
          setSelectedWorkspaceId(workspaceId);
          setActiveView("desk");
          setBugDetailTarget(null);
        }}
        onClose={() => {
          setBugDetailTarget(null);
        }}
      />

      {triageEnabled && (
        <>
          <HighRiskApprovalOverlay
            key={`${activeTeam.id}-${activeOverlayApproval?.id ?? ""}`}
            teamId={activeTeam.id}
            approval={activeOverlayApproval}
            onDismiss={(approvalId) => {
              setDismissedOverlayIds((prev) =>
                prev.includes(approvalId) ? prev : [...prev, approvalId],
              );
            }}
          />

          <button
            type="button"
            aria-label="Open triage inbox"
            title="Triage Inbox"
            onClick={() => {
              closeAllModals();
              setTriageOpen(true);
            }}
            className={`fixed bottom-5 right-5 z-30 inline-flex h-9 items-center gap-1.5 border px-3 text-xs transition-colors ${
              triageErrorMessage !== null
                ? "border-red-800/80 bg-zinc-950 text-red-300 hover:bg-zinc-900"
                : triagePendingCount > 0
                  ? "border-amber-700/80 bg-zinc-950 text-amber-200 hover:bg-zinc-900"
                  : "border-zinc-800 bg-zinc-950 text-zinc-300 hover:border-zinc-700 hover:text-zinc-100"
            }`}
          >
            <BellIcon className="h-3.5 w-3.5" />
            {triageErrorMessage !== null ? (
              <span className="h-1.5 w-1.5 rounded-full bg-red-400" />
            ) : (
              triageBadgeCount > 0 && (
                <span className="font-mono text-[11px] tabular-nums">
                  {String(triageBadgeCount)}
                </span>
              )
            )}
          </button>

          <TriageInboxDrawer
            key={`triage-${activeTeam.id}`}
            open={triageOpen}
            teamId={activeTeam.id}
            teamName={activeTeam.name}
            items={triageItems}
            approvals={approvalsQuery.data ?? []}
            isLoading={triageQuery.isPending}
            errorMessage={triageErrorMessage}
            onRefresh={() => {
              void triageQuery.refetch();
              if (highRiskApprovalEnabled) {
                void approvalsQuery.refetch();
              }
            }}
            onNavigateDesk={() => {
              setActiveView("desk");
            }}
            onOpenBugDetail={(bugId) => {
              closeAllModals();
              setBugDetailTarget({ bugId, taskId: null });
            }}
            onClose={() => {
              setTriageOpen(false);
            }}
          />
        </>
      )}

      {teamModal !== null && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label={
            teamModal === "create"
              ? "Create team space"
              : "Join team with invite code"
          }
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 px-4"
          onClick={() => {
            setTeamModal(null);
          }}
        >
          <div
            className="w-full max-w-md border border-zinc-800 bg-zinc-950 p-5 text-zinc-100"
            onClick={(e) => {
              e.stopPropagation();
            }}
          >
            <div className="mb-4 flex items-center justify-between border-b border-zinc-800/80 pb-3">
              <h2 className="text-[15px] font-semibold text-zinc-100">
                {teamModal === "create"
                  ? "Create team space"
                  : "Join existing team"}
              </h2>
              <button
                type="button"
                aria-label="Close modal"
                onClick={() => {
                  setTeamModal(null);
                }}
                className="flex h-7 w-7 items-center justify-center text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100"
              >
                <CloseIcon className="h-4 w-4" />
              </button>
            </div>

            {teamModal === "create" ? (
              <CreateTeamForm
                onCreated={handleTeamAdded}
                onCancel={() => {
                  setTeamModal(null);
                }}
              />
            ) : (
              <JoinTeamForm
                onJoined={handleTeamAdded}
                onCancel={() => {
                  setTeamModal(null);
                }}
              />
            )}
          </div>
        </div>
      )}
    </div>
  );
}

export function Shell() {
  const queryClient = useQueryClient();

  const meQuery = useQuery({
    queryKey: ["auth-me"],
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/auth/me");
      if (res.response.status === 401) {
        throw new UnauthenticatedError();
      }
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Control plane unavailable"),
        );
      }
      return res.data;
    },
  });

  const handleAuthenticated = useCallback(
    (session: AuthSessionResponse) => {
      queryClient.setQueryData(["auth-me"], session);
    },
    [queryClient],
  );

  const handleLoggedOut = useCallback(() => {
    queryClient.clear();
    void queryClient.invalidateQueries({ queryKey: ["auth-me"] });
  }, [queryClient]);

  if (meQuery.isPending) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-zinc-950 text-xs text-zinc-400">
        Loading session...
      </div>
    );
  }

  if (meQuery.isError) {
    if (meQuery.error instanceof UnauthenticatedError) {
      return <AuthScreen onAuthenticated={handleAuthenticated} />;
    }
    return (
      <div className="flex min-h-screen items-center justify-center bg-zinc-950 px-4 text-zinc-100">
        <div className="w-full max-w-sm border border-red-900/70 bg-zinc-950 p-5 text-xs">
          <div className="flex items-center gap-2 text-red-400">
            <span className="h-1.5 w-1.5 rounded-full bg-red-400" />
            <span>{meQuery.error.message}</span>
          </div>
          <button
            type="button"
            onClick={() => {
              void meQuery.refetch();
            }}
            className="mt-4 border border-zinc-800 px-3 py-1.5 text-zinc-200 hover:bg-zinc-900"
          >
            Retry
          </button>
        </div>
      </div>
    );
  }

  return (
    <AuthenticatedShell
      session={meQuery.data}
      onSessionReplaced={handleAuthenticated}
      onLoggedOut={handleLoggedOut}
    />
  );
}

function extractPublicReviewToken(pathname: string): string | null {
  const match = pathname.match(/^\/review\/([A-Za-z0-9_-]+)\/?$/);
  return match?.[1] ?? null;
}

export function App() {
  const [queryClient] = useState(createQueryClient);
  const publicReviewToken =
    typeof window !== "undefined"
      ? extractPublicReviewToken(window.location.pathname)
      : null;

  return (
    <QueryClientProvider client={queryClient}>
      {publicReviewToken !== null ? (
        <PublicReviewView shareToken={publicReviewToken} />
      ) : (
        <Shell />
      )}
    </QueryClientProvider>
  );
}
