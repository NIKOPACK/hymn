import { useMemo, useState } from "react";
import type {
  AclEntry,
  AclMemberSummary,
  AclPermission,
  AclSubjectType,
  ManagedResource,
  ModelBudgetResponse,
  PermissionNode,
  TeamRole,
} from "../../api/types.ts";
import { BudgetRing } from "../../shared/ui/BudgetRing.tsx";
import {
  BanIcon,
  BoxIcon,
  CloseIcon,
  DatabaseIcon,
  EyeIcon,
  FolderIcon,
  GlobeIcon,
  LockIcon,
  PencilIcon,
  RotateCcwIcon,
  ServerIcon,
  ShieldIcon,
  TerminalIcon,
  UsersIcon,
} from "../../shared/ui/Icons.tsx";
import { resolveRoleNodePermission } from "./aclPermissions.ts";

export interface TopologySubject {
  key: string;
  subjectType: AclSubjectType;
  id: string;
  label: string;
  meta: string;
  hasOverrideDot: boolean;
}

interface ResourceTopologyCanvasProps {
  nodes: ReadonlyArray<PermissionNode>;
  roles: ReadonlyArray<TeamRole>;
  members: ReadonlyArray<AclMemberSummary>;
  entries: ReadonlyArray<AclEntry>;
  managedResources?: ReadonlyArray<ManagedResource>;
  budget?: ModelBudgetResponse | null;
  canManage: boolean;
  isSaving: boolean;
  onOpenResourceConsole?: (resource: ManagedResource) => void;
  onOpenShieldAudit?: () => void;
  onUpsertEntry: (params: {
    nodeId: string;
    subjectType: AclSubjectType;
    roleId?: string;
    memberId?: string;
    permission: AclPermission;
  }) => void;
  onDeleteEntry: (params: {
    nodeId: string;
    subjectType: AclSubjectType;
    roleId?: string;
    memberId?: string;
  }) => void;
}

interface TopologyLink {
  id: string;
  subjectIdx: number;
  resourceIdx: number;
  permission: AclPermission;
  inherited: boolean;
}

function strokeStyleForPermission(perm: AclPermission): {
  stroke: string;
  dashArray?: string;
  strokeWidth: number;
} {
  switch (perm) {
    case "read":
      return { stroke: "#a1a1aa", dashArray: "5 4", strokeWidth: 1.5 };
    case "use":
      return { stroke: "#34d399", strokeWidth: 1.75 };
    case "approve":
      return { stroke: "#fbbf24", dashArray: "2 3", strokeWidth: 1.75 };
    case "manage":
      return { stroke: "#f4f4f5", strokeWidth: 2 };
    default:
      return { stroke: "#52525b", dashArray: "2 4", strokeWidth: 1 };
  }
}

export function ResourceTopologyCanvas({
  nodes,
  roles,
  members,
  entries,
  managedResources = [],
  budget = null,
  canManage,
  isSaving,
  onOpenResourceConsole,
  onOpenShieldAudit,
  onUpsertEntry,
  onDeleteEntry,
}: ResourceTopologyCanvasProps) {
  const [armedSubject, setArmedSubject] = useState<TopologySubject | null>(null);
  const [draggingSubject, setDraggingSubject] = useState<TopologySubject | null>(
    null,
  );
  const [popoverTarget, setPopoverTarget] = useState<{
    subject: TopologySubject;
    node: PermissionNode;
  } | null>(null);

  const resourceNodes = useMemo(
    () =>
      nodes
        .filter((n) => n.path === "/team/resources" || n.path.startsWith("/team/resources/"))
        .sort((a, b) => a.path.localeCompare(b.path)),
    [nodes],
  );

  const nodesById = useMemo(
    () => new Map(nodes.map((n) => [n.id, n])),
    [nodes],
  );

  const resourceByNodePath = useMemo(() => {
    const map = new Map<string, ManagedResource>();
    for (const r of managedResources) {
      map.set(r.permissionNodePath, r);
    }
    return map;
  }, [managedResources]);

  const subjects: TopologySubject[] = useMemo(() => {
    const roleSubjects: TopologySubject[] = roles.map((r) => ({
      key: `role:${r.id}`,
      subjectType: "role",
      id: r.id,
      label: r.name,
      meta: `${String(r.memberCount)} members`,
      hasOverrideDot: false,
    }));
    const memberSubjects: TopologySubject[] = members.map((m) => ({
      key: `member:${m.id}`,
      subjectType: "member",
      id: m.id,
      label: m.displayName,
      meta: m.isOwner
        ? "Team Owner"
        : m.overrideCount > 0
          ? `${String(m.overrideCount)} overrides`
          : m.memberType,
      hasOverrideDot: m.overrideCount > 0,
    }));
    return [...roleSubjects, ...memberSubjects];
  }, [members, roles]);

  const roleEntriesByRoleId = useMemo(() => {
    const map = new Map<string, Map<string, AclEntry>>();
    for (const e of entries) {
      if (e.subjectType === "role" && e.roleId !== undefined) {
        const inner = map.get(e.roleId) ?? new Map<string, AclEntry>();
        inner.set(e.nodeId, e);
        map.set(e.roleId, inner);
      }
    }
    return map;
  }, [entries]);

  const memberEntryMap = useMemo(() => {
    const map = new Map<string, AclEntry>();
    for (const e of entries) {
      if (e.subjectType === "member" && e.memberId !== undefined) {
        map.set(`${e.memberId}:${e.nodeId}`, e);
      }
    }
    return map;
  }, [entries]);

  const links: TopologyLink[] = useMemo(() => {
    const out: TopologyLink[] = [];
    subjects.forEach((subj, sIdx) => {
      resourceNodes.forEach((resNode, rIdx) => {
        if (subj.subjectType === "role") {
          const roleMap =
            roleEntriesByRoleId.get(subj.id) ?? new Map<string, AclEntry>();
          const resolved = resolveRoleNodePermission(
            resNode,
            nodesById,
            roleMap,
          );
          if (resolved.effective !== "deny") {
            out.push({
              id: `${subj.key}->${resNode.id}`,
              subjectIdx: sIdx,
              resourceIdx: rIdx,
              permission: resolved.effective,
              inherited: resolved.inherited,
            });
          }
        } else {
          const direct = memberEntryMap.get(`${subj.id}:${resNode.id}`);
          if (direct !== undefined && direct.permission !== "deny") {
            out.push({
              id: `${subj.key}->${resNode.id}`,
              subjectIdx: sIdx,
              resourceIdx: rIdx,
              permission: direct.permission,
              inherited: false,
            });
          }
        }
      });
    });
    return out;
  }, [memberEntryMap, nodesById, resourceNodes, roleEntriesByRoleId, subjects]);

  const rowHeight = 52;
  const maxRows = Math.max(subjects.length, resourceNodes.length, 3);
  const svgHeight = Math.max(240, maxRows * rowHeight + 24);
  const shieldY = svgHeight / 2;

  const subjectCenterY = (idx: number) => idx * rowHeight + 34;
  const resourceCenterY = (idx: number) => idx * rowHeight + 34;

  const activeSubjectForHighlight = popoverTarget?.subject ?? armedSubject;

  const handleSelectResource = (node: PermissionNode) => {
    if (!canManage) {
      return;
    }
    const source = draggingSubject ?? armedSubject;
    if (source === null) {
      return;
    }
    setDraggingSubject(null);
    setArmedSubject(null);
    setPopoverTarget({ subject: source, node });
  };

  const hasExplicitEntry = (subject: TopologySubject, nodeId: string): boolean => {
    if (subject.subjectType === "role") {
      return roleEntriesByRoleId.get(subject.id)?.has(nodeId) ?? false;
    }
    return memberEntryMap.has(`${subject.id}:${nodeId}`);
  };

  return (
    <div
      className="space-y-3"
      onPointerUp={() => {
        if (draggingSubject !== null) {
          setDraggingSubject(null);
        }
      }}
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border border-zinc-800/80 bg-zinc-900/20 px-3 py-2 text-xs">
        <div className="flex flex-wrap items-center gap-4 text-zinc-400">
          <span className="inline-flex items-center gap-1.5">
            <span className="inline-block h-0 w-5 border-t border-dashed border-zinc-400" />
            <span>Read</span>
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="inline-block h-0 w-5 border-t-2 border-emerald-400" />
            <span>Write / Use</span>
          </span>
          <span className="inline-flex items-center gap-1.5">
            <LockIcon className="h-3.5 w-3.5 text-amber-400" />
            <span>Approve-gated</span>
          </span>
        </div>

        <span className="font-mono text-[11px] text-zinc-400">
          {canManage
            ? armedSubject !== null
              ? `Connecting ${armedSubject.label} — click a target resource node`
              : "Click or drag a subject on the left to a resource target on the right"
            : "Read-only topology view"}
        </span>
      </div>

      <div className="relative overflow-hidden border border-zinc-800/80 bg-zinc-950 p-4">
        <svg
          aria-hidden="true"
          viewBox={`0 0 900 ${String(svgHeight)}`}
          preserveAspectRatio="none"
          className="pointer-events-none absolute inset-0 h-full w-full"
        >
          {links.map((link) => {
            const y1 = subjectCenterY(link.subjectIdx);
            const y2 = resourceCenterY(link.resourceIdx);
            const style = strokeStyleForPermission(link.permission);
            const isDimmed =
              activeSubjectForHighlight !== null &&
              !link.id.startsWith(`${activeSubjectForHighlight.key}->`);
            const dLeft = `M 250 ${String(y1)} C 330 ${String(y1)}, 350 ${String(shieldY)}, 430 ${String(shieldY)}`;
            const dRight = `M 470 ${String(shieldY)} C 550 ${String(shieldY)}, 570 ${String(y2)}, 650 ${String(y2)}`;
            return (
              <g key={link.id} opacity={isDimmed ? 0.18 : link.inherited ? 0.6 : 0.9}>
                <path
                  d={dLeft}
                  fill="none"
                  stroke={style.stroke}
                  strokeWidth={style.strokeWidth}
                  strokeDasharray={style.dashArray}
                />
                <path
                  d={dRight}
                  fill="none"
                  stroke={style.stroke}
                  strokeWidth={style.strokeWidth}
                  strokeDasharray={style.dashArray}
                />
              </g>
            );
          })}
        </svg>

        <div className="relative z-10 grid grid-cols-1 gap-6 md:grid-cols-[minmax(0,1fr)_180px_minmax(0,1fr)]">
          {/* Left column: Roles & Members */}
          <div className="min-w-0 space-y-2">
            <div className="text-[11px] font-medium uppercase tracking-wider text-zinc-500">
              Subjects (Roles &amp; Members)
            </div>
            <ul className="space-y-2">
              {subjects.map((subj) => {
                const isArmed =
                  armedSubject?.key === subj.key ||
                  draggingSubject?.key === subj.key;
                return (
                  <li key={subj.key}>
                    <button
                      type="button"
                      disabled={!canManage}
                      aria-pressed={isArmed}
                      aria-label={`Connect subject ${subj.label}`}
                      onPointerDown={() => {
                        if (canManage) {
                          setDraggingSubject(subj);
                        }
                      }}
                      onClick={() => {
                        if (!canManage) {
                          return;
                        }
                        setPopoverTarget(null);
                        setArmedSubject((prev) =>
                          prev?.key === subj.key ? null : subj,
                        );
                      }}
                      className={`flex h-11 w-full items-center justify-between border px-3 text-left text-xs transition-colors ${
                        isArmed
                          ? "border-zinc-400 bg-zinc-800 text-zinc-50"
                          : "border-zinc-800 bg-zinc-900/80 text-zinc-200 hover:border-zinc-700"
                      } disabled:cursor-default`}
                    >
                      <span className="flex min-w-0 items-center gap-2">
                        <UsersIcon className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
                        <span className="truncate font-medium">
                          {subj.label}
                        </span>
                        {subj.hasOverrideDot && (
                          <span
                            title="Has personal overrides"
                            className="h-1.5 w-1.5 shrink-0 rounded-full bg-sky-400"
                          />
                        )}
                      </span>
                      <span className="ml-2 shrink-0 font-mono text-[11px] text-zinc-500">
                        {subj.meta}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          </div>

          {/* Center column: Zero-Secret Shield */}
          <div className="flex flex-col items-center justify-center py-4">
            <button
              type="button"
              onClick={() => {
                onOpenShieldAudit?.();
              }}
              className="flex w-full flex-col items-center border border-zinc-700 bg-zinc-900/90 px-3 py-4 text-center transition-colors hover:border-emerald-700"
            >
              <ShieldIcon className="h-6 w-6 text-emerald-400" />
              <span className="mt-2 text-xs font-semibold text-zinc-100">
                Zero-Secret Shield
              </span>
              <span className="mt-1 text-[11px] text-zinc-400">
                Credentials stay off workspaces
              </span>
              {budget !== null && budget.limitCents > 0 && (
                <div className="mt-2.5">
                  <BudgetRing
                    percentUsed={budget.percentUsed}
                    status={budget.status}
                    usedCents={budget.usedCents}
                    limitCents={budget.limitCents}
                    currentRpm={budget.currentRpm}
                    rpmLimit={budget.rpmLimit}
                  />
                </div>
              )}
              <span className="mt-2 font-mono text-[10px] text-emerald-400/90">
                Inspect proxy audit
              </span>
            </button>
          </div>

          {/* Right column: Resource Folders & Targets */}
          <div className="min-w-0 space-y-2">
            <div className="text-[11px] font-medium uppercase tracking-wider text-zinc-500">
              Resource Folders &amp; Targets
            </div>
            {resourceNodes.length === 0 ? (
              <p className="border border-zinc-800/70 bg-zinc-900/30 p-3 text-xs text-zinc-500">
                No resource nodes seeded yet.
              </p>
            ) : (
              <ul className="space-y-2">
                {resourceNodes.map((node) => {
                  const isTargetActive =
                    popoverTarget?.node.id === node.id;
                  const canConnect =
                    canManage &&
                    (armedSubject !== null || draggingSubject !== null);
                  const managed = resourceByNodePath.get(node.path);
                  return (
                    <li key={node.id} className="flex items-stretch gap-1">
                      <button
                        type="button"
                        disabled={!canConnect && managed === undefined}
                        aria-label={`Target resource ${node.path}`}
                        onPointerUp={() => {
                          if (draggingSubject !== null) {
                            handleSelectResource(node);
                          }
                        }}
                        onClick={() => {
                          if (canConnect) {
                            handleSelectResource(node);
                          } else if (managed !== undefined) {
                            onOpenResourceConsole?.(managed);
                          }
                        }}
                        className={`flex h-11 min-w-0 flex-1 items-center justify-between border px-3 text-left text-xs transition-colors ${
                          isTargetActive
                            ? "border-emerald-600 bg-emerald-950/30 text-zinc-50"
                            : canConnect || managed !== undefined
                              ? "border-zinc-700 bg-zinc-900/80 text-zinc-100 hover:border-zinc-500"
                              : "border-zinc-800 bg-zinc-900/70 text-zinc-300"
                        } disabled:cursor-default`}
                      >
                        <span className="flex min-w-0 items-center gap-2">
                          {managed?.kind === "ssh" ? (
                            <TerminalIcon className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
                          ) : managed?.kind === "sql" ? (
                            <DatabaseIcon className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
                          ) : managed?.kind === "container" ? (
                            <BoxIcon className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
                          ) : managed?.kind === "http_api" ? (
                            <GlobeIcon className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
                          ) : node.nodeKind === "resource" ? (
                            <ServerIcon className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
                          ) : (
                            <FolderIcon className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
                          )}
                          <span className="truncate font-medium">
                            {node.name}
                          </span>
                          {managed !== undefined && (
                            <span className="shrink-0 border border-zinc-700 bg-zinc-950 px-1 py-0.5 font-mono text-[10px] uppercase text-zinc-300">
                              {managed.kind}
                            </span>
                          )}
                        </span>
                        <span className="ml-2 truncate font-mono text-[11px] text-zinc-500">
                          {node.path}
                        </span>
                      </button>
                      {managed !== undefined && (
                        <button
                          type="button"
                          aria-label={`Open console for ${managed.name}`}
                          onClick={() => {
                            onOpenResourceConsole?.(managed);
                          }}
                          className="shrink-0 border border-zinc-800 bg-zinc-900/80 px-2 font-mono text-[11px] text-zinc-300 hover:border-zinc-600 hover:text-zinc-100"
                        >
                          Proxy
                        </button>
                      )}
                    </li>
                  );
                })}
              </ul>
            )}
          </div>
        </div>

        {popoverTarget !== null && (
          <div
            role="dialog"
            aria-label="Topology permission selector"
            className="mt-4 border border-zinc-700 bg-zinc-900 p-3 text-xs"
          >
            <div className="flex items-center justify-between border-b border-zinc-800 pb-2">
              <span className="font-medium text-zinc-100">
                Grant {popoverTarget.subject.label} on{" "}
                <span className="font-mono text-zinc-300">
                  {popoverTarget.node.path}
                </span>
              </span>
              <button
                type="button"
                aria-label="Close topology selector"
                onClick={() => {
                  setPopoverTarget(null);
                }}
                className="flex h-6 w-6 items-center justify-center text-zinc-400 hover:text-zinc-100"
              >
                <CloseIcon className="h-3.5 w-3.5" />
              </button>
            </div>

            <div className="mt-2.5 flex flex-wrap items-center gap-2">
              <button
                type="button"
                disabled={isSaving}
                onClick={() => {
                  onUpsertEntry({
                    nodeId: popoverTarget.node.id,
                    subjectType: popoverTarget.subject.subjectType,
                    ...(popoverTarget.subject.subjectType === "role"
                      ? { roleId: popoverTarget.subject.id }
                      : { memberId: popoverTarget.subject.id }),
                    permission: "read",
                  });
                  setPopoverTarget(null);
                }}
                className="inline-flex items-center gap-1.5 border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-zinc-200 hover:border-zinc-500"
              >
                <EyeIcon className="h-3.5 w-3.5" />
                <span>Read (dashed)</span>
              </button>

              <button
                type="button"
                disabled={isSaving}
                onClick={() => {
                  onUpsertEntry({
                    nodeId: popoverTarget.node.id,
                    subjectType: popoverTarget.subject.subjectType,
                    ...(popoverTarget.subject.subjectType === "role"
                      ? { roleId: popoverTarget.subject.id }
                      : { memberId: popoverTarget.subject.id }),
                    permission: "use",
                  });
                  setPopoverTarget(null);
                }}
                className="inline-flex items-center gap-1.5 border border-emerald-800 bg-emerald-950/40 px-2.5 py-1.5 text-emerald-200 hover:border-emerald-600"
              >
                <PencilIcon className="h-3.5 w-3.5" />
                <span>Write (solid)</span>
              </button>

              <button
                type="button"
                disabled={isSaving}
                onClick={() => {
                  onUpsertEntry({
                    nodeId: popoverTarget.node.id,
                    subjectType: popoverTarget.subject.subjectType,
                    ...(popoverTarget.subject.subjectType === "role"
                      ? { roleId: popoverTarget.subject.id }
                      : { memberId: popoverTarget.subject.id }),
                    permission: "approve",
                  });
                  setPopoverTarget(null);
                }}
                className="inline-flex items-center gap-1.5 border border-amber-800 bg-amber-950/40 px-2.5 py-1.5 text-amber-200 hover:border-amber-600"
              >
                <LockIcon className="h-3.5 w-3.5" />
                <span>Approve (locked)</span>
              </button>

              <button
                type="button"
                disabled={isSaving}
                onClick={() => {
                  onUpsertEntry({
                    nodeId: popoverTarget.node.id,
                    subjectType: popoverTarget.subject.subjectType,
                    ...(popoverTarget.subject.subjectType === "role"
                      ? { roleId: popoverTarget.subject.id }
                      : { memberId: popoverTarget.subject.id }),
                    permission: "deny",
                  });
                  setPopoverTarget(null);
                }}
                className="inline-flex items-center gap-1.5 border border-red-900/70 bg-red-950/30 px-2.5 py-1.5 text-red-200 hover:border-red-700"
              >
                <BanIcon className="h-3.5 w-3.5" />
                <span>Deny</span>
              </button>

              {hasExplicitEntry(
                popoverTarget.subject,
                popoverTarget.node.id,
              ) && (
                <button
                  type="button"
                  disabled={isSaving}
                  onClick={() => {
                    onDeleteEntry({
                      nodeId: popoverTarget.node.id,
                      subjectType: popoverTarget.subject.subjectType,
                      ...(popoverTarget.subject.subjectType === "role"
                        ? { roleId: popoverTarget.subject.id }
                        : { memberId: popoverTarget.subject.id }),
                    });
                    setPopoverTarget(null);
                  }}
                  className="inline-flex items-center gap-1.5 border border-zinc-800 px-2.5 py-1.5 text-zinc-400 hover:text-zinc-200"
                >
                  <RotateCcwIcon className="h-3.5 w-3.5" />
                  <span>Restore inherit</span>
                </button>
              )}
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
