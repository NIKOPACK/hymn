import type {
  AclEntry,
  AclPermission,
  EffectivePermission,
  PermissionNode,
} from "../../api/types.ts";

export interface PermissionOption {
  value: AclPermission;
  label: string;
  shortLabel: string;
}

export const PERMISSION_OPTIONS: ReadonlyArray<PermissionOption> = [
  { value: "deny", label: "Deny", shortLabel: "Deny" },
  { value: "read", label: "Read", shortLabel: "Read" },
  { value: "use", label: "Use / Write", shortLabel: "Write" },
  { value: "approve", label: "Approve-gated", shortLabel: "Approve" },
  { value: "manage", label: "Manage", shortLabel: "Manage" },
];

export interface TreeNodeRow {
  node: PermissionNode;
  depth: number;
  hasChildren: boolean;
}

export function buildVisibleTreeRows(
  nodes: ReadonlyArray<PermissionNode>,
  collapsedIds: ReadonlySet<string>,
): TreeNodeRow[] {
  const byParent = new Map<string, PermissionNode[]>();
  const idSet = new Set(nodes.map((n) => n.id));

  for (const node of nodes) {
    const parentKey =
      node.parentId !== undefined && idSet.has(node.parentId)
        ? node.parentId
        : "__root__";
    const list = byParent.get(parentKey) ?? [];
    list.push(node);
    byParent.set(parentKey, list);
  }

  for (const list of byParent.values()) {
    list.sort((a, b) => a.path.localeCompare(b.path));
  }

  const rows: TreeNodeRow[] = [];
  const walk = (parentKey: string, depth: number) => {
    const children = byParent.get(parentKey) ?? [];
    for (const node of children) {
      const grandChildren = byParent.get(node.id) ?? [];
      const hasChildren = grandChildren.length > 0;
      rows.push({ node, depth, hasChildren });
      if (hasChildren && !collapsedIds.has(node.id)) {
        walk(node.id, depth + 1);
      }
    }
  };

  walk("__root__", 0);
  return rows;
}

export function resolveRoleNodePermission(
  node: PermissionNode,
  nodesById: ReadonlyMap<string, PermissionNode>,
  roleEntriesByNodeId: ReadonlyMap<string, AclEntry>,
): {
  explicit?: AclPermission;
  effective: AclPermission;
  sourceNodePath: string;
  inherited: boolean;
} {
  const direct = roleEntriesByNodeId.get(node.id);
  if (direct !== undefined) {
    return {
      explicit: direct.permission,
      effective: direct.permission,
      sourceNodePath: node.path,
      inherited: false,
    };
  }

  let cursorId = node.parentId;
  const visited = new Set<string>([node.id]);
  while (cursorId !== undefined && !visited.has(cursorId)) {
    visited.add(cursorId);
    const parent = nodesById.get(cursorId);
    if (parent === undefined) {
      break;
    }
    const entry = roleEntriesByNodeId.get(parent.id);
    if (entry !== undefined) {
      return {
        effective: entry.permission,
        sourceNodePath: parent.path,
        inherited: true,
      };
    }
    cursorId = parent.parentId;
  }

  return {
    effective: "deny",
    sourceNodePath: "",
    inherited: true,
  };
}

export function formatSourceSummary(eff: EffectivePermission): string {
  switch (eff.sourceType) {
    case "owner":
      return "Team Owner (always manage)";
    case "member_override":
      return `Member override on ${eff.sourceNodePath || eff.nodePath}`;
    case "role_union": {
      const rolesText =
        eff.sourceRoleNames.length > 0
          ? eff.sourceRoleNames.join(", ")
          : "role";
      return `Role union (${rolesText}) from ${eff.sourceNodePath || eff.nodePath}`;
    }
    case "egalitarian":
      return "Egalitarian Day-0 mode";
    case "default_deny":
      return "Default fail-closed deny";
  }
}
