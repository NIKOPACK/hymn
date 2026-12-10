import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import {
  hasCapability,
  type AclEntry,
  type AclLandingView,
  type AclNodeKind,
  type AclPermission,
  type AclSubjectType,
  type EffectivePermission,
  type ManagedResource,
  type PermissionNode,
  type Team,
  type TeamRole,
} from "../../api/types.ts";
import { useCloseFeatureModals } from "../../shared/hooks/useCloseFeatureModals.ts";
import {
  BanIcon,
  BotIcon,
  BoxIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  CloseIcon,
  CopyIcon,
  CrownIcon,
  DatabaseIcon,
  EyeIcon,
  FolderIcon,
  GlobeIcon,
  LockIcon,
  NetworkIcon,
  PencilIcon,
  PlusIcon,
  RotateCcwIcon,
  ServerIcon,
  ShieldIcon,
  TerminalIcon,
  TrashIcon,
  TreeIcon,
  UsersIcon,
} from "../../shared/ui/Icons.tsx";
import {
  RegisterResourceModal,
  type RegisterResourcePayload,
} from "./RegisterResourceModal.tsx";
import { ResourceProxyDrawer } from "./ResourceProxyDrawer.tsx";
import { ResourceTopologyCanvas } from "./ResourceTopologyCanvas.tsx";
import { RoleDeleteModal } from "./RoleDeleteModal.tsx";
import {
  buildVisibleTreeRows,
  formatSourceSummary,
  PERMISSION_OPTIONS,
  resolveRoleNodePermission,
} from "./aclPermissions.ts";

interface AccessResourceMapViewProps {
  team: Team;
}

type AccessMode = "tree" | "topology";
type SubjectTab = "roles" | "members";

function PermissionGlyph({
  permission,
  className,
}: {
  permission: AclPermission;
  className: string;
}) {
  switch (permission) {
    case "deny":
      return <BanIcon className={className} />;
    case "read":
      return <EyeIcon className={className} />;
    case "use":
      return <PencilIcon className={className} />;
    case "approve":
      return <LockIcon className={className} />;
    case "manage":
      return <CrownIcon className={className} />;
  }
}

export function AccessResourceMapView({ team }: AccessResourceMapViewProps) {
  const queryClient = useQueryClient();
  const [mode, setMode] = useState<AccessMode>("tree");
  const [subjectTab, setSubjectTab] = useState<SubjectTab>("roles");
  const [selectedRoleId, setSelectedRoleId] = useState<string | null>(null);
  const [selectedMemberId, setSelectedMemberId] = useState<string | null>(null);
  const [focusedNodeId, setFocusedNodeId] = useState<string | null>(null);
  const [collapsedNodeIds, setCollapsedNodeIds] = useState<Set<string>>(
    () => new Set(),
  );
  const [actionError, setActionError] = useState<string | null>(null);

  // Create Role modal
  const [createRoleOpen, setCreateRoleOpen] = useState(false);
  const [newRoleName, setNewRoleName] = useState("");
  const [newRoleLanding, setNewRoleLanding] = useState<AclLandingView>("desk");

  // Edit Role modal
  const [editingRole, setEditingRole] = useState<TeamRole | null>(null);
  const [editRoleName, setEditRoleName] = useState("");
  const [editRoleLanding, setEditRoleLanding] =
    useState<AclLandingView>("desk");

  // Clone Role modal
  const [cloningRole, setCloningRole] = useState<TeamRole | null>(null);
  const [cloneRoleName, setCloneRoleName] = useState("");

  // Delete Role migration modal
  const [deletingRole, setDeletingRole] = useState<TeamRole | null>(null);
  const [deleteRoleErr, setDeleteRoleErr] = useState<string | null>(null);

  // Create Resource Folder modal
  const [createFolderOpen, setCreateFolderOpen] = useState(false);
  const [folderParentPath, setFolderParentPath] = useState("/team/resources");
  const [folderSlug, setFolderSlug] = useState("");
  const [folderName, setFolderName] = useState("");
  const [folderKind, setFolderKind] = useState<Exclude<AclNodeKind, "root">>(
    "folder",
  );

  // Register Managed Resource modal & Proxy Console Drawer
  const [registerResourceOpen, setRegisterResourceOpen] = useState(false);
  const [registerResourceError, setRegisterResourceError] = useState<
    string | null
  >(null);
  const [drawerState, setDrawerState] = useState<{
    open: boolean;
    resource: ManagedResource | null;
  }>({ open: false, resource: null });

  useCloseFeatureModals(() => {
    setCreateRoleOpen(false);
    setEditingRole(null);
    setCloningRole(null);
    setDeletingRole(null);
    setCreateFolderOpen(false);
    setRegisterResourceOpen(false);
    setDrawerState({ open: false, resource: null });
  });

  const resourcesQuery = useQuery({
    queryKey: ["managed-resources", team.id],
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/resources", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        return [] as ManagedResource[];
      }
      return res.data.items;
    },
  });

  const modelAuthEnabled = hasCapability(team, "model_auth_core");
  const teamBotsEnabled = hasCapability(team, "team_bots");
  const budgetQuery = useQuery({
    queryKey: ["team-model-budget", team.id],
    enabled: modelAuthEnabled,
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

  const overviewQuery = useQuery({
    queryKey: ["acl-overview", team.id],
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/acl/overview", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load ACL overview"),
        );
      }
      return res.data;
    },
  });

  const overview = overviewQuery.data;

  const activeRole: TeamRole | undefined = useMemo(() => {
    if (overview === undefined || overview.roles.length === 0) {
      return undefined;
    }
    if (selectedRoleId !== null) {
      const match = overview.roles.find((r) => r.id === selectedRoleId);
      if (match !== undefined) {
        return match;
      }
    }
    return overview.roles[0];
  }, [overview, selectedRoleId]);

  const activeMember = useMemo(() => {
    if (overview === undefined || overview.members.length === 0) {
      return undefined;
    }
    if (selectedMemberId !== null) {
      const match = overview.members.find((m) => m.id === selectedMemberId);
      if (match !== undefined) {
        return match;
      }
    }
    return overview.members[0];
  }, [overview, selectedMemberId]);

  const memberEffectiveQuery = useQuery({
    queryKey: ["acl-effective", team.id, activeMember?.id ?? ""],
    enabled:
      overview !== undefined &&
      subjectTab === "members" &&
      activeMember !== undefined,
    queryFn: async () => {
      if (activeMember === undefined) {
        return null;
      }
      const res = await apiClient.GET("/api/v1/teams/{teamId}/acl/effective", {
        params: {
          path: { teamId: team.id },
          query: { memberId: activeMember.id },
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(
            res.error,
            "Failed to explain effective permissions",
          ),
        );
      }
      return res.data;
    },
  });

  const invalidateACL = () => {
    void queryClient.invalidateQueries({ queryKey: ["acl-overview", team.id] });
    void queryClient.invalidateQueries({ queryKey: ["acl-effective", team.id] });
    void queryClient.invalidateQueries({ queryKey: ["team-members", team.id] });
    void queryClient.invalidateQueries({
      queryKey: ["managed-resources", team.id],
    });
  };

  const upsertEntryMutation = useMutation({
    mutationFn: async (vars: {
      nodeId: string;
      subjectType: AclSubjectType;
      roleId?: string;
      memberId?: string;
      permission: AclPermission;
    }) => {
      const res = await apiClient.PUT("/api/v1/teams/{teamId}/acl/entries", {
        params: { path: { teamId: team.id } },
        body: {
          nodeId: vars.nodeId,
          subjectType: vars.subjectType,
          ...(vars.roleId !== undefined ? { roleId: vars.roleId } : {}),
          ...(vars.memberId !== undefined ? { memberId: vars.memberId } : {}),
          permission: vars.permission,
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to update ACL entry"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setActionError(null);
      invalidateACL();
    },
    onError: (err) => {
      setActionError(extractApiErrorMessage(err, "Failed to update ACL entry"));
    },
  });

  const deleteEntryMutation = useMutation({
    mutationFn: async (vars: {
      nodeId: string;
      subjectType: AclSubjectType;
      roleId?: string;
      memberId?: string;
    }) => {
      const res = await apiClient.DELETE("/api/v1/teams/{teamId}/acl/entries", {
        params: {
          path: { teamId: team.id },
          query: {
            nodeId: vars.nodeId,
            subjectType: vars.subjectType,
            ...(vars.roleId !== undefined ? { roleId: vars.roleId } : {}),
            ...(vars.memberId !== undefined ? { memberId: vars.memberId } : {}),
          },
        },
      });
      if (!res.response.ok) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to restore inheritance"),
        );
      }
    },
    onSuccess: () => {
      setActionError(null);
      invalidateACL();
    },
    onError: (err) => {
      setActionError(
        extractApiErrorMessage(err, "Failed to restore inheritance"),
      );
    },
  });

  const createRoleMutation = useMutation({
    mutationFn: async () => {
      const res = await apiClient.POST("/api/v1/teams/{teamId}/acl/roles", {
        params: { path: { teamId: team.id } },
        body: {
          name: newRoleName.trim(),
          defaultLandingView: newRoleLanding,
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to create role"),
        );
      }
      return res.data;
    },
    onSuccess: (created) => {
      setActionError(null);
      setCreateRoleOpen(false);
      setNewRoleName("");
      setNewRoleLanding("desk");
      setSelectedRoleId(created.id);
      invalidateACL();
    },
    onError: (err) => {
      setActionError(extractApiErrorMessage(err, "Failed to create role"));
    },
  });

  const updateRoleMutation = useMutation({
    mutationFn: async () => {
      if (editingRole === null) {
        throw new Error("No role selected");
      }
      const res = await apiClient.PATCH(
        "/api/v1/teams/{teamId}/acl/roles/{roleId}",
        {
          params: { path: { teamId: team.id, roleId: editingRole.id } },
          body: {
            name: editRoleName.trim(),
            defaultLandingView: editRoleLanding,
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to update role"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setActionError(null);
      setEditingRole(null);
      invalidateACL();
    },
    onError: (err) => {
      setActionError(extractApiErrorMessage(err, "Failed to update role"));
    },
  });

  const cloneRoleMutation = useMutation({
    mutationFn: async () => {
      if (cloningRole === null) {
        throw new Error("No source role selected");
      }
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/acl/roles/{roleId}/clone",
        {
          params: { path: { teamId: team.id, roleId: cloningRole.id } },
          body: { name: cloneRoleName.trim() },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to clone role"),
        );
      }
      return res.data;
    },
    onSuccess: (created) => {
      setActionError(null);
      setCloningRole(null);
      setCloneRoleName("");
      setSelectedRoleId(created.id);
      invalidateACL();
    },
    onError: (err) => {
      setActionError(extractApiErrorMessage(err, "Failed to clone role"));
    },
  });

  const deleteRoleMutation = useMutation({
    mutationFn: async (vars: {
      roleId: string;
      migrateToRoleId?: string;
      stripRole?: boolean;
    }) => {
      const res = await apiClient.DELETE(
        "/api/v1/teams/{teamId}/acl/roles/{roleId}",
        {
          params: { path: { teamId: team.id, roleId: vars.roleId } },
          ...(vars.migrateToRoleId !== undefined || vars.stripRole !== undefined
            ? {
                body: {
                  ...(vars.migrateToRoleId !== undefined
                    ? { migrateToRoleId: vars.migrateToRoleId }
                    : {}),
                  ...(vars.stripRole !== undefined
                    ? { stripRole: vars.stripRole }
                    : {}),
                },
              }
            : {}),
        },
      );
      if (!res.response.ok) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to delete role"),
        );
      }
    },
    onSuccess: () => {
      setActionError(null);
      setDeleteRoleErr(null);
      setDeletingRole(null);
      setSelectedRoleId(null);
      invalidateACL();
    },
    onError: (err) => {
      const msg = extractApiErrorMessage(err, "Failed to delete role");
      setDeleteRoleErr(msg);
      setActionError(msg);
    },
  });

  const setMemberRolesMutation = useMutation({
    mutationFn: async (vars: { memberId: string; roleIds: string[] }) => {
      const res = await apiClient.PUT(
        "/api/v1/teams/{teamId}/acl/members/{memberId}/roles",
        {
          params: { path: { teamId: team.id, memberId: vars.memberId } },
          body: { roleIds: vars.roleIds },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to update member roles"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setActionError(null);
      invalidateACL();
    },
    onError: (err) => {
      setActionError(
        extractApiErrorMessage(err, "Failed to update member roles"),
      );
    },
  });

  const updateOwnerMutation = useMutation({
    mutationFn: async (vars: { memberId: string; isOwner: boolean }) => {
      const res = await apiClient.PATCH(
        "/api/v1/teams/{teamId}/members/{memberId}/owner",
        {
          params: { path: { teamId: team.id, memberId: vars.memberId } },
          body: { isOwner: vars.isOwner },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to update owner status"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setActionError(null);
      invalidateACL();
      void queryClient.invalidateQueries({ queryKey: ["auth-me"] });
    },
    onError: (err) => {
      setActionError(
        extractApiErrorMessage(err, "Failed to update owner status"),
      );
    },
  });

  const createNodeMutation = useMutation({
    mutationFn: async () => {
      const cleanSeg = folderSlug
        .trim()
        .toLowerCase()
        .replace(/[^a-z0-9_-]+/g, "-")
        .replace(/^-+|-+$/g, "");
      const fullPath = `${folderParentPath}/${cleanSeg}`;
      const res = await apiClient.POST("/api/v1/teams/{teamId}/acl/nodes", {
        params: { path: { teamId: team.id } },
        body: {
          path: fullPath,
          name: folderName.trim(),
          nodeKind: folderKind,
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to create resource folder"),
        );
      }
      return res.data;
    },
    onSuccess: (created) => {
      setActionError(null);
      setCreateFolderOpen(false);
      setFolderSlug("");
      setFolderName("");
      setFocusedNodeId(created.id);
      invalidateACL();
    },
    onError: (err) => {
      setActionError(
        extractApiErrorMessage(err, "Failed to create resource folder"),
      );
    },
  });

  const deleteNodeMutation = useMutation({
    mutationFn: async (nodeId: string) => {
      const res = await apiClient.DELETE(
        "/api/v1/teams/{teamId}/acl/nodes/{nodeId}",
        {
          params: { path: { teamId: team.id, nodeId } },
        },
      );
      if (!res.response.ok) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to delete node"),
        );
      }
    },
    onSuccess: () => {
      setActionError(null);
      invalidateACL();
    },
    onError: (err) => {
      setActionError(extractApiErrorMessage(err, "Failed to delete node"));
    },
  });

  const createResourceMutation = useMutation({
    mutationFn: async (payload: RegisterResourcePayload) => {
      const res = await apiClient.POST("/api/v1/teams/{teamId}/resources", {
        params: { path: { teamId: team.id } },
        body: payload,
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to register resource"),
        );
      }
      return res.data;
    },
    onSuccess: (created) => {
      setRegisterResourceError(null);
      setRegisterResourceOpen(false);
      void queryClient.invalidateQueries({
        queryKey: ["managed-resources", team.id],
      });
      invalidateACL();
      setDrawerState({ open: true, resource: created });
    },
    onError: (err) => {
      setRegisterResourceError(
        extractApiErrorMessage(err, "Failed to register resource"),
      );
    },
  });

  const deleteResourceMutation = useMutation({
    mutationFn: async (resourceId: string) => {
      const res = await apiClient.DELETE(
        "/api/v1/teams/{teamId}/resources/{resourceId}",
        {
          params: { path: { teamId: team.id, resourceId } },
        },
      );
      if (!res.response.ok) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to delete resource"),
        );
      }
    },
    onSuccess: () => {
      setActionError(null);
      setDrawerState({ open: false, resource: null });
      void queryClient.invalidateQueries({
        queryKey: ["managed-resources", team.id],
      });
      invalidateACL();
    },
    onError: (err) => {
      setActionError(
        extractApiErrorMessage(err, "Failed to delete resource"),
      );
    },
  });

  const managedResources = useMemo(
    () => resourcesQuery.data ?? [],
    [resourcesQuery.data],
  );

  const resourceByNodePath = useMemo(() => {
    const map = new Map<string, ManagedResource>();
    for (const r of managedResources) {
      map.set(r.permissionNodePath, r);
    }
    return map;
  }, [managedResources]);

  const nodesById = useMemo(
    () => new Map((overview?.nodes ?? []).map((n) => [n.id, n])),
    [overview],
  );

  const visibleRows = useMemo(
    () => buildVisibleTreeRows(overview?.nodes ?? [], collapsedNodeIds),
    [collapsedNodeIds, overview],
  );

  const resourceFolderParents = useMemo(
    () =>
      (overview?.nodes ?? []).filter(
        (n) =>
          (n.path === "/team/resources" ||
            n.path.startsWith("/team/resources/")) &&
          n.nodeKind !== "resource",
      ),
    [overview],
  );

  const selectedRoleEntriesByNodeId = useMemo(() => {
    const map = new Map<string, AclEntry>();
    if (overview === undefined || activeRole === undefined) {
      return map;
    }
    for (const e of overview.entries) {
      if (e.subjectType === "role" && e.roleId === activeRole.id) {
        map.set(e.nodeId, e);
      }
    }
    return map;
  }, [activeRole, overview]);

  const selectedMemberOverrideByNodeId = useMemo(() => {
    const map = new Map<string, AclEntry>();
    if (overview === undefined || activeMember === undefined) {
      return map;
    }
    for (const e of overview.entries) {
      if (e.subjectType === "member" && e.memberId === activeMember.id) {
        map.set(e.nodeId, e);
      }
    }
    return map;
  }, [activeMember, overview]);

  const memberEffectiveByNodeId = useMemo(() => {
    const map = new Map<string, EffectivePermission>();
    const items =
      memberEffectiveQuery.data?.items ??
      (activeMember?.id === team.currentMemberId
        ? overview?.callerEffective ?? []
        : []);
    for (const item of items) {
      map.set(item.nodeId, item);
    }
    return map;
  }, [
    activeMember?.id,
    memberEffectiveQuery.data,
    overview,
    team.currentMemberId,
  ]);

  const focusedNode: PermissionNode | undefined = useMemo(() => {
    if (overview === undefined || overview.nodes.length === 0) {
      return undefined;
    }
    if (focusedNodeId !== null) {
      const match = overview.nodes.find((n) => n.id === focusedNodeId);
      if (match !== undefined) {
        return match;
      }
    }
    return overview.nodes[0];
  }, [focusedNodeId, overview]);

  if (overviewQuery.isPending) {
    return (
      <div className="border border-zinc-800/80 bg-zinc-900/20 p-5 text-xs text-zinc-400">
        Loading Access &amp; Resource Map...
      </div>
    );
  }

  if (overviewQuery.isError || overview === undefined) {
    return (
      <div
        role="alert"
        className="border border-red-900/60 bg-red-950/20 p-4 text-xs text-red-300"
      >
        {extractApiErrorMessage(
          overviewQuery.error,
          "Failed to load Access & Resource Map",
        )}
      </div>
    );
  }

  const canManage = overview.canManage;

  const toggleCollapse = (nodeId: string) => {
    setCollapsedNodeIds((prev) => {
      const next = new Set(prev);
      if (next.has(nodeId)) {
        next.delete(nodeId);
      } else {
        next.add(nodeId);
      }
      return next;
    });
  };

  const handleRequestDeleteRole = (role: TeamRole) => {
    setDeleteRoleErr(null);
    if (role.memberCount === 0) {
      deleteRoleMutation.mutate({ roleId: role.id });
      return;
    }
    setDeletingRole(role);
  };

  const focusedProvenance = (() => {
    if (focusedNode === undefined) {
      return null;
    }
    if (subjectTab === "members" && activeMember !== undefined) {
      const eff = memberEffectiveByNodeId.get(focusedNode.id);
      if (eff !== undefined) {
        return {
          subjectLabel: activeMember.displayName,
          permission: eff.permission,
          detail: formatSourceSummary(eff),
          inherited: eff.inherited,
        };
      }
    }
    if (activeRole !== undefined) {
      const res = resolveRoleNodePermission(
        focusedNode,
        nodesById,
        selectedRoleEntriesByNodeId,
      );
      return {
        subjectLabel: activeRole.name,
        permission: res.effective,
        detail:
          res.sourceNodePath !== ""
            ? res.inherited
              ? `Inherited from ${res.sourceNodePath}`
              : `Explicit on ${res.sourceNodePath}`
            : "Default fail-closed deny",
        inherited: res.inherited,
      };
    }
    return null;
  })();

  return (
    <div className="space-y-4">
      {/* Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3 border border-zinc-800/80 bg-zinc-900/20 px-4 py-2.5">
        <div className="flex items-center gap-3">
          <div
            role="tablist"
            aria-label="Access view mode"
            className="inline-flex border border-zinc-800 bg-zinc-950 p-0.5 text-xs"
          >
            <button
              type="button"
              role="tab"
              aria-selected={mode === "tree"}
              onClick={() => {
                setMode("tree");
              }}
              className={`inline-flex items-center gap-1.5 px-2.5 py-1 ${
                mode === "tree"
                  ? "bg-zinc-800 text-zinc-100"
                  : "text-zinc-400 hover:text-zinc-200"
              }`}
            >
              <TreeIcon className="h-3.5 w-3.5" />
              <span>Permission Tree</span>
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={mode === "topology"}
              onClick={() => {
                setMode("topology");
              }}
              className={`inline-flex items-center gap-1.5 px-2.5 py-1 ${
                mode === "topology"
                  ? "bg-zinc-800 text-zinc-100"
                  : "text-zinc-400 hover:text-zinc-200"
              }`}
            >
              <NetworkIcon className="h-3.5 w-3.5" />
              <span>Resource Topology</span>
            </button>
          </div>

          <span className="inline-flex items-center gap-1.5 font-mono text-[11px] text-zinc-400">
            <ShieldIcon className="h-3.5 w-3.5 text-zinc-400" />
            <span>
              {overview.aclMode === "tree_acl"
                ? "tree_acl enforced"
                : "egalitarian · previewing tree"}
            </span>
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => {
              setDrawerState({ open: true, resource: null });
            }}
            className="inline-flex items-center gap-1.5 border border-zinc-800 bg-zinc-950 px-2.5 py-1 text-xs text-zinc-300 hover:border-zinc-700 hover:text-zinc-100"
          >
            <ShieldIcon className="h-3.5 w-3.5 text-emerald-400" />
            <span>Proxy audit</span>
          </button>

          {canManage && (
            <>
              <button
                type="button"
                onClick={() => {
                  setRegisterResourceError(null);
                  setRegisterResourceOpen(true);
                }}
                className="inline-flex items-center gap-1.5 border border-emerald-800/70 bg-emerald-950/30 px-2.5 py-1 text-xs text-emerald-200 hover:border-emerald-600"
              >
                <PlusIcon className="h-3.5 w-3.5" />
                <span>Register Resource</span>
              </button>
              <button
                type="button"
                onClick={() => {
                  setActionError(null);
                  setCreateRoleOpen(true);
                }}
                className="inline-flex items-center gap-1.5 border border-zinc-800 bg-zinc-950 px-2.5 py-1 text-xs text-zinc-200 hover:border-zinc-700"
              >
                <PlusIcon className="h-3.5 w-3.5" />
                <span>New role</span>
              </button>
              <button
                type="button"
                onClick={() => {
                  setActionError(null);
                  setCreateFolderOpen(true);
                }}
                className="inline-flex items-center gap-1.5 border border-zinc-800 bg-zinc-950 px-2.5 py-1 text-xs text-zinc-200 hover:border-zinc-700"
              >
                <FolderIcon className="h-3.5 w-3.5" />
                <span>New resource folder</span>
              </button>
            </>
          )}
        </div>
      </div>

      {actionError !== null && (
        <p role="alert" className="border border-red-900/60 bg-red-950/20 px-3 py-2 text-xs text-red-300">
          {actionError}
        </p>
      )}

      {mode === "topology" ? (
        <ResourceTopologyCanvas
          nodes={overview.nodes}
          roles={overview.roles}
          members={overview.members}
          entries={overview.entries}
          managedResources={managedResources}
          budget={budgetQuery.data ?? null}
          canManage={canManage}
          isSaving={
            upsertEntryMutation.isPending || deleteEntryMutation.isPending
          }
          onOpenResourceConsole={(res) => {
            setDrawerState({ open: true, resource: res });
          }}
          onOpenShieldAudit={() => {
            setDrawerState({ open: true, resource: null });
          }}
          onUpsertEntry={(vars) => {
            upsertEntryMutation.mutate(vars);
          }}
          onDeleteEntry={(vars) => {
            deleteEntryMutation.mutate(vars);
          }}
        />
      ) : (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-[290px_1fr]">
          {/* Left column: Roles vs Members */}
          <section className="flex flex-col border border-zinc-800/80 bg-zinc-900/20">
            <div
              role="tablist"
              aria-label="Subject selector"
              className="grid grid-cols-2 border-b border-zinc-800/80 text-xs"
            >
              <button
                type="button"
                role="tab"
                aria-selected={subjectTab === "roles"}
                onClick={() => {
                  setSubjectTab("roles");
                }}
                className={`border-b-2 py-2.5 font-medium ${
                  subjectTab === "roles"
                    ? "border-zinc-100 text-zinc-100"
                    : "border-transparent text-zinc-400 hover:text-zinc-200"
                }`}
              >
                Roles ({String(overview.roles.length)})
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={subjectTab === "members"}
                onClick={() => {
                  setSubjectTab("members");
                }}
                className={`border-b-2 py-2.5 font-medium ${
                  subjectTab === "members"
                    ? "border-zinc-100 text-zinc-100"
                    : "border-transparent text-zinc-400 hover:text-zinc-200"
                }`}
              >
                Members ({String(overview.members.length)})
              </button>
            </div>

            {subjectTab === "roles" ? (
              <div className="divide-y divide-zinc-800/60">
                <div className="flex items-center justify-between bg-zinc-950/60 px-3 py-2 text-xs">
                  <span className="inline-flex items-center gap-1.5 font-medium text-zinc-200">
                    <LockIcon className="h-3.5 w-3.5 text-zinc-400" />
                    <span>Team Owner</span>
                  </span>
                  <span className="font-mono text-[11px] text-zinc-500">
                    protected
                  </span>
                </div>

                {overview.roles.map((role) => {
                  const selected = activeRole?.id === role.id;
                  return (
                    <div
                      key={role.id}
                      className={`px-3 py-2 text-xs transition-colors ${
                        selected ? "bg-zinc-800/70" : "hover:bg-zinc-900/50"
                      }`}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <button
                          type="button"
                          onClick={() => {
                            setSelectedRoleId(role.id);
                          }}
                          className="min-w-0 flex-1 text-left"
                        >
                          <div className="truncate font-medium text-zinc-100">
                            {role.name}
                          </div>
                          <div className="mt-0.5 flex items-center gap-2 font-mono text-[11px] text-zinc-500">
                            <span>{role.isPreset ? "preset" : "custom"}</span>
                            <span>·</span>
                            <span>{String(role.memberCount)} members</span>
                            <span>·</span>
                            <span>{role.defaultLandingView}</span>
                          </div>
                        </button>

                        {canManage && (
                          <div className="flex shrink-0 items-center gap-1">
                            <button
                              type="button"
                              aria-label={`Edit role ${role.name}`}
                              title="Rename or set landing view"
                              onClick={() => {
                                setEditingRole(role);
                                setEditRoleName(role.name);
                                setEditRoleLanding(role.defaultLandingView);
                              }}
                              className="flex h-6 w-6 items-center justify-center text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
                            >
                              <PencilIcon className="h-3.5 w-3.5" />
                            </button>
                            <button
                              type="button"
                              aria-label={`Clone role ${role.name}`}
                              title="Clone role"
                              onClick={() => {
                                setCloningRole(role);
                                setCloneRoleName(`${role.name} Copy`);
                              }}
                              className="flex h-6 w-6 items-center justify-center text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
                            >
                              <CopyIcon className="h-3.5 w-3.5" />
                            </button>
                            <button
                              type="button"
                              aria-label={`Delete role ${role.name}`}
                              title="Delete role"
                              onClick={() => {
                                handleRequestDeleteRole(role);
                              }}
                              className="flex h-6 w-6 items-center justify-center text-zinc-400 hover:bg-zinc-800 hover:text-red-300"
                            >
                              <TrashIcon className="h-3.5 w-3.5" />
                            </button>
                          </div>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            ) : (
              <div className="divide-y divide-zinc-800/60">
                {overview.members.map((member) => {
                  const selected = activeMember?.id === member.id;
                  return (
                    <div
                      key={member.id}
                      className={`px-3 py-2 text-xs ${
                        selected ? "bg-zinc-800/70" : "hover:bg-zinc-900/50"
                      }`}
                    >
                      <button
                        type="button"
                        onClick={() => {
                          setSelectedMemberId(member.id);
                        }}
                        className="flex w-full items-center justify-between gap-2 text-left"
                      >
                        <span className="flex min-w-0 items-center gap-1.5">
                          {teamBotsEnabled && member.memberType === "bot" ? (
                            <BotIcon className="h-3.5 w-3.5 shrink-0 text-zinc-300" />
                          ) : (
                            <UsersIcon className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
                          )}
                          <span className="truncate font-medium text-zinc-100">
                            {member.displayName}
                          </span>
                          {teamBotsEnabled && member.memberType === "bot" && (
                            <span className="border border-zinc-800 bg-zinc-950 px-1 py-0.2 font-mono text-[10px] text-zinc-400">
                              bot
                            </span>
                          )}
                          {member.overrideCount > 0 && (
                            <span
                              title={`${String(member.overrideCount)} personal overrides`}
                              className="h-1.5 w-1.5 shrink-0 rounded-full bg-sky-400"
                            />
                          )}
                        </span>
                        <span className="shrink-0 font-mono text-[11px] text-zinc-400">
                          {member.isOwner
                            ? "Owner"
                            : `${String(member.roleIds.length)} roles`}
                        </span>
                      </button>

                      {selected && (
                        <div className="mt-2.5 space-y-2 border-t border-zinc-800/70 pt-2">
                          <div className="flex items-center justify-between">
                            <span className="text-[11px] text-zinc-400">
                              Team Owner
                            </span>
                            <button
                              type="button"
                              title={
                                member.memberType === "bot"
                                  ? "Bots cannot be Team Owner"
                                  : undefined
                              }
                              disabled={
                                !canManage ||
                                updateOwnerMutation.isPending ||
                                member.memberType === "bot"
                              }
                              onClick={() => {
                                updateOwnerMutation.mutate({
                                  memberId: member.id,
                                  isOwner: !member.isOwner,
                                });
                              }}
                              className={`border px-2 py-0.5 font-mono text-[11px] disabled:opacity-50 ${
                                member.isOwner
                                  ? "border-amber-700/70 bg-amber-950/40 text-amber-200"
                                  : "border-zinc-700 bg-zinc-900 text-zinc-300"
                              }`}
                            >
                              {member.isOwner ? "Owner (demote)" : "Promote"}
                            </button>
                          </div>
                          {member.memberType === "bot" && (
                            <p className="font-mono text-[10px] text-zinc-500">
                              Bots cannot be Team Owner
                            </p>
                          )}

                          <div className="space-y-1">
                            <div className="text-[11px] text-zinc-400">
                              Bound roles
                            </div>
                            {overview.roles.map((r) => {
                              const checked = member.roleIds.includes(r.id);
                              return (
                                <label
                                  key={r.id}
                                  className="flex items-center gap-2 text-[11px] text-zinc-300"
                                >
                                  <input
                                    type="checkbox"
                                    disabled={
                                      !canManage ||
                                      setMemberRolesMutation.isPending
                                    }
                                    checked={checked}
                                    onChange={() => {
                                      const nextRoleIds = checked
                                        ? member.roleIds.filter(
                                            (id) => id !== r.id,
                                          )
                                        : [...member.roleIds, r.id];
                                      setMemberRolesMutation.mutate({
                                        memberId: member.id,
                                        roleIds: nextRoleIds,
                                      });
                                    }}
                                  />
                                  <span>{r.name}</span>
                                </label>
                              );
                            })}
                          </div>
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            )}
          </section>

          {/* Right column: Permission Tree + 5-icon compact bar + provenance footer */}
          <section className="flex flex-col border border-zinc-800/80 bg-zinc-900/20">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800/80 px-4 py-2.5 text-xs">
              <div className="font-medium text-zinc-200">
                {subjectTab === "roles" && activeRole !== undefined
                  ? `Editing role: ${activeRole.name}`
                  : subjectTab === "members" && activeMember !== undefined
                    ? `Editing member: ${activeMember.displayName}`
                    : "Permission Tree"}
              </div>

              <div className="flex flex-wrap items-center gap-3 text-[11px] text-zinc-400">
                {PERMISSION_OPTIONS.map((opt) => (
                  <span
                    key={opt.value}
                    className="inline-flex items-center gap-1"
                  >
                    <PermissionGlyph
                      permission={opt.value}
                      className="h-3.5 w-3.5"
                    />
                    <span>{opt.shortLabel}</span>
                  </span>
                ))}
              </div>
            </div>

            {subjectTab === "members" &&
              activeMember !== undefined &&
              activeMember.id !== team.currentMemberId &&
              memberEffectiveQuery.isPending && (
                <div className="border-b border-zinc-800/80 bg-zinc-950/80 px-4 py-2 text-[11px] text-zinc-400">
                  Loading effective permissions for {activeMember.displayName}...
                </div>
              )}

            {subjectTab === "members" &&
              activeMember !== undefined &&
              activeMember.id !== team.currentMemberId &&
              memberEffectiveQuery.isError && (
                <div
                  role="alert"
                  className="border-b border-red-900/70 bg-red-950/30 px-4 py-2 text-[11px] text-red-300"
                >
                  {extractApiErrorMessage(
                    memberEffectiveQuery.error,
                    "Failed to explain effective permissions",
                  )}
                </div>
              )}

            <div className="divide-y divide-zinc-800/50">
              {visibleRows.map(({ node, depth, hasChildren }) => {
                const isCollapsed = collapsedNodeIds.has(node.id);
                const isFocused = focusedNode?.id === node.id;

                let explicitPerm: AclPermission | undefined;
                let effectivePerm: AclPermission = "deny";
                let isInherited = true;

                if (subjectTab === "roles" && activeRole !== undefined) {
                  const res = resolveRoleNodePermission(
                    node,
                    nodesById,
                    selectedRoleEntriesByNodeId,
                  );
                  explicitPerm = res.explicit;
                  effectivePerm = res.effective;
                  isInherited = res.inherited;
                } else if (
                  subjectTab === "members" &&
                  activeMember !== undefined
                ) {
                  const direct = selectedMemberOverrideByNodeId.get(node.id);
                  explicitPerm = direct?.permission;
                  const eff = memberEffectiveByNodeId.get(node.id);
                  effectivePerm = eff?.permission ?? explicitPerm ?? "deny";
                  isInherited = explicitPerm === undefined;
                }

                return (
                  <div
                    key={node.id}
                    onMouseEnter={() => {
                      setFocusedNodeId(node.id);
                    }}
                    onClick={() => {
                      setFocusedNodeId(node.id);
                    }}
                    className={`flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs transition-colors ${
                      isFocused ? "bg-zinc-800/40" : "hover:bg-zinc-900/50"
                    }`}
                  >
                    <div
                      className="flex min-w-0 items-center gap-1.5"
                      style={{ paddingLeft: `${String(depth * 16)}px` }}
                    >
                      {hasChildren ? (
                        <button
                          type="button"
                          aria-label={
                            isCollapsed
                              ? `Expand ${node.name}`
                              : `Collapse ${node.name}`
                          }
                          onClick={(e) => {
                            e.stopPropagation();
                            toggleCollapse(node.id);
                          }}
                          className="flex h-5 w-5 items-center justify-center text-zinc-400 hover:text-zinc-100"
                        >
                          {isCollapsed ? (
                            <ChevronRightIcon className="h-3.5 w-3.5" />
                          ) : (
                            <ChevronDownIcon className="h-3.5 w-3.5" />
                          )}
                        </button>
                      ) : (
                        <span className="inline-block w-5" />
                      )}

                      {(() => {
                        const managed = resourceByNodePath.get(node.path);
                        if (managed?.kind === "ssh") {
                          return (
                            <TerminalIcon className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
                          );
                        }
                        if (managed?.kind === "sql") {
                          return (
                            <DatabaseIcon className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
                          );
                        }
                        if (managed?.kind === "container") {
                          return (
                            <BoxIcon className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
                          );
                        }
                        if (managed?.kind === "http_api") {
                          return (
                            <GlobeIcon className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
                          );
                        }
                        if (node.nodeKind === "resource") {
                          return (
                            <ServerIcon className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
                          );
                        }
                        return (
                          <FolderIcon className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
                        );
                      })()}

                      <span className="truncate font-medium text-zinc-100">
                        {node.name}
                      </span>
                      <span className="hidden truncate font-mono text-[11px] text-zinc-500 sm:inline">
                        {node.path}
                      </span>

                      {(() => {
                        const managed = resourceByNodePath.get(node.path);
                        if (managed === undefined) {
                          return null;
                        }
                        return (
                          <button
                            type="button"
                            aria-label={`Open proxy console for ${managed.name}`}
                            onClick={(e) => {
                              e.stopPropagation();
                              setDrawerState({ open: true, resource: managed });
                            }}
                            className="ml-1 border border-zinc-700 bg-zinc-950 px-1.5 py-0.5 font-mono text-[10px] uppercase text-emerald-300 hover:border-emerald-600"
                          >
                            {managed.kind} · Proxy
                          </button>
                        );
                      })()}

                      {!node.isSystem &&
                        canManage &&
                        resourceByNodePath.get(node.path) === undefined && (
                        <button
                          type="button"
                          aria-label={`Delete folder ${node.path}`}
                          onClick={(e) => {
                            e.stopPropagation();
                            deleteNodeMutation.mutate(node.id);
                          }}
                          className="ml-1 flex h-5 w-5 items-center justify-center text-zinc-500 hover:text-red-300"
                        >
                          <TrashIcon className="h-3 w-3" />
                        </button>
                      )}
                    </div>

                    <div className="flex items-center gap-2">
                      {explicitPerm !== undefined ? (
                        <span className="inline-flex items-center gap-1 font-mono text-[11px] text-sky-300">
                          {subjectTab === "members" && (
                            <span className="h-1.5 w-1.5 rounded-full bg-sky-400" />
                          )}
                          <span>
                            {subjectTab === "members" ? "override" : "explicit"}
                          </span>
                        </span>
                      ) : (
                        <span className="font-mono text-[11px] text-zinc-500">
                          {isInherited ? "↳ inherited" : ""}
                        </span>
                      )}

                      {/* 5-icon compact monochrome button bar */}
                      <div
                        role="group"
                        aria-label={`Permissions for ${node.path}`}
                        className="inline-flex border border-zinc-800 bg-zinc-950 p-0.5"
                      >
                        {PERMISSION_OPTIONS.map((opt) => {
                          const isExplicit = explicitPerm === opt.value;
                          const isEffective = effectivePerm === opt.value;
                          return (
                            <button
                              key={opt.value}
                              type="button"
                              title={opt.label}
                              aria-label={`Set ${opt.value} on ${node.path}`}
                              aria-pressed={isExplicit}
                              disabled={
                                !canManage ||
                                upsertEntryMutation.isPending ||
                                (subjectTab === "roles" &&
                                  activeRole === undefined) ||
                                (subjectTab === "members" &&
                                  activeMember === undefined)
                              }
                              onClick={(e) => {
                                e.stopPropagation();
                                setFocusedNodeId(node.id);
                                if (
                                  subjectTab === "roles" &&
                                  activeRole !== undefined
                                ) {
                                  upsertEntryMutation.mutate({
                                    nodeId: node.id,
                                    subjectType: "role",
                                    roleId: activeRole.id,
                                    permission: opt.value,
                                  });
                                } else if (
                                  subjectTab === "members" &&
                                  activeMember !== undefined
                                ) {
                                  upsertEntryMutation.mutate({
                                    nodeId: node.id,
                                    subjectType: "member",
                                    memberId: activeMember.id,
                                    permission: opt.value,
                                  });
                                }
                              }}
                              className={`flex h-6 w-6 items-center justify-center transition-colors disabled:opacity-50 ${
                                isExplicit
                                  ? opt.value === "deny"
                                    ? "bg-red-950/70 text-red-200"
                                    : "bg-zinc-700 text-zinc-50"
                                  : isEffective
                                    ? "bg-zinc-900 text-zinc-300 ring-1 ring-inset ring-zinc-700"
                                    : "text-zinc-500 hover:bg-zinc-900 hover:text-zinc-200"
                              }`}
                            >
                              <PermissionGlyph
                                permission={opt.value}
                                className="h-3.5 w-3.5"
                              />
                            </button>
                          );
                        })}
                      </div>

                      {canManage && explicitPerm !== undefined && (
                        <button
                          type="button"
                          title="Restore inherit"
                          aria-label={`Restore inherit on ${node.path}`}
                          disabled={deleteEntryMutation.isPending}
                          onClick={(e) => {
                            e.stopPropagation();
                            if (
                              subjectTab === "roles" &&
                              activeRole !== undefined
                            ) {
                              deleteEntryMutation.mutate({
                                nodeId: node.id,
                                subjectType: "role",
                                roleId: activeRole.id,
                              });
                            } else if (
                              subjectTab === "members" &&
                              activeMember !== undefined
                            ) {
                              deleteEntryMutation.mutate({
                                nodeId: node.id,
                                subjectType: "member",
                                memberId: activeMember.id,
                              });
                            }
                          }}
                          className="inline-flex h-6 items-center gap-1 border border-zinc-800 px-1.5 text-[11px] text-zinc-400 hover:border-zinc-700 hover:text-zinc-100"
                        >
                          <RotateCcwIcon className="h-3 w-3" />
                          <span className="hidden xl:inline">Restore</span>
                        </button>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>

            {/* Effective Preview Provenance Footer Bar */}
            {focusedNode !== undefined && focusedProvenance !== null && (
              <footer
                aria-label="Effective permission provenance"
                className="flex flex-wrap items-center justify-between gap-2 border-t border-zinc-800 bg-zinc-950/80 px-4 py-2.5 text-xs"
              >
                <div className="flex flex-wrap items-center gap-2">
                  <EyeIcon className="h-3.5 w-3.5 text-zinc-400" />
                  <span className="font-medium text-zinc-200">
                    Effective Preview ({focusedProvenance.subjectLabel})
                  </span>
                  <span className="font-mono text-zinc-400">
                    {focusedNode.path}
                  </span>
                  <span className="border border-zinc-700 bg-zinc-900 px-1.5 py-0.5 font-mono text-[11px] text-zinc-100">
                    {focusedProvenance.permission}
                  </span>
                </div>
                <span className="font-mono text-[11px] text-zinc-400">
                  {focusedProvenance.detail}
                </span>
              </footer>
            )}
          </section>
        </div>
      )}

      {/* Create Role Modal */}
      {createRoleOpen && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Create ACL role"
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 px-4"
          onClick={() => {
            setCreateRoleOpen(false);
          }}
        >
          <div
            className="w-full max-w-sm border border-zinc-800 bg-zinc-950 p-5 text-zinc-100"
            onClick={(e) => {
              e.stopPropagation();
            }}
          >
            <div className="mb-3 flex items-center justify-between border-b border-zinc-800 pb-2.5">
              <h3 className="text-[14px] font-semibold">New ACL role</h3>
              <button
                type="button"
                aria-label="Close new role modal"
                onClick={() => {
                  setCreateRoleOpen(false);
                }}
                className="flex h-6 w-6 items-center justify-center text-zinc-400 hover:text-zinc-100"
              >
                <CloseIcon className="h-4 w-4" />
              </button>
            </div>
            <form
              className="space-y-3 text-xs"
              onSubmit={(e) => {
                e.preventDefault();
                createRoleMutation.mutate();
              }}
            >
              <div>
                <label htmlFor="new-role-name" className="block text-zinc-400">
                  Role name
                </label>
                <input
                  id="new-role-name"
                  type="text"
                  required
                  value={newRoleName}
                  onChange={(e) => {
                    setNewRoleName(e.target.value);
                  }}
                  placeholder="Security Auditor"
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/60 px-2.5 py-1.5 text-zinc-100"
                />
              </div>
              <div>
                <label
                  htmlFor="new-role-landing"
                  className="block text-zinc-400"
                >
                  Default landing view
                </label>
                <select
                  id="new-role-landing"
                  value={newRoleLanding}
                  onChange={(e) => {
                    setNewRoleLanding(e.target.value as AclLandingView);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/60 px-2.5 py-1.5 font-mono text-zinc-100"
                >
                  <option value="desk">desk</option>
                  <option value="arena">arena</option>
                  <option value="access">access</option>
                  <option value="pipelines">pipelines</option>
                </select>
              </div>
              <div className="flex justify-end gap-2 pt-2">
                <button
                  type="button"
                  onClick={() => {
                    setCreateRoleOpen(false);
                  }}
                  className="border border-zinc-800 px-3 py-1.5 text-zinc-300"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={createRoleMutation.isPending}
                  className="border border-zinc-600 bg-zinc-800 px-3 py-1.5 text-zinc-100"
                >
                  Create role
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* Edit Role Modal */}
      {editingRole !== null && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label={`Edit role ${editingRole.name}`}
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 px-4"
          onClick={() => {
            setEditingRole(null);
          }}
        >
          <div
            className="w-full max-w-sm border border-zinc-800 bg-zinc-950 p-5 text-zinc-100"
            onClick={(e) => {
              e.stopPropagation();
            }}
          >
            <div className="mb-3 flex items-center justify-between border-b border-zinc-800 pb-2.5">
              <h3 className="text-[14px] font-semibold">Edit role</h3>
              <button
                type="button"
                aria-label="Close edit role modal"
                onClick={() => {
                  setEditingRole(null);
                }}
                className="flex h-6 w-6 items-center justify-center text-zinc-400 hover:text-zinc-100"
              >
                <CloseIcon className="h-4 w-4" />
              </button>
            </div>
            <form
              className="space-y-3 text-xs"
              onSubmit={(e) => {
                e.preventDefault();
                updateRoleMutation.mutate();
              }}
            >
              <div>
                <label htmlFor="edit-role-name" className="block text-zinc-400">
                  Role name
                </label>
                <input
                  id="edit-role-name"
                  type="text"
                  required
                  value={editRoleName}
                  onChange={(e) => {
                    setEditRoleName(e.target.value);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/60 px-2.5 py-1.5 text-zinc-100"
                />
              </div>
              <div>
                <label
                  htmlFor="edit-role-landing"
                  className="block text-zinc-400"
                >
                  Default landing view
                </label>
                <select
                  id="edit-role-landing"
                  value={editRoleLanding}
                  onChange={(e) => {
                    setEditRoleLanding(e.target.value as AclLandingView);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/60 px-2.5 py-1.5 font-mono text-zinc-100"
                >
                  <option value="desk">desk</option>
                  <option value="arena">arena</option>
                  <option value="access">access</option>
                  <option value="pipelines">pipelines</option>
                </select>
              </div>
              <div className="flex justify-end gap-2 pt-2">
                <button
                  type="button"
                  onClick={() => {
                    setEditingRole(null);
                  }}
                  className="border border-zinc-800 px-3 py-1.5 text-zinc-300"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={updateRoleMutation.isPending}
                  className="border border-zinc-600 bg-zinc-800 px-3 py-1.5 text-zinc-100"
                >
                  Save role
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* Clone Role Modal */}
      {cloningRole !== null && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label={`Clone role ${cloningRole.name}`}
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 px-4"
          onClick={() => {
            setCloningRole(null);
          }}
        >
          <div
            className="w-full max-w-sm border border-zinc-800 bg-zinc-950 p-5 text-zinc-100"
            onClick={(e) => {
              e.stopPropagation();
            }}
          >
            <div className="mb-3 flex items-center justify-between border-b border-zinc-800 pb-2.5">
              <h3 className="text-[14px] font-semibold">
                Clone {cloningRole.name}
              </h3>
              <button
                type="button"
                aria-label="Close clone role modal"
                onClick={() => {
                  setCloningRole(null);
                }}
                className="flex h-6 w-6 items-center justify-center text-zinc-400 hover:text-zinc-100"
              >
                <CloseIcon className="h-4 w-4" />
              </button>
            </div>
            <form
              className="space-y-3 text-xs"
              onSubmit={(e) => {
                e.preventDefault();
                cloneRoleMutation.mutate();
              }}
            >
              <div>
                <label
                  htmlFor="clone-role-name"
                  className="block text-zinc-400"
                >
                  New role name
                </label>
                <input
                  id="clone-role-name"
                  type="text"
                  required
                  value={cloneRoleName}
                  onChange={(e) => {
                    setCloneRoleName(e.target.value);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/60 px-2.5 py-1.5 text-zinc-100"
                />
              </div>
              <div className="flex justify-end gap-2 pt-2">
                <button
                  type="button"
                  onClick={() => {
                    setCloningRole(null);
                  }}
                  className="border border-zinc-800 px-3 py-1.5 text-zinc-300"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={cloneRoleMutation.isPending}
                  className="border border-zinc-600 bg-zinc-800 px-3 py-1.5 text-zinc-100"
                >
                  Clone role
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* Create Resource Folder Modal */}
      {createFolderOpen && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="New resource folder"
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 px-4"
          onClick={() => {
            setCreateFolderOpen(false);
          }}
        >
          <div
            className="w-full max-w-sm border border-zinc-800 bg-zinc-950 p-5 text-zinc-100"
            onClick={(e) => {
              e.stopPropagation();
            }}
          >
            <div className="mb-3 flex items-center justify-between border-b border-zinc-800 pb-2.5">
              <h3 className="text-[14px] font-semibold">
                New resource folder
              </h3>
              <button
                type="button"
                aria-label="Close new resource folder modal"
                onClick={() => {
                  setCreateFolderOpen(false);
                }}
                className="flex h-6 w-6 items-center justify-center text-zinc-400 hover:text-zinc-100"
              >
                <CloseIcon className="h-4 w-4" />
              </button>
            </div>
            <form
              className="space-y-3 text-xs"
              onSubmit={(e) => {
                e.preventDefault();
                createNodeMutation.mutate();
              }}
            >
              <div>
                <label
                  htmlFor="folder-parent"
                  className="block text-zinc-400"
                >
                  Parent folder
                </label>
                <select
                  id="folder-parent"
                  value={folderParentPath}
                  onChange={(e) => {
                    setFolderParentPath(e.target.value);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/60 px-2.5 py-1.5 font-mono text-zinc-100"
                >
                  {resourceFolderParents.map((p) => (
                    <option key={p.id} value={p.path}>
                      {p.path}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label htmlFor="folder-slug" className="block text-zinc-400">
                  Path segment (slug)
                </label>
                <input
                  id="folder-slug"
                  type="text"
                  required
                  value={folderSlug}
                  onChange={(e) => {
                    setFolderSlug(e.target.value);
                  }}
                  placeholder="prod-orders"
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/60 px-2.5 py-1.5 font-mono text-zinc-100"
                />
              </div>
              <div>
                <label htmlFor="folder-name" className="block text-zinc-400">
                  Display name
                </label>
                <input
                  id="folder-name"
                  type="text"
                  required
                  value={folderName}
                  onChange={(e) => {
                    setFolderName(e.target.value);
                  }}
                  placeholder="Orders DB"
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/60 px-2.5 py-1.5 text-zinc-100"
                />
              </div>
              <div>
                <label htmlFor="folder-kind" className="block text-zinc-400">
                  Node kind
                </label>
                <select
                  id="folder-kind"
                  value={folderKind}
                  onChange={(e) => {
                    setFolderKind(
                      e.target.value as Exclude<AclNodeKind, "root">,
                    );
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/60 px-2.5 py-1.5 font-mono text-zinc-100"
                >
                  <option value="folder">folder</option>
                  <option value="resource">resource</option>
                </select>
              </div>
              <div className="flex justify-end gap-2 pt-2">
                <button
                  type="button"
                  onClick={() => {
                    setCreateFolderOpen(false);
                  }}
                  className="border border-zinc-800 px-3 py-1.5 text-zinc-300"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={createNodeMutation.isPending}
                  className="border border-zinc-600 bg-zinc-800 px-3 py-1.5 text-zinc-100"
                >
                  Create folder
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* Delete Role Migration Modal */}
      <RoleDeleteModal
        key={deletingRole?.id ?? "none"}
        role={deletingRole}
        otherRoles={overview.roles.filter((r) => r.id !== deletingRole?.id)}
        isPending={deleteRoleMutation.isPending}
        errorMessage={deleteRoleErr}
        onConfirm={(opts) => {
          deleteRoleMutation.mutate(opts);
        }}
        onClose={() => {
          setDeletingRole(null);
          setDeleteRoleErr(null);
        }}
      />

      {/* Register Managed Resource Modal */}
      <RegisterResourceModal
        key={registerResourceOpen ? "register-open" : "register-closed"}
        open={registerResourceOpen}
        folderParents={resourceFolderParents}
        isPending={createResourceMutation.isPending}
        error={registerResourceError}
        onSubmit={(payload) => {
          createResourceMutation.mutate(payload);
        }}
        onClose={() => {
          setRegisterResourceOpen(false);
          setRegisterResourceError(null);
        }}
      />

      {/* Resource Policy, Controlled Execution Console & Audit Drawer */}
      <ResourceProxyDrawer
        key={`drawer-${drawerState.resource?.id ?? (drawerState.open ? "audit" : "closed")}`}
        open={drawerState.open}
        team={team}
        resource={drawerState.resource}
        canManage={canManage}
        isDeleting={deleteResourceMutation.isPending}
        onDeleteResource={(resourceId) => {
          deleteResourceMutation.mutate(resourceId);
        }}
        onClose={() => {
          setDrawerState({ open: false, resource: null });
        }}
      />
    </div>
  );
}
