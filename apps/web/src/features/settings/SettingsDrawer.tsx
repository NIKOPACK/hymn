import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import {
  hasCapability,
  type BlueprintRolePreset,
  type ByosAccountSharing,
  type CapabilityKey,
  type LocalLLMHealthResponse,
  type LocalLLMProvider,
  type LocalLLMProviderType,
  type ModelAuthMode,
  type ModelGatewayCheckResponse,
  type Team,
  type TeamInvite,
} from "../../api/types.ts";
import { BudgetRing } from "../../shared/ui/BudgetRing.tsx";
import {
  BotIcon,
  BoxIcon,
  CheckIcon,
  CloseIcon,
  CodeIcon,
  CopyIcon,
  FileTextIcon,
  LayersIcon,
  PlusIcon,
  RefreshIcon,
  ShieldIcon,
  SlidersIcon,
  TrashIcon,
  UsersIcon,
} from "../../shared/ui/Icons.tsx";
import { SkillshareSettingsTab } from "./SkillshareSettingsTab.tsx";
import { TeamBotsSection } from "./TeamBotsSection.tsx";

export type SettingsTab =
  | "capabilities"
  | "model_auth"
  | "blueprints"
  | "skillshare"
  | "members";
type InviteStatus = "revoked" | "expired" | "exhausted" | "active";

interface SettingsDrawerProps {
  open: boolean;
  activeTab: SettingsTab;
  onTabChange: (tab: SettingsTab) => void;
  team: Team;
  onTeamUpdated: (team: Team) => void;
  onClose: () => void;
  statusSlot?: ReactNode;
}

interface ModelAuthDraft {
  teamId: string;
  modelMode: ModelAuthMode;
  byosSharing: ByosAccountSharing;
  gatewayBaseUrl: string;
  defaultModel: string;
  rpmLimit: string;
  monthlyBudgetCents: string;
}

interface ScopedNotice {
  teamId: string;
  message: string;
}

const ROLE_PRESET_OPTIONS: ReadonlyArray<{
  id: BlueprintRolePreset;
  label: string;
}> = [
  { id: "dev", label: "dev" },
  { id: "qa", label: "qa" },
  { id: "doc", label: "doc" },
  { id: "general", label: "general" },
];

const STACK_OPTIONS = ["go", "ts", "python", "rust"] as const;

function renderPresetIcon(preset: BlueprintRolePreset) {
  switch (preset) {
    case "dev":
      return <CodeIcon className="h-3.5 w-3.5" />;
    case "qa":
      return <ShieldIcon className="h-3.5 w-3.5" />;
    case "doc":
      return <FileTextIcon className="h-3.5 w-3.5" />;
    case "general":
      return <BoxIcon className="h-3.5 w-3.5" />;
  }
}

function getInviteStatus(inv: TeamInvite): InviteStatus {
  if (inv.revoked) {
    return "revoked";
  }
  const expiresMs = Date.parse(inv.expiresAt);
  if (!Number.isNaN(expiresMs) && expiresMs <= Date.now()) {
    return "expired";
  }
  if (inv.useCount >= inv.maxUses) {
    return "exhausted";
  }
  return "active";
}

function readScopedMessage(notice: ScopedNotice | null, teamId: string): string | null {
  if (notice === null || notice.teamId !== teamId) {
    return null;
  }
  return notice.message;
}

export function SettingsDrawer({
  open,
  activeTab,
  onTabChange,
  team,
  onTeamUpdated,
  onClose,
  statusSlot,
}: SettingsDrawerProps) {
  const queryClient = useQueryClient();
  const [capErrorNotice, setCapErrorNotice] = useState<ScopedNotice | null>(null);
  const [modelDraft, setModelDraft] = useState<ModelAuthDraft | null>(null);
  const [modelMsgNotice, setModelMsgNotice] = useState<ScopedNotice | null>(null);
  const [modelErrNotice, setModelErrNotice] = useState<ScopedNotice | null>(null);
  const [gatewayProbe, setGatewayProbe] = useState<{
    teamId: string;
    ok: boolean;
    result?: ModelGatewayCheckResponse;
    error?: string;
  } | null>(null);
  const [inviteMaxUses, setInviteMaxUses] = useState("5");
  const [inviteHours, setInviteHours] = useState("72");
  const [inviteErrNotice, setInviteErrNotice] = useState<ScopedNotice | null>(null);
  const [copiedInviteId, setCopiedInviteId] = useState<string | null>(null);

  const [llmName, setLlmName] = useState("");
  const [llmType, setLlmType] = useState<LocalLLMProviderType>("ollama");
  const [llmBaseUrl, setLlmBaseUrl] = useState("");
  const [llmApiKey, setLlmApiKey] = useState("");
  const [llmAirGapped, setLlmAirGapped] = useState(false);
  const [llmErrNotice, setLlmErrNotice] = useState<ScopedNotice | null>(null);
  const [llmProbe, setLlmProbe] = useState<{
    teamId: string;
    providerId: string;
    ok: boolean;
    result?: LocalLLMHealthResponse;
    error?: string;
  } | null>(null);

  const [bpName, setBpName] = useState("");
  const [bpRolePreset, setBpRolePreset] = useState<BlueprintRolePreset>("dev");
  const [bpStacks, setBpStacks] = useState<string[]>(["go", "ts"]);
  const [bpPorts, setBpPorts] = useState("8080, 5173");
  const [bpCaches, setBpCaches] = useState("/home/coder/.cache/go-build");
  const [bpTools, setBpTools] = useState({
    t3Code: true,
    skillshare: false,
    claudeCode: true,
    codex: true,
  });
  const [bpCpu, setBpCpu] = useState(2000);
  const [bpRam, setBpRam] = useState(2048);
  const [bpIdle, setBpIdle] = useState(30);
  const [bpErrNotice, setBpErrNotice] = useState<ScopedNotice | null>(null);

  const modelAuthEnabled = hasCapability(team, "model_auth_core");
  const localLLMEnabled = hasCapability(team, "local_llm");
  const blueprintsEnabled = hasCapability(team, "workspace_blueprints");
  const skillshareEnabled = hasCapability(team, "skillshare_sync");
  const teamBotsEnabled = hasCapability(team, "team_bots");
  const effectiveTab: SettingsTab =
    (!modelAuthEnabled && activeTab === "model_auth") ||
    (!blueprintsEnabled && activeTab === "blueprints") ||
    (!skillshareEnabled && activeTab === "skillshare")
      ? "capabilities"
      : activeTab;

  const capError = readScopedMessage(capErrorNotice, team.id);
  const modelMsg = readScopedMessage(modelMsgNotice, team.id);
  const modelErr = readScopedMessage(modelErrNotice, team.id);
  const inviteErr = readScopedMessage(inviteErrNotice, team.id);
  const llmErr = readScopedMessage(llmErrNotice, team.id);
  const bpErr = readScopedMessage(bpErrNotice, team.id);

  const capabilitiesQuery = useQuery({
    queryKey: ["capabilities"],
    enabled: open && effectiveTab === "capabilities",
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/capabilities");
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load capabilities catalog"),
        );
      }
      return res.data.items;
    },
  });

  const modelAuthQuery = useQuery({
    queryKey: ["team-model-auth", team.id],
    enabled: open && modelAuthEnabled && effectiveTab === "model_auth",
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/model-auth", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load model auth config"),
        );
      }
      return res.data;
    },
  });

  const budgetQuery = useQuery({
    queryKey: ["team-model-budget", team.id],
    enabled: open && modelAuthEnabled && effectiveTab === "model_auth",
    queryFn: async () => {
      const res = await apiClient.GET(
        "/api/v1/teams/{teamId}/model-auth/budget",
        {
          params: { path: { teamId: team.id } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        return null;
      }
      return res.data;
    },
  });

  const localLLMQuery = useQuery({
    queryKey: ["local-llm-providers", team.id],
    enabled:
      open &&
      modelAuthEnabled &&
      localLLMEnabled &&
      effectiveTab === "model_auth",
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/local-llm", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(
            res.error,
            "Failed to load local LLM providers",
          ),
        );
      }
      return res.data.items;
    },
  });

  const membersQuery = useQuery({
    queryKey: ["team-members", team.id],
    enabled: open && effectiveTab === "members",
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/members", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load team members"),
        );
      }
      return res.data.items;
    },
  });

  const invitesQuery = useQuery({
    queryKey: ["team-invites", team.id],
    enabled: open && effectiveTab === "members",
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/invites", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load team invites"),
        );
      }
      return res.data.items;
    },
  });

  const blueprintsQuery = useQuery({
    queryKey: ["team-blueprints", team.id],
    enabled: open && blueprintsEnabled && effectiveTab === "blueprints",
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

  const callerEffectiveQuery = useQuery({
    queryKey: ["acl-effective", team.id, team.currentMemberId],
    enabled:
      open &&
      effectiveTab === "members" &&
      teamBotsEnabled &&
      team.aclMode === "tree_acl" &&
      !team.currentMemberIsOwner,
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/acl/effective", {
        params: {
          path: { teamId: team.id },
          query: { memberId: team.currentMemberId },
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

  const canManageBots =
    team.currentMemberIsOwner ||
    (team.aclMode === "tree_acl" &&
      (callerEffectiveQuery.data?.items.some(
        (entry) =>
          entry.nodePath === "/team/governance" &&
          entry.permission === "manage",
      ) ??
        false));

  const baseModelDraft: ModelAuthDraft = {
    teamId: team.id,
    modelMode: modelAuthQuery.data?.modelAuthMode ?? team.modelAuthMode,
    byosSharing:
      modelAuthQuery.data?.byosAccountSharing ?? team.byosAccountSharing,
    gatewayBaseUrl: modelAuthQuery.data?.gatewayBaseUrl ?? "",
    defaultModel: modelAuthQuery.data?.defaultModel ?? "",
    rpmLimit: String(modelAuthQuery.data?.rpmLimit ?? 0),
    monthlyBudgetCents: String(modelAuthQuery.data?.monthlyBudgetCents ?? 0),
  };

  const activeDraft =
    modelDraft !== null && modelDraft.teamId === team.id
      ? modelDraft
      : baseModelDraft;

  const activeProbe =
    gatewayProbe !== null && gatewayProbe.teamId === team.id
      ? gatewayProbe
      : null;

  const updateDraft = (patch: Partial<Omit<ModelAuthDraft, "teamId">>) => {
    setModelDraft({
      ...activeDraft,
      ...patch,
      teamId: team.id,
    });
  };

  const toggleCapabilityMutation = useMutation({
    mutationFn: async (vars: { key: CapabilityKey; enabled: boolean }) => {
      const res = await apiClient.PATCH(
        "/api/v1/teams/{teamId}/capabilities/{capabilityKey}",
        {
          params: { path: { teamId: team.id, capabilityKey: vars.key } },
          body: { enabled: vars.enabled },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to update capability"),
        );
      }
      return res.data;
    },
    onMutate: (vars) => {
      setCapErrorNotice(null);
      const previous = team;
      const nextCaps = vars.enabled
        ? Array.from(new Set([...team.enabledCapabilities, vars.key])).sort()
        : team.enabledCapabilities.filter((k) => k !== vars.key);
      const nextACLMode =
        vars.key === "tree_acl"
          ? vars.enabled
            ? "tree_acl"
            : "egalitarian"
          : team.aclMode;
      onTeamUpdated({
        ...team,
        aclMode: nextACLMode,
        enabledCapabilities: nextCaps,
      });
      return { previous };
    },
    onError: (err, _vars, context) => {
      if (context?.previous !== undefined) {
        onTeamUpdated(context.previous);
      }
      setCapErrorNotice({
        teamId: team.id,
        message: extractApiErrorMessage(err, "Failed to update capability"),
      });
    },
    onSuccess: (updatedTeam) => {
      onTeamUpdated(updatedTeam);
      void queryClient.invalidateQueries({ queryKey: ["auth-me"] });
      void queryClient.invalidateQueries({
        queryKey: ["acl-overview", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["acl-effective", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["team-members", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["local-llm-providers", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["team-blueprints", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["skillshare-config", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["skillshare-audits", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["context-freshness", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["file-lanes", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["arena-syntheses", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["arena-share-links", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["arena-guest-feedback", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["team-bots", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["bot-jobs", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["rule-proposals", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["team-triage", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["proof-cards", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["doc-check-rules", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["doc-check-results", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["team-releases", team.id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["team-pipelines", team.id],
      });
    },
  });

  const createBlueprintMutation = useMutation({
    mutationFn: async () => {
      const parsedPorts = bpPorts
        .split(",")
        .map((p) => Number.parseInt(p.trim(), 10))
        .filter((n) => !Number.isNaN(n) && n > 0);
      const parsedCaches = bpCaches
        .split(",")
        .map((c) => c.trim())
        .filter((c) => c !== "");
      const res = await apiClient.POST("/api/v1/teams/{teamId}/blueprints", {
        params: { path: { teamId: team.id } },
        body: {
          name: bpName.trim(),
          rolePreset: bpRolePreset,
          languageStacks: bpStacks,
          exposedPorts: parsedPorts,
          aiTools: bpTools,
          sharedCachePaths: parsedCaches,
          cpuMillicores: bpCpu,
          memoryMb: bpRam,
          idleTimeoutMinutes: bpIdle,
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to create blueprint"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setBpErrNotice(null);
      setBpName("");
      void queryClient.invalidateQueries({
        queryKey: ["team-blueprints", team.id],
      });
    },
    onError: (err) => {
      setBpErrNotice({
        teamId: team.id,
        message: extractApiErrorMessage(err, "Failed to create blueprint"),
      });
    },
  });

  const deleteBlueprintMutation = useMutation({
    mutationFn: async (blueprintId: string) => {
      const res = await apiClient.DELETE(
        "/api/v1/teams/{teamId}/blueprints/{blueprintId}",
        {
          params: { path: { teamId: team.id, blueprintId } },
        },
      );
      if (!res.response.ok) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to delete blueprint"),
        );
      }
    },
    onSuccess: () => {
      setBpErrNotice(null);
      void queryClient.invalidateQueries({
        queryKey: ["team-blueprints", team.id],
      });
    },
    onError: (err) => {
      setBpErrNotice({
        teamId: team.id,
        message: extractApiErrorMessage(err, "Failed to delete blueprint"),
      });
    },
  });

  const createLocalLLMMutation = useMutation({
    mutationFn: async () => {
      const res = await apiClient.POST("/api/v1/teams/{teamId}/local-llm", {
        params: { path: { teamId: team.id } },
        body: {
          name: llmName.trim(),
          providerType: llmType,
          baseUrl: llmBaseUrl.trim(),
          ...(llmApiKey.trim() !== "" ? { apiKey: llmApiKey.trim() } : {}),
          airGappedFallback: llmAirGapped,
          enabled: true,
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to add local LLM provider"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setLlmErrNotice(null);
      setLlmName("");
      setLlmBaseUrl("");
      setLlmApiKey("");
      setLlmAirGapped(false);
      void queryClient.invalidateQueries({
        queryKey: ["local-llm-providers", team.id],
      });
    },
    onError: (err) => {
      setLlmErrNotice({
        teamId: team.id,
        message: extractApiErrorMessage(err, "Failed to add local LLM provider"),
      });
    },
  });

  const toggleLocalLLMMutation = useMutation({
    mutationFn: async (vars: {
      provider: LocalLLMProvider;
      enabled?: boolean;
      airGappedFallback?: boolean;
    }) => {
      const res = await apiClient.PATCH(
        "/api/v1/teams/{teamId}/local-llm/{providerId}",
        {
          params: { path: { teamId: team.id, providerId: vars.provider.id } },
          body: {
            ...(vars.enabled !== undefined ? { enabled: vars.enabled } : {}),
            ...(vars.airGappedFallback !== undefined
              ? { airGappedFallback: vars.airGappedFallback }
              : {}),
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to update provider"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setLlmErrNotice(null);
      void queryClient.invalidateQueries({
        queryKey: ["local-llm-providers", team.id],
      });
    },
    onError: (err) => {
      setLlmErrNotice({
        teamId: team.id,
        message: extractApiErrorMessage(err, "Failed to update provider"),
      });
    },
  });

  const checkLocalLLMMutation = useMutation({
    mutationFn: async (providerId: string) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/local-llm/{providerId}/check",
        {
          params: { path: { teamId: team.id, providerId } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Local LLM endpoint unavailable"),
        );
      }
      return res.data;
    },
    onSuccess: (data, providerId) => {
      setLlmProbe({
        teamId: team.id,
        providerId,
        ok: true,
        result: data,
      });
      void queryClient.invalidateQueries({
        queryKey: ["local-llm-providers", team.id],
      });
    },
    onError: (err, providerId) => {
      setLlmProbe({
        teamId: team.id,
        providerId,
        ok: false,
        error: extractApiErrorMessage(err, "Local LLM endpoint unavailable"),
      });
      void queryClient.invalidateQueries({
        queryKey: ["local-llm-providers", team.id],
      });
    },
  });

  const deleteLocalLLMMutation = useMutation({
    mutationFn: async (providerId: string) => {
      const res = await apiClient.DELETE(
        "/api/v1/teams/{teamId}/local-llm/{providerId}",
        {
          params: { path: { teamId: team.id, providerId } },
        },
      );
      if (!res.response.ok) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to delete provider"),
        );
      }
    },
    onSuccess: () => {
      setLlmErrNotice(null);
      void queryClient.invalidateQueries({
        queryKey: ["local-llm-providers", team.id],
      });
    },
    onError: (err) => {
      setLlmErrNotice({
        teamId: team.id,
        message: extractApiErrorMessage(err, "Failed to delete provider"),
      });
    },
  });

  const saveModelAuthMutation = useMutation({
    mutationFn: async () => {
      const parsedRpm = Number.parseInt(activeDraft.rpmLimit, 10);
      const parsedBudget = Number.parseInt(activeDraft.monthlyBudgetCents, 10);
      const res = await apiClient.PATCH("/api/v1/teams/{teamId}/model-auth", {
        params: { path: { teamId: team.id } },
        body: {
          modelAuthMode: activeDraft.modelMode,
          byosAccountSharing: activeDraft.byosSharing,
          gatewayBaseUrl: activeDraft.gatewayBaseUrl.trim(),
          defaultModel: activeDraft.defaultModel.trim(),
          rpmLimit: Number.isNaN(parsedRpm) ? 0 : parsedRpm,
          monthlyBudgetCents: Number.isNaN(parsedBudget) ? 0 : parsedBudget,
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to save model auth"),
        );
      }
      return res.data;
    },
    onSuccess: (data) => {
      setModelErrNotice(null);
      setModelMsgNotice({ teamId: team.id, message: "Model auth policy saved" });
      setModelDraft(null);
      setGatewayProbe(null);
      queryClient.setQueryData(["team-model-auth", team.id], data);
      onTeamUpdated({
        ...team,
        modelAuthMode: data.modelAuthMode,
        byosAccountSharing: data.byosAccountSharing,
      });
      void queryClient.invalidateQueries({ queryKey: ["auth-me"] });
      void queryClient.invalidateQueries({
        queryKey: ["team-model-budget", team.id],
      });
    },
    onError: (err) => {
      setModelMsgNotice(null);
      setModelErrNotice({
        teamId: team.id,
        message: extractApiErrorMessage(err, "Failed to save model auth"),
      });
    },
  });

  const checkGatewayMutation = useMutation({
    mutationFn: async () => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/model-auth/check",
        {
          params: { path: { teamId: team.id } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Gateway check failed"),
        );
      }
      return res.data;
    },
    onSuccess: (result) => {
      setGatewayProbe({ teamId: team.id, ok: true, result });
    },
    onError: (err) => {
      setGatewayProbe({
        teamId: team.id,
        ok: false,
        error: extractApiErrorMessage(err, "SOURCE_UNAVAILABLE"),
      });
    },
  });

  const createInviteMutation = useMutation({
    mutationFn: async () => {
      const parsedUses = Number.parseInt(inviteMaxUses, 10);
      const parsedHours = Number.parseInt(inviteHours, 10);
      const res = await apiClient.POST("/api/v1/teams/{teamId}/invites", {
        params: { path: { teamId: team.id } },
        body: {
          maxUses: Number.isNaN(parsedUses) ? 5 : parsedUses,
          expiresInHours: Number.isNaN(parsedHours) ? 72 : parsedHours,
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to create invite"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setInviteErrNotice(null);
      void queryClient.invalidateQueries({ queryKey: ["team-invites", team.id] });
    },
    onError: (err) => {
      setInviteErrNotice({
        teamId: team.id,
        message: extractApiErrorMessage(err, "Failed to create invite"),
      });
    },
  });

  const revokeInviteMutation = useMutation({
    mutationFn: async (inviteId: string) => {
      const res = await apiClient.DELETE(
        "/api/v1/teams/{teamId}/invites/{inviteId}",
        {
          params: { path: { teamId: team.id, inviteId } },
        },
      );
      if (!res.response.ok) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to revoke invite"),
        );
      }
    },
    onSuccess: () => {
      setInviteErrNotice(null);
      void queryClient.invalidateQueries({ queryKey: ["team-invites", team.id] });
    },
    onError: (err) => {
      setInviteErrNotice({
        teamId: team.id,
        message: extractApiErrorMessage(err, "Failed to revoke invite"),
      });
    },
  });

  const handleCopyInvite = async (inviteId: string, code: string) => {
    setInviteErrNotice(null);
    if (
      typeof navigator === "undefined" ||
      typeof navigator.clipboard === "undefined"
    ) {
      setInviteErrNotice({
        teamId: team.id,
        message: "Clipboard access unavailable in this browser context",
      });
      return;
    }
    try {
      await navigator.clipboard.writeText(code);
      setCopiedInviteId(inviteId);
    } catch (err) {
      setInviteErrNotice({
        teamId: team.id,
        message: extractApiErrorMessage(err, "Failed to copy invite code"),
      });
    }
  };

  if (!open) {
    return null;
  }

  const v01Capabilities = (capabilitiesQuery.data ?? []).filter(
    (c) => c.release === "v0.1",
  );
  const shippedOptInCapabilities = (capabilitiesQuery.data ?? []).filter(
    (c) => c.release !== "v0.1" && c.shipped,
  );
  const v01ActiveCount =
    v01Capabilities.length > 0
      ? v01Capabilities.filter((c) =>
          team.enabledCapabilities.includes(c.key),
        ).length
      : team.enabledCapabilities.filter(
          (k) => k !== "tree_acl" && k !== "access_resource_map",
        ).length;

  const visibleTabs = [
    {
      id: "capabilities" as const,
      label: "Capability Blocks",
      Icon: SlidersIcon,
    },
    ...(modelAuthEnabled
      ? [
          {
            id: "model_auth" as const,
            label: "Model Gateway",
            Icon: ShieldIcon,
          },
        ]
      : []),
    ...(blueprintsEnabled
      ? [
          {
            id: "blueprints" as const,
            label: "Blueprints",
            Icon: LayersIcon,
          },
        ]
      : []),
    ...(skillshareEnabled
      ? [
          {
            id: "skillshare" as const,
            label: "Skillshare",
            Icon: FileTextIcon,
          },
        ]
      : []),
    {
      id: "members" as const,
      label: "Team & Invites",
      Icon: UsersIcon,
    },
  ];

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Team settings and capability blocks"
      className="fixed inset-0 z-40 flex justify-end bg-black/50"
      onClick={onClose}
    >
      <div
        className="flex h-full w-full max-w-lg flex-col border-l border-zinc-800 bg-zinc-950 text-zinc-100"
        onClick={(e) => {
          e.stopPropagation();
        }}
      >
        <header className="flex items-center justify-between border-b border-zinc-800/80 px-5 py-3.5">
          <div>
            <h2 className="text-[15px] font-semibold tracking-tight text-zinc-100">
              {team.name} · Settings
            </h2>
            <p className="mt-0.5 text-xs text-zinc-400">
              {team.aclMode} ·{" "}
              {team.currentMemberIsOwner ? "Team Owner" : "Egalitarian member"}
            </p>
          </div>
          <button
            type="button"
            aria-label="Close settings drawer"
            onClick={onClose}
            className="flex h-7 w-7 items-center justify-center text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100"
          >
            <CloseIcon className="h-4 w-4" />
          </button>
        </header>

        <nav
          aria-label="Settings sections"
          className={`grid border-b border-zinc-800/80 text-xs ${
            visibleTabs.length === 5
              ? "grid-cols-5"
              : visibleTabs.length === 4
                ? "grid-cols-4"
                : visibleTabs.length === 3
                  ? "grid-cols-3"
                  : "grid-cols-2"
          }`}
        >
          {visibleTabs.map(({ id, label, Icon }) => (
            <button
              key={id}
              type="button"
              aria-selected={effectiveTab === id}
              onClick={() => {
                onTabChange(id);
              }}
              className={`flex items-center justify-center gap-1.5 border-b-2 py-2.5 font-medium ${
                effectiveTab === id
                  ? "border-zinc-100 text-zinc-100"
                  : "border-transparent text-zinc-400 hover:text-zinc-200"
              }`}
            >
              <Icon className="h-3.5 w-3.5" />
              <span>{label}</span>
            </button>
          ))}
        </nav>

        <div className="flex-1 overflow-y-auto px-5 py-4">
          {effectiveTab === "capabilities" && (
            <div className="space-y-6">
              <section>
                <div className="flex items-center justify-between border-b border-zinc-800/70 pb-2">
                  <h3 className="text-[13px] font-medium text-zinc-100">
                    Opt-in blocks (v0.2 – v0.3)
                  </h3>
                  <span className="font-mono text-xs text-zinc-500">
                    default off
                  </span>
                </div>
                <ul className="divide-y divide-zinc-900">
                  {shippedOptInCapabilities.map((cap) => {
                    const enabled = team.enabledCapabilities.includes(cap.key);
                    const locked = !team.currentMemberIsOwner;
                    return (
                      <li
                        key={cap.key}
                        className="flex items-center justify-between py-2.5 text-[13px]"
                      >
                        <div className="min-w-0">
                          <span className="font-mono text-xs text-zinc-500">
                            {cap.featureId}
                          </span>{" "}
                          <span className="text-zinc-200">{cap.key}</span>
                          <span className="ml-2 font-mono text-xs text-zinc-500">
                            {cap.release}
                          </span>
                        </div>
                        <button
                          type="button"
                          role="switch"
                          aria-checked={enabled}
                          aria-label={`Toggle ${cap.key}`}
                          disabled={locked}
                          onClick={() => {
                            toggleCapabilityMutation.mutate({
                              key: cap.key,
                              enabled: !enabled,
                            });
                          }}
                          className={`border px-2 py-0.5 font-mono text-xs transition-colors disabled:cursor-not-allowed disabled:opacity-50 ${
                            enabled
                              ? "border-emerald-700/70 bg-emerald-950/50 text-emerald-300"
                              : "border-zinc-800 bg-zinc-900 text-zinc-400"
                          }`}
                        >
                          {enabled ? "on" : "off"}
                        </button>
                      </li>
                    );
                  })}
                </ul>
              </section>

              <section>
                <div className="flex items-center justify-between border-b border-zinc-800/70 pb-2">
                  <h3 className="text-[13px] font-medium text-zinc-100">
                    Day-0 core blocks (v0.1)
                  </h3>
                  <span className="font-mono text-xs text-zinc-500">
                    {String(v01ActiveCount)}/{String(v01Capabilities.length || 10)} active
                  </span>
                </div>

                {capError !== null && (
                  <p role="alert" className="mt-2 text-xs text-red-400">
                    {capError}
                  </p>
                )}

                {capabilitiesQuery.isPending ? (
                  <p className="py-3 text-xs text-zinc-400">
                    Loading capabilities...
                  </p>
                ) : capabilitiesQuery.isError ? (
                  <p role="alert" className="py-3 text-xs text-red-400">
                    {extractApiErrorMessage(
                      capabilitiesQuery.error,
                      "Failed to load capabilities catalog",
                    )}
                  </p>
                ) : (
                  <ul className="divide-y divide-zinc-900">
                    {v01Capabilities.map((cap) => {
                      const enabled = team.enabledCapabilities.includes(cap.key);
                      const locked =
                        !team.currentMemberIsOwner ||
                        cap.key === "team_space_core";
                      return (
                        <li
                          key={cap.key}
                          className="flex items-center justify-between py-2.5 text-[13px]"
                        >
                          <div className="min-w-0">
                            <span className="font-mono text-xs text-zinc-500">
                              {cap.featureId}
                            </span>{" "}
                            <span className="text-zinc-200">{cap.key}</span>
                          </div>
                          <button
                            type="button"
                            role="switch"
                            aria-checked={enabled}
                            aria-label={`Toggle ${cap.key}`}
                            disabled={locked}
                            onClick={() => {
                              toggleCapabilityMutation.mutate({
                                key: cap.key,
                                enabled: !enabled,
                              });
                            }}
                            className={`border px-2 py-0.5 font-mono text-xs transition-colors disabled:cursor-not-allowed disabled:opacity-50 ${
                              enabled
                                ? "border-emerald-700/70 bg-emerald-950/50 text-emerald-300"
                                : "border-zinc-800 bg-zinc-900 text-zinc-400"
                            }`}
                          >
                            {enabled ? "on" : "off"}
                          </button>
                        </li>
                      );
                    })}
                  </ul>
                )}
              </section>
            </div>
          )}

          {effectiveTab === "model_auth" && (
            <div className="space-y-5">
              {modelAuthQuery.isPending ? (
                <p className="text-xs text-zinc-400">
                  Loading model gateway policy...
                </p>
              ) : modelAuthQuery.isError ? (
                <p role="alert" className="text-xs text-red-400">
                  {extractApiErrorMessage(
                    modelAuthQuery.error,
                    "Failed to load model auth config",
                  )}
                </p>
              ) : (
                <>
                  <form
                    className="space-y-4"
                    onSubmit={(e) => {
                      e.preventDefault();
                      saveModelAuthMutation.mutate();
                    }}
                  >
                    <div>
                      <span className="block text-xs text-zinc-400">
                        Model auth mode
                      </span>
                      <div className="mt-1 grid grid-cols-2 gap-1.5">
                        {(["byos", "litellm_gateway"] as const).map((mode) => (
                          <button
                            key={mode}
                            type="button"
                            disabled={!team.currentMemberIsOwner}
                            aria-pressed={activeDraft.modelMode === mode}
                            onClick={() => {
                              updateDraft({ modelMode: mode });
                            }}
                            className={`border px-2.5 py-1.5 font-mono text-xs transition-colors disabled:opacity-60 ${
                              activeDraft.modelMode === mode
                                ? "border-zinc-500 bg-zinc-800 text-zinc-100"
                                : "border-zinc-800 bg-zinc-900/40 text-zinc-400"
                            }`}
                          >
                            {mode}
                          </button>
                        ))}
                      </div>
                    </div>

                    <div>
                      <span className="block text-xs text-zinc-400">
                        BYOS credential isolation
                      </span>
                      <div className="mt-1 grid grid-cols-2 gap-1.5">
                        {(["strict_personal", "team_shared"] as const).map(
                          (sharing) => (
                            <button
                              key={sharing}
                              type="button"
                              disabled={!team.currentMemberIsOwner}
                              aria-pressed={activeDraft.byosSharing === sharing}
                              onClick={() => {
                                updateDraft({ byosSharing: sharing });
                              }}
                              className={`border px-2.5 py-1.5 font-mono text-xs transition-colors disabled:opacity-60 ${
                                activeDraft.byosSharing === sharing
                                  ? "border-zinc-500 bg-zinc-800 text-zinc-100"
                                  : "border-zinc-800 bg-zinc-900/40 text-zinc-400"
                              }`}
                            >
                              {sharing}
                            </button>
                          ),
                        )}
                      </div>
                    </div>

                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                      <div>
                        <label
                          htmlFor="settings-gateway-url"
                          className="block text-xs text-zinc-400"
                        >
                          Gateway URL
                        </label>
                        <input
                          id="settings-gateway-url"
                          type="url"
                          disabled={!team.currentMemberIsOwner}
                          value={activeDraft.gatewayBaseUrl}
                          onChange={(e) => {
                            updateDraft({ gatewayBaseUrl: e.target.value });
                          }}
                          placeholder="http://litellm:4000"
                          className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 disabled:opacity-60"
                        />
                        <p className="mt-1 text-[11px] text-zinc-500">
                          Leave blank for deployment default; custom URLs must be operator-allowlisted.
                        </p>
                      </div>
                      <div>
                        <label
                          htmlFor="settings-default-model"
                          className="block text-xs text-zinc-400"
                        >
                          Default model
                        </label>
                        <input
                          id="settings-default-model"
                          type="text"
                          disabled={!team.currentMemberIsOwner}
                          value={activeDraft.defaultModel}
                          onChange={(e) => {
                            updateDraft({ defaultModel: e.target.value });
                          }}
                          placeholder="claude-sonnet-4"
                          className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 disabled:opacity-60"
                        />
                      </div>
                      <div>
                        <label
                          htmlFor="settings-rpm-limit"
                          className="block text-xs text-zinc-400"
                        >
                          RPM limit
                        </label>
                        <input
                          id="settings-rpm-limit"
                          type="number"
                          min={0}
                          disabled={!team.currentMemberIsOwner}
                          value={activeDraft.rpmLimit}
                          onChange={(e) => {
                            updateDraft({ rpmLimit: e.target.value });
                          }}
                          className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-xs tabular-nums text-zinc-100 disabled:opacity-60"
                        />
                      </div>
                      <div>
                        <label
                          htmlFor="settings-budget-cents"
                          className="block text-xs text-zinc-400"
                        >
                          Monthly budget (cents)
                        </label>
                        <input
                          id="settings-budget-cents"
                          type="number"
                          min={0}
                          disabled={!team.currentMemberIsOwner}
                          value={activeDraft.monthlyBudgetCents}
                          onChange={(e) => {
                            updateDraft({ monthlyBudgetCents: e.target.value });
                          }}
                          className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-xs tabular-nums text-zinc-100 disabled:opacity-60"
                        />
                      </div>
                    </div>

                    {modelErr !== null && (
                      <p role="alert" className="text-xs text-red-400">
                        {modelErr}
                      </p>
                    )}
                    {modelMsg !== null && (
                      <p className="text-xs text-emerald-400">{modelMsg}</p>
                    )}

                    <div className="flex items-center justify-between gap-2 pt-1">
                      <button
                        type="button"
                        disabled={checkGatewayMutation.isPending}
                        onClick={() => {
                          checkGatewayMutation.mutate();
                        }}
                        className="inline-flex items-center gap-1.5 border border-zinc-800 px-2.5 py-1.5 text-xs text-zinc-200 hover:bg-zinc-900 disabled:opacity-50"
                      >
                        <RefreshIcon className="h-3.5 w-3.5" />
                        <span>Check gateway</span>
                      </button>

                      {team.currentMemberIsOwner && (
                        <button
                          type="submit"
                          disabled={saveModelAuthMutation.isPending}
                          className="border border-zinc-700 bg-zinc-100 px-3 py-1.5 text-xs font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                        >
                          {saveModelAuthMutation.isPending
                            ? "Saving..."
                            : "Save policy"}
                        </button>
                      )}
                    </div>
                  </form>

                  {activeProbe !== null && (
                    <div className="flex items-center gap-2 border border-zinc-800 bg-zinc-900/40 px-3 py-2 text-xs">
                      <span
                        className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                          activeProbe.ok ? "bg-emerald-400" : "bg-red-400"
                        }`}
                      />
                      <span className="font-mono text-zinc-200">
                        {activeProbe.ok
                          ? `${activeProbe.result?.status ?? "ok"} · ${activeProbe.result?.message ?? ""}`
                          : activeProbe.error}
                      </span>
                    </div>
                  )}

                  <section className="border-t border-zinc-800/80 pt-4">
                    <h3 className="text-xs font-medium text-zinc-300">
                      Workspace zero-secret enforcement
                    </h3>
                    <dl className="mt-2 space-y-1.5 text-xs">
                      <div className="flex justify-between">
                        <dt className="text-zinc-500">Credential mount</dt>
                        <dd className="font-mono text-zinc-200">
                          {modelAuthQuery.data.workspacePolicy.credentialMountPolicy}
                        </dd>
                      </div>
                      <div className="flex justify-between">
                        <dt className="text-zinc-500">Direct BYOS login</dt>
                        <dd className="font-mono text-zinc-200">
                          {String(
                            modelAuthQuery.data.workspacePolicy.directLoginAllowed,
                          )}
                        </dd>
                      </div>
                      <div className="flex justify-between">
                        <dt className="text-zinc-500">
                          Static token copy forbidden
                        </dt>
                        <dd className="font-mono text-zinc-200">
                          {String(
                            modelAuthQuery.data.workspacePolicy
                              .staticCredentialCopyForbidden,
                          )}
                        </dd>
                      </div>
                      <div className="flex justify-between">
                        <dt className="text-zinc-500">
                          Upstream secrets in container
                        </dt>
                        <dd className="font-mono text-zinc-200">
                          {String(
                            modelAuthQuery.data.workspacePolicy
                              .upstreamSecretsInWorkspace,
                          )}
                        </dd>
                      </div>
                    </dl>
                  </section>

                  {budgetQuery.data !== undefined &&
                    budgetQuery.data !== null &&
                    (budgetQuery.data.limitCents > 0 ||
                      budgetQuery.data.rpmLimit > 0) && (
                      <section className="border-t border-zinc-800/80 pt-4">
                        <div className="flex items-center justify-between">
                          <h3 className="text-xs font-medium text-zinc-300">
                            Monthly Spend &amp; RPM Quota
                          </h3>
                          {budgetQuery.data.limitCents > 0 && (
                            <BudgetRing
                              percentUsed={budgetQuery.data.percentUsed}
                              status={budgetQuery.data.status}
                              usedCents={budgetQuery.data.usedCents}
                              limitCents={budgetQuery.data.limitCents}
                              currentRpm={budgetQuery.data.currentRpm}
                              rpmLimit={budgetQuery.data.rpmLimit}
                            />
                          )}
                        </div>
                        <div className="mt-2 flex items-center justify-between font-mono text-[11px] tabular-nums text-zinc-400">
                          <span>
                            Spend: $
                            {(budgetQuery.data.usedCents / 100).toFixed(2)} / $
                            {(budgetQuery.data.limitCents / 100).toFixed(2)}
                          </span>
                          <span>
                            RPM: {String(budgetQuery.data.currentRpm)} /{" "}
                            {String(budgetQuery.data.rpmLimit)}
                          </span>
                        </div>
                      </section>
                    )}

                  {localLLMEnabled && (
                    <section className="space-y-3 border-t border-zinc-800/80 pt-4">
                      <div className="flex items-center justify-between">
                        <div>
                          <h3 className="text-xs font-medium text-zinc-200">
                            Local LLM Providers (F10.4)
                          </h3>
                          <p className="mt-0.5 text-[11px] text-zinc-500">
                            Ollama, vLLM, or OpenAI-compatible LAN endpoints with optional air-gapped fallback.
                          </p>
                        </div>
                      </div>

                      {llmErr !== null && (
                        <p role="alert" className="text-xs text-red-400">
                          {llmErr}
                        </p>
                      )}

                      {localLLMQuery.isPending ? (
                        <p className="text-xs text-zinc-500">
                          Loading local LLM endpoints...
                        </p>
                      ) : localLLMQuery.isError ? (
                        <p role="alert" className="text-xs text-red-400">
                          {extractApiErrorMessage(
                            localLLMQuery.error,
                            "Failed to load local LLM endpoints",
                          )}
                        </p>
                      ) : localLLMQuery.data.length === 0 ? (
                        <p className="border border-zinc-800/70 bg-zinc-900/20 px-3 py-2 text-xs text-zinc-500">
                          No local LLM endpoints configured yet.
                        </p>
                      ) : (
                        <ul className="divide-y divide-zinc-900 border border-zinc-800/80 bg-zinc-900/20">
                          {localLLMQuery.data.map((prov) => {
                            const activeLlmProbe =
                              llmProbe !== null &&
                              llmProbe.teamId === team.id &&
                              llmProbe.providerId === prov.id
                                ? llmProbe
                                : null;
                            return (
                              <li
                                key={prov.id}
                                className="space-y-2 px-3 py-2.5 text-xs"
                              >
                                <div className="flex items-center justify-between gap-2">
                                  <div className="flex min-w-0 items-center gap-2">
                                    <span
                                      className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                                        prov.lastHealthStatus === "ok"
                                          ? "bg-emerald-400"
                                          : prov.lastHealthStatus ===
                                              "unavailable"
                                            ? "bg-red-400"
                                            : "bg-zinc-500"
                                      }`}
                                    />
                                    <span className="truncate font-medium text-zinc-100">
                                      {prov.name}
                                    </span>
                                    <span className="border border-zinc-800 bg-zinc-950 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
                                      {prov.providerType}
                                    </span>
                                    {prov.airGappedFallback && (
                                      <span className="border border-amber-800/70 bg-amber-950/30 px-1.5 py-0.5 font-mono text-[10px] text-amber-300">
                                        air-gapped fallback
                                      </span>
                                    )}
                                  </div>

                                  <div className="flex items-center gap-1.5">
                                    <button
                                      type="button"
                                      aria-label={`Test ${prov.name}`}
                                      disabled={checkLocalLLMMutation.isPending}
                                      onClick={() => {
                                        checkLocalLLMMutation.mutate(prov.id);
                                      }}
                                      className="border border-zinc-800 px-2 py-0.5 font-mono text-[11px] text-zinc-300 hover:bg-zinc-900"
                                    >
                                      Test
                                    </button>
                                    {team.currentMemberIsOwner && (
                                      <>
                                        <button
                                          type="button"
                                          aria-label={`Toggle ${prov.name}`}
                                          onClick={() => {
                                            toggleLocalLLMMutation.mutate({
                                              provider: prov,
                                              enabled: !prov.enabled,
                                            });
                                          }}
                                          className={`border px-2 py-0.5 font-mono text-[11px] ${
                                            prov.enabled
                                              ? "border-emerald-700/70 bg-emerald-950/40 text-emerald-300"
                                              : "border-zinc-800 bg-zinc-900 text-zinc-400"
                                          }`}
                                        >
                                          {prov.enabled ? "on" : "off"}
                                        </button>
                                        <button
                                          type="button"
                                          aria-label={`Delete ${prov.name}`}
                                          onClick={() => {
                                            deleteLocalLLMMutation.mutate(
                                              prov.id,
                                            );
                                          }}
                                          className="flex h-6 w-6 items-center justify-center text-zinc-500 hover:text-red-300"
                                        >
                                          <TrashIcon className="h-3.5 w-3.5" />
                                        </button>
                                      </>
                                    )}
                                  </div>
                                </div>

                                <div className="truncate font-mono text-[11px] text-zinc-400">
                                  {prov.baseUrl}
                                  {prov.modelIds.length > 0
                                    ? ` · ${prov.modelIds.join(", ")}`
                                    : ""}
                                </div>

                                {activeLlmProbe !== null && (
                                  <div
                                    className={`font-mono text-[11px] ${
                                      activeLlmProbe.ok
                                        ? "text-emerald-300"
                                        : "text-red-400"
                                    }`}
                                  >
                                    {activeLlmProbe.ok
                                      ? `ok · ${String(activeLlmProbe.result?.discoveredModels.length ?? 0)} models discovered`
                                      : activeLlmProbe.error}
                                  </div>
                                )}
                              </li>
                            );
                          })}
                        </ul>
                      )}

                      {team.currentMemberIsOwner && (
                        <form
                          className="space-y-2 border border-zinc-800/80 bg-zinc-900/20 p-3 text-xs"
                          onSubmit={(e) => {
                            e.preventDefault();
                            createLocalLLMMutation.mutate();
                          }}
                        >
                          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                            <input
                              type="text"
                              required
                              aria-label="Local LLM name"
                              value={llmName}
                              onChange={(e) => {
                                setLlmName(e.target.value);
                              }}
                              placeholder="Lab Ollama"
                              className="border border-zinc-800 bg-zinc-950 px-2 py-1 text-zinc-100 placeholder:text-zinc-600"
                            />
                            <select
                              aria-label="Local LLM provider type"
                              value={llmType}
                              onChange={(e) => {
                                setLlmType(
                                  e.target.value as LocalLLMProviderType,
                                );
                              }}
                              className="border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100"
                            >
                              <option value="ollama">ollama</option>
                              <option value="vllm">vllm</option>
                              <option value="openai_compatible">
                                openai_compatible
                              </option>
                            </select>
                          </div>
                          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                            <input
                              type="url"
                              required
                              aria-label="Local LLM base URL"
                              value={llmBaseUrl}
                              onChange={(e) => {
                                setLlmBaseUrl(e.target.value);
                              }}
                              placeholder="http://192.168.1.50:11434"
                              className="border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100 placeholder:text-zinc-600"
                            />
                            <input
                              type="password"
                              aria-label="Local LLM API key"
                              value={llmApiKey}
                              onChange={(e) => {
                                setLlmApiKey(e.target.value);
                              }}
                              placeholder="Optional API key (sealed)"
                              className="border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100 placeholder:text-zinc-600"
                            />
                          </div>
                          <div className="flex items-center justify-between gap-2">
                            <label className="flex items-center gap-2 text-zinc-300">
                              <input
                                type="checkbox"
                                checked={llmAirGapped}
                                onChange={(e) => {
                                  setLlmAirGapped(e.target.checked);
                                }}
                              />
                              <span>Use as air-gapped fallback</span>
                            </label>
                            <button
                              type="submit"
                              disabled={createLocalLLMMutation.isPending}
                              className="inline-flex items-center gap-1 border border-zinc-700 bg-zinc-100 px-2.5 py-1 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                            >
                              <PlusIcon className="h-3 w-3" />
                              <span>Add Local LLM</span>
                            </button>
                          </div>
                        </form>
                      )}
                    </section>
                  )}
                </>
              )}
            </div>
          )}

          {effectiveTab === "blueprints" && (
            <div className="space-y-5">
              <div className="flex items-center justify-between border-b border-zinc-800/70 pb-2">
                <div>
                  <h3 className="text-[13px] font-medium text-zinc-100">
                    Workspace Blueprints (F1.2)
                  </h3>
                  <p className="mt-0.5 text-[11px] text-zinc-500">
                    Standardize language stacks, AI tools, ports, cache paths, and sleep limits.
                  </p>
                </div>
                <span className="font-mono text-xs text-zinc-500">
                  {String(blueprintsQuery.data?.length ?? 0)}
                </span>
              </div>

              {bpErr !== null && (
                <p role="alert" className="text-xs text-red-400">
                  {bpErr}
                </p>
              )}

              {blueprintsQuery.isPending ? (
                <p className="text-xs text-zinc-400">Loading blueprints...</p>
              ) : blueprintsQuery.isError ? (
                <p role="alert" className="text-xs text-red-400">
                  {extractApiErrorMessage(
                    blueprintsQuery.error,
                    "Failed to load blueprints",
                  )}
                </p>
              ) : blueprintsQuery.data.length === 0 ? (
                <p className="border border-zinc-800/70 bg-zinc-900/20 px-3 py-2.5 text-xs text-zinc-500">
                  No workspace blueprints created yet.
                </p>
              ) : (
                <ul className="divide-y divide-zinc-900 border border-zinc-800/80 bg-zinc-900/20">
                  {blueprintsQuery.data.map((bp) => (
                    <li key={bp.id} className="space-y-1.5 px-3 py-2.5 text-xs">
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex min-w-0 items-center gap-2">
                          <span className="text-zinc-300">
                            {renderPresetIcon(bp.rolePreset)}
                          </span>
                          <span className="truncate font-medium text-zinc-100">
                            {bp.name}
                          </span>
                          <span className="border border-zinc-800 bg-zinc-950 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
                            {bp.rolePreset}
                          </span>
                          {bp.sourceSnapshotId !== undefined && (
                            <span className="border border-emerald-800/60 bg-emerald-950/30 px-1.5 py-0.5 font-mono text-[10px] text-emerald-300">
                              from snapshot
                            </span>
                          )}
                        </div>
                        <button
                          type="button"
                          aria-label={`Delete blueprint ${bp.name}`}
                          onClick={() => {
                            deleteBlueprintMutation.mutate(bp.id);
                          }}
                          className="flex h-6 w-6 items-center justify-center text-zinc-500 hover:text-red-300"
                        >
                          <TrashIcon className="h-3.5 w-3.5" />
                        </button>
                      </div>
                      <div className="flex flex-wrap gap-2 font-mono text-[11px] text-zinc-400 tabular-nums">
                        <span>
                          {String(bp.cpuMillicores)}m · {String(bp.memoryMb)}MB ·{" "}
                          {String(bp.idleTimeoutMinutes)}m idle
                        </span>
                        {bp.languageStacks.length > 0 && (
                          <span>stacks: {bp.languageStacks.join(", ")}</span>
                        )}
                        {bp.exposedPorts.length > 0 && (
                          <span>ports: {bp.exposedPorts.join(", ")}</span>
                        )}
                      </div>
                    </li>
                  ))}
                </ul>
              )}

              <form
                className="space-y-3 border border-zinc-800/80 bg-zinc-900/20 p-3 text-xs"
                onSubmit={(e) => {
                  e.preventDefault();
                  createBlueprintMutation.mutate();
                }}
              >
                <div>
                  <label
                    htmlFor="bp-name"
                    className="block text-zinc-400"
                  >
                    Blueprint name
                  </label>
                  <input
                    id="bp-name"
                    required
                    value={bpName}
                    onChange={(e) => {
                      setBpName(e.target.value);
                    }}
                    placeholder="Go + TS Backend"
                    className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-zinc-100 placeholder:text-zinc-600"
                  />
                </div>

                <div>
                  <span className="block text-zinc-400">Role preset</span>
                  <div className="mt-1 grid grid-cols-4 gap-1.5">
                    {ROLE_PRESET_OPTIONS.map((opt) => (
                      <button
                        key={opt.id}
                        type="button"
                        aria-pressed={bpRolePreset === opt.id}
                        onClick={() => {
                          setBpRolePreset(opt.id);
                        }}
                        className={`flex items-center justify-center gap-1.5 border px-2 py-1.5 font-mono ${
                          bpRolePreset === opt.id
                            ? "border-zinc-500 bg-zinc-800 text-zinc-100"
                            : "border-zinc-800 bg-zinc-950 text-zinc-400 hover:text-zinc-200"
                        }`}
                      >
                        {renderPresetIcon(opt.id)}
                        <span>{opt.label}</span>
                      </button>
                    ))}
                  </div>
                </div>

                <div>
                  <span className="block text-zinc-400">Language stacks</span>
                  <div className="mt-1 flex flex-wrap gap-1.5">
                    {STACK_OPTIONS.map((stack) => {
                      const active = bpStacks.includes(stack);
                      return (
                        <button
                          key={stack}
                          type="button"
                          aria-pressed={active}
                          onClick={() => {
                            setBpStacks((prev) =>
                              prev.includes(stack)
                                ? prev.filter((s) => s !== stack)
                                : [...prev, stack],
                            );
                          }}
                          className={`border px-2 py-1 font-mono ${
                            active
                              ? "border-zinc-500 bg-zinc-800 text-zinc-100"
                              : "border-zinc-800 bg-zinc-950 text-zinc-500 hover:text-zinc-300"
                          }`}
                        >
                          {stack}
                        </button>
                      );
                    })}
                  </div>
                </div>

                <div>
                  <span className="block text-zinc-400">AI tools</span>
                  <div className="mt-1 grid grid-cols-2 gap-1.5">
                    {(
                      [
                        { key: "t3Code", label: "T3 Code" },
                        { key: "skillshare", label: "skillshare" },
                        { key: "claudeCode", label: "Claude Code" },
                        { key: "codex", label: "Codex" },
                      ] as const
                    ).map((tool) => (
                      <label
                        key={tool.key}
                        className="flex items-center gap-2 border border-zinc-800/80 bg-zinc-950 px-2 py-1 text-zinc-300"
                      >
                        <input
                          type="checkbox"
                          checked={bpTools[tool.key]}
                          onChange={(e) => {
                            const checked = e.target.checked;
                            setBpTools((prev) => ({
                              ...prev,
                              [tool.key]: checked,
                            }));
                          }}
                        />
                        <span>{tool.label}</span>
                      </label>
                    ))}
                  </div>
                </div>

                <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                  <div>
                    <label htmlFor="bp-ports" className="block text-zinc-400">
                      Exposed ports
                    </label>
                    <input
                      id="bp-ports"
                      value={bpPorts}
                      onChange={(e) => {
                        setBpPorts(e.target.value);
                      }}
                      placeholder="8080, 5173"
                      className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100"
                    />
                  </div>
                  <div>
                    <label htmlFor="bp-caches" className="block text-zinc-400">
                      Shared cache paths
                    </label>
                    <input
                      id="bp-caches"
                      value={bpCaches}
                      onChange={(e) => {
                        setBpCaches(e.target.value);
                      }}
                      placeholder="/home/coder/.cache/go-build"
                      className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100"
                    />
                  </div>
                </div>

                <div className="space-y-2 border-t border-zinc-800/80 pt-2">
                  <div className="flex items-center justify-between">
                    <label htmlFor="bp-cpu" className="text-zinc-400">
                      CPU quota
                    </label>
                    <span className="font-mono tabular-nums text-zinc-200">
                      {String(bpCpu)}m
                    </span>
                  </div>
                  <input
                    id="bp-cpu"
                    type="range"
                    min={500}
                    max={8000}
                    step={500}
                    value={bpCpu}
                    onChange={(e) => {
                      setBpCpu(Number.parseInt(e.target.value, 10));
                    }}
                    className="w-full"
                  />

                  <div className="flex items-center justify-between">
                    <label htmlFor="bp-ram" className="text-zinc-400">
                      Memory cap
                    </label>
                    <span className="font-mono tabular-nums text-zinc-200">
                      {String(bpRam)} MB
                    </span>
                  </div>
                  <input
                    id="bp-ram"
                    type="range"
                    min={512}
                    max={8192}
                    step={512}
                    value={bpRam}
                    onChange={(e) => {
                      setBpRam(Number.parseInt(e.target.value, 10));
                    }}
                    className="w-full"
                  />

                  <div className="flex items-center justify-between">
                    <label htmlFor="bp-idle" className="text-zinc-400">
                      Idle auto-sleep
                    </label>
                    <span className="font-mono tabular-nums text-zinc-200">
                      {String(bpIdle)} min
                    </span>
                  </div>
                  <input
                    id="bp-idle"
                    type="range"
                    min={5}
                    max={240}
                    step={5}
                    value={bpIdle}
                    onChange={(e) => {
                      setBpIdle(Number.parseInt(e.target.value, 10));
                    }}
                    className="w-full"
                  />
                </div>

                <div className="flex justify-end">
                  <button
                    type="submit"
                    disabled={createBlueprintMutation.isPending}
                    className="inline-flex items-center gap-1 border border-zinc-700 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                  >
                    <PlusIcon className="h-3.5 w-3.5" />
                    <span>
                      {createBlueprintMutation.isPending
                        ? "Saving..."
                        : "Create Blueprint"}
                    </span>
                  </button>
                </div>
              </form>
            </div>
          )}

          {effectiveTab === "skillshare" && (
            <SkillshareSettingsTab teamId={team.id} />
          )}

          {effectiveTab === "members" && (
            <div className="space-y-6">
              <section>
                <div className="flex items-center justify-between border-b border-zinc-800/70 pb-2">
                  <h3 className="text-[13px] font-medium text-zinc-100">
                    Members
                  </h3>
                  <span className="font-mono text-xs text-zinc-500">
                    {String(membersQuery.data?.length ?? 0)}
                  </span>
                </div>

                {membersQuery.isPending ? (
                  <p className="py-3 text-xs text-zinc-400">
                    Loading team members...
                  </p>
                ) : membersQuery.isError ? (
                  <p role="alert" className="py-3 text-xs text-red-400">
                    {extractApiErrorMessage(
                      membersQuery.error,
                      "Failed to load team members",
                    )}
                  </p>
                ) : (
                  <ul className="divide-y divide-zinc-900">
                    {membersQuery.data.map((m) => (
                      <li
                        key={m.id}
                        className="flex items-center justify-between py-2.5 text-[13px]"
                      >
                        <div className="min-w-0">
                          <div className="flex items-center gap-1.5 truncate font-medium text-zinc-200">
                            {teamBotsEnabled && m.memberType === "bot" && (
                              <BotIcon className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
                            )}
                            <span className="truncate">{m.displayName}</span>
                          </div>
                          <div className="truncate text-xs text-zinc-500">
                            {m.memberType}
                            {m.email !== "" ? ` · ${m.email}` : ""}
                          </div>
                        </div>
                        {m.isOwner && (
                          <span className="border border-zinc-700 bg-zinc-900 px-2 py-0.5 font-mono text-xs text-zinc-200">
                            Owner
                          </span>
                        )}
                      </li>
                    ))}
                  </ul>
                )}
              </section>

              {teamBotsEnabled && (
                <TeamBotsSection
                  teamId={team.id}
                  isOwner={team.currentMemberIsOwner}
                  canManage={canManageBots}
                />
              )}

              <section>
                <div className="border-b border-zinc-800/70 pb-2">
                  <h3 className="text-[13px] font-medium text-zinc-100">
                    Invite codes
                  </h3>
                </div>

                <form
                  className="mt-3 flex items-end gap-2"
                  onSubmit={(e) => {
                    e.preventDefault();
                    createInviteMutation.mutate();
                  }}
                >
                  <div className="w-24">
                    <label
                      htmlFor="invite-max-uses"
                      className="block text-xs text-zinc-400"
                    >
                      Max uses
                    </label>
                    <input
                      id="invite-max-uses"
                      type="number"
                      min={1}
                      max={100}
                      value={inviteMaxUses}
                      onChange={(e) => {
                        setInviteMaxUses(e.target.value);
                      }}
                      className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-xs tabular-nums text-zinc-100"
                    />
                  </div>
                  <div className="w-24">
                    <label
                      htmlFor="invite-hours"
                      className="block text-xs text-zinc-400"
                    >
                      Hours
                    </label>
                    <input
                      id="invite-hours"
                      type="number"
                      min={1}
                      max={720}
                      value={inviteHours}
                      onChange={(e) => {
                        setInviteHours(e.target.value);
                      }}
                      className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-xs tabular-nums text-zinc-100"
                    />
                  </div>
                  <button
                    type="submit"
                    disabled={createInviteMutation.isPending}
                    className="border border-zinc-700 bg-zinc-100 px-3 py-1.5 text-xs font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                  >
                    Generate invite
                  </button>
                </form>

                {inviteErr !== null && (
                  <p role="alert" className="mt-2 text-xs text-red-400">
                    {inviteErr}
                  </p>
                )}

                {invitesQuery.isPending ? (
                  <p className="py-3 text-xs text-zinc-400">
                    Loading invite codes...
                  </p>
                ) : invitesQuery.isError ? (
                  <p role="alert" className="py-3 text-xs text-red-400">
                    {extractApiErrorMessage(
                      invitesQuery.error,
                      "Failed to load team invites",
                    )}
                  </p>
                ) : (
                  <ul className="mt-3 divide-y divide-zinc-900">
                    {invitesQuery.data.map((inv) => {
                      const status = getInviteStatus(inv);
                      return (
                        <li
                          key={inv.id}
                          className="flex items-center justify-between py-2.5 text-xs"
                        >
                          <div>
                            <div className="font-mono text-zinc-100">
                              {inv.code}
                            </div>
                            <div className="mt-0.5 font-mono text-zinc-500 tabular-nums">
                              {String(inv.useCount)}/{String(inv.maxUses)} used
                              {" · "}
                              {status}
                            </div>
                          </div>
                          <div className="flex items-center gap-1.5">
                            <button
                              type="button"
                              aria-label={`Copy invite ${inv.code}`}
                              onClick={() => {
                                void handleCopyInvite(inv.id, inv.code);
                              }}
                              className="border border-zinc-800 p-1.5 text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100"
                            >
                              {copiedInviteId === inv.id ? (
                                <CheckIcon className="h-3.5 w-3.5 text-emerald-400" />
                              ) : (
                                <CopyIcon className="h-3.5 w-3.5" />
                              )}
                            </button>
                            {team.currentMemberIsOwner && status === "active" && (
                              <button
                                type="button"
                                aria-label={`Revoke invite ${inv.code}`}
                                onClick={() => {
                                  revokeInviteMutation.mutate(inv.id);
                                }}
                                className="border border-zinc-800 p-1.5 text-zinc-400 hover:border-red-900 hover:text-red-300"
                              >
                                <TrashIcon className="h-3.5 w-3.5" />
                              </button>
                            )}
                          </div>
                        </li>
                      );
                    })}
                  </ul>
                )}
              </section>
            </div>
          )}

          {statusSlot !== undefined && (
            <div className="mt-6 border-t border-zinc-800/80 pt-4">
              {statusSlot}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
