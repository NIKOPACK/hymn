import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import {
  hasCapability,
  type ApprovalPendingResponse,
  type ApprovalRequest,
  type ContainerProxyAction,
  type ContainerProxyActionResponse,
  type HTTPProxyMethod,
  type HTTPProxyResponse,
  type ManagedResource,
  type ProxyAuditLog,
  type SQLProxyQueryResponse,
  type SSHProxyExecResponse,
  type Team,
} from "../../api/types.ts";
import { formatCountdownMmSs } from "../../shared/time.ts";
import {
  CheckIcon,
  CloseIcon,
  LockIcon,
  PlayIcon,
  RefreshIcon,
  ShieldIcon,
  TrashIcon,
} from "../../shared/ui/Icons.tsx";

interface ResourceProxyDrawerProps {
  open: boolean;
  team: Team;
  resource: ManagedResource | null;
  canManage: boolean;
  onDeleteResource?: (resourceId: string) => void;
  isDeleting?: boolean;
  onClose: () => void;
}

function formatCell(val: unknown): string {
  if (val === null || val === undefined) {
    return "NULL";
  }
  if (typeof val === "string" || typeof val === "number" || typeof val === "boolean") {
    return String(val);
  }
  return JSON.stringify(val);
}

function isApprovalPendingResponse(
  data: unknown,
): data is ApprovalPendingResponse {
  return (
    typeof data === "object" &&
    data !== null &&
    "approvalRequest" in data
  );
}

function decisionBadgeClass(decision: ProxyAuditLog["decision"]): string {
  switch (decision) {
    case "allowed":
    case "approval_granted":
      return "border-emerald-800/70 bg-emerald-950/40 text-emerald-300";
    case "approval_required":
      return "border-amber-800/70 bg-amber-950/40 text-amber-300";
    case "source_unavailable":
      return "border-zinc-700 bg-zinc-900 text-zinc-300";
    default:
      return "border-red-900/70 bg-red-950/40 text-red-300";
  }
}

export function ResourceProxyDrawer({
  open,
  team,
  resource,
  canManage,
  onDeleteResource,
  isDeleting,
  onClose,
}: ResourceProxyDrawerProps) {
  const queryClient = useQueryClient();

  const [sshCmd, setSshCmd] = useState("uptime");
  const [sshResult, setSshResult] = useState<SSHProxyExecResponse | null>(null);

  const [sqlText, setSqlText] = useState("SELECT * FROM users");
  const [sqlResult, setSqlResult] = useState<SQLProxyQueryResponse | null>(null);

  const drawerResetKey = `${resource?.id ?? "none"}:${open ? "open" : "closed"}`;
  const [containerName, setContainerName] = useState("");
  const [containerAction, setContainerAction] =
    useState<ContainerProxyAction>("inspect_health");
  const [imageTagDraft, setImageTagDraft] = useState<{
    key: string;
    value: string;
  }>({ key: drawerResetKey, value: "" });
  const imageTag =
    imageTagDraft.key === drawerResetKey ? imageTagDraft.value : "";
  const [containerResult, setContainerResult] =
    useState<ContainerProxyActionResponse | null>(null);

  const [httpMethod, setHttpMethod] = useState<HTTPProxyMethod>("GET");
  const [httpPath, setHttpPath] = useState("/");
  const [httpBody, setHttpBody] = useState("");
  const [httpResult, setHttpResult] = useState<HTTPProxyResponse | null>(null);

  const [execError, setExecError] = useState<string | null>(null);
  const [pendingApprovalDraft, setPendingApprovalDraft] = useState<{
    key: string;
    approval: ApprovalRequest;
  } | null>(null);
  const [nowMs, setNowMs] = useState(() => Date.now());

  const sshEnabled = hasCapability(team, "ssh_secret_proxy");
  const sqlEnabled = hasCapability(team, "sql_secret_proxy");
  const containerEnabled = hasCapability(team, "container_action_proxy");
  const httpEnabled = hasCapability(team, "model_auth_core");
  const highRiskEnabled = hasCapability(team, "high_risk_approval");

  const activePendingApproval =
    pendingApprovalDraft !== null && pendingApprovalDraft.key === drawerResetKey
      ? pendingApprovalDraft.approval
      : null;

  const approvalStatusQuery = useQuery({
    queryKey: [
      "proxy-approval-status",
      team.id,
      activePendingApproval?.id ?? "",
    ],
    enabled:
      open &&
      highRiskEnabled &&
      activePendingApproval !== null &&
      (activePendingApproval.status === "pending" ||
        activePendingApproval.status === "approved"),
    queryFn: async () => {
      if (activePendingApproval === null) {
        return null;
      }
      const res = await apiClient.GET(
        "/api/v1/teams/{teamId}/approvals/{approvalId}",
        {
          params: {
            path: { teamId: team.id, approvalId: activePendingApproval.id },
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to refresh approval status"),
        );
      }
      return res.data;
    },
  });

  const liveApproval =
    approvalStatusQuery.data !== undefined && approvalStatusQuery.data !== null
      ? approvalStatusQuery.data
      : activePendingApproval;

  useEffect(() => {
    if (!open || liveApproval === null) {
      return;
    }
    if (liveApproval.status !== "pending" && liveApproval.status !== "approved") {
      return;
    }
    const timer = window.setInterval(() => {
      setNowMs(Date.now());
    }, 1000);
    return () => {
      window.clearInterval(timer);
    };
  }, [liveApproval, open]);

  const auditQuery = useQuery({
    queryKey: ["proxy-audit", team.id, resource?.id ?? "all"],
    enabled: open,
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/proxy-audit", {
        params: {
          path: { teamId: team.id },
          query: {
            limit: 25,
            ...(resource !== null ? { resourceId: resource.id } : {}),
          },
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load proxy audit logs"),
        );
      }
      return res.data.items;
    },
  });

  const invalidateAudit = () => {
    void queryClient.invalidateQueries({
      queryKey: ["proxy-audit", team.id],
    });
    void queryClient.invalidateQueries({
      queryKey: ["team-approvals", team.id],
    });
    void queryClient.invalidateQueries({
      queryKey: ["team-triage", team.id],
    });
  };

  const executeApprovedMutation = useMutation({
    mutationFn: async (approvalId: string) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/approvals/{approvalId}/execute",
        {
          params: { path: { teamId: team.id, approvalId } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to execute approved request"),
        );
      }
      return res.data;
    },
    onSuccess: (data) => {
      setExecError(null);
      setPendingApprovalDraft({
        key: drawerResetKey,
        approval: data.approval,
      });
      queryClient.setQueryData(
        ["proxy-approval-status", team.id, data.approval.id],
        data.approval,
      );
      if (data.sshResult !== undefined) {
        setSshResult(data.sshResult);
      }
      if (data.sqlResult !== undefined) {
        setSqlResult(data.sqlResult);
      }
      if (data.containerResult !== undefined) {
        setContainerResult(data.containerResult);
      }
      if (data.httpResult !== undefined) {
        setHttpResult(data.httpResult);
      }
      invalidateAudit();
    },
    onError: (err) => {
      setExecError(
        extractApiErrorMessage(err, "Failed to execute approved request"),
      );
      void approvalStatusQuery.refetch();
      invalidateAudit();
    },
  });

  const sshMutation = useMutation({
    mutationFn: async () => {
      if (resource === null) {
        throw new Error("No resource selected");
      }
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/resources/{resourceId}/ssh/exec",
        {
          params: { path: { teamId: team.id, resourceId: resource.id } },
          body: { command: sshCmd },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "SSH proxy execution failed"),
        );
      }
      if (res.response.status === 202 || isApprovalPendingResponse(res.data)) {
        return {
          kind: "pending" as const,
          pending: res.data as ApprovalPendingResponse,
        };
      }
      return { kind: "executed" as const, result: res.data };
    },
    onSuccess: (outcome) => {
      setExecError(null);
      if (outcome.kind === "pending") {
        setSshResult(null);
        setPendingApprovalDraft({
          key: drawerResetKey,
          approval: outcome.pending.approvalRequest,
        });
      } else {
        setPendingApprovalDraft(null);
        setSshResult(outcome.result);
      }
      invalidateAudit();
    },
    onError: (err) => {
      setSshResult(null);
      setExecError(extractApiErrorMessage(err, "SSH proxy execution failed"));
      invalidateAudit();
    },
  });

  const sqlMutation = useMutation({
    mutationFn: async () => {
      if (resource === null) {
        throw new Error("No resource selected");
      }
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/resources/{resourceId}/sql/query",
        {
          params: { path: { teamId: team.id, resourceId: resource.id } },
          body: { sql: sqlText },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "SQL proxy query failed"),
        );
      }
      if (res.response.status === 202 || isApprovalPendingResponse(res.data)) {
        return {
          kind: "pending" as const,
          pending: res.data as ApprovalPendingResponse,
        };
      }
      return { kind: "executed" as const, result: res.data };
    },
    onSuccess: (outcome) => {
      setExecError(null);
      if (outcome.kind === "pending") {
        setSqlResult(null);
        setPendingApprovalDraft({
          key: drawerResetKey,
          approval: outcome.pending.approvalRequest,
        });
      } else {
        setPendingApprovalDraft(null);
        setSqlResult(outcome.result);
      }
      invalidateAudit();
    },
    onError: (err) => {
      setSqlResult(null);
      setExecError(extractApiErrorMessage(err, "SQL proxy query failed"));
      invalidateAudit();
    },
  });

  const containerMutation = useMutation({
    mutationFn: async () => {
      if (resource === null) {
        throw new Error("No resource selected");
      }
      const chosenName =
        containerName.trim() !== ""
          ? containerName.trim()
          : (resource.policy.allowedContainers?.[0] ?? "");
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/resources/{resourceId}/container/action",
        {
          params: { path: { teamId: team.id, resourceId: resource.id } },
          body: {
            containerName: chosenName,
            action: containerAction,
            ...(containerAction === "rolling_update" && imageTag.trim() !== ""
              ? { imageTag: imageTag.trim() }
              : {}),
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Container proxy action failed"),
        );
      }
      if (res.response.status === 202 || isApprovalPendingResponse(res.data)) {
        return {
          kind: "pending" as const,
          pending: res.data as ApprovalPendingResponse,
        };
      }
      return { kind: "executed" as const, result: res.data };
    },
    onSuccess: (outcome) => {
      setExecError(null);
      if (outcome.kind === "pending") {
        setContainerResult(null);
        setPendingApprovalDraft({
          key: drawerResetKey,
          approval: outcome.pending.approvalRequest,
        });
      } else {
        setPendingApprovalDraft(null);
        setContainerResult(outcome.result);
      }
      invalidateAudit();
    },
    onError: (err) => {
      setContainerResult(null);
      setExecError(
        extractApiErrorMessage(err, "Container proxy action failed"),
      );
      invalidateAudit();
    },
  });

  const httpMutation = useMutation({
    mutationFn: async () => {
      if (resource === null) {
        throw new Error("No resource selected");
      }
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/resources/{resourceId}/http/proxy",
        {
          params: { path: { teamId: team.id, resourceId: resource.id } },
          body: {
            method: httpMethod,
            path: httpPath,
            ...(httpBody.trim() !== "" ? { body: httpBody } : {}),
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "HTTP proxy request failed"),
        );
      }
      if (res.response.status === 202 || isApprovalPendingResponse(res.data)) {
        return {
          kind: "pending" as const,
          pending: res.data as ApprovalPendingResponse,
        };
      }
      return { kind: "executed" as const, result: res.data };
    },
    onSuccess: (outcome) => {
      setExecError(null);
      if (outcome.kind === "pending") {
        setHttpResult(null);
        setPendingApprovalDraft({
          key: drawerResetKey,
          approval: outcome.pending.approvalRequest,
        });
      } else {
        setPendingApprovalDraft(null);
        setHttpResult(outcome.result);
      }
      invalidateAudit();
    },
    onError: (err) => {
      setHttpResult(null);
      setExecError(extractApiErrorMessage(err, "HTTP proxy request failed"));
      invalidateAudit();
    },
  });

  if (!open) {
    return null;
  }

  const effectiveContainer =
    containerName.trim() !== ""
      ? containerName
      : (resource?.policy.allowedContainers?.[0] ?? "");

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={
        resource !== null
          ? `Resource proxy console for ${resource.name}`
          : "Zero-Secret Shield audit log"
      }
      className="fixed inset-0 z-50 flex justify-end bg-black/55"
      onClick={onClose}
    >
      <div
        className="flex h-full w-full max-w-2xl flex-col border-l border-zinc-800 bg-zinc-950 text-zinc-100"
        onClick={(e) => {
          e.stopPropagation();
        }}
      >
        <header className="flex items-center justify-between border-b border-zinc-800/80 px-5 py-3.5">
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <ShieldIcon className="h-4 w-4 shrink-0 text-emerald-400" />
              <h2 className="truncate text-[15px] font-semibold text-zinc-100">
                {resource !== null ? resource.name : "Zero-Secret Shield Audit"}
              </h2>
              {resource !== null && (
                <span className="border border-zinc-700 bg-zinc-900 px-1.5 py-0.5 font-mono text-[11px] uppercase text-zinc-300">
                  {resource.kind}
                </span>
              )}
            </div>
            <p className="mt-0.5 truncate font-mono text-[11px] text-zinc-400">
              {resource !== null
                ? `${resource.permissionNodePath} · ${resource.hasSecret ? "sealed secret stored" : "no stored secret"}`
                : `${team.name} · live proxy execution & policy audit stream`}
            </p>
          </div>

          <div className="flex items-center gap-1.5">
            {resource !== null && canManage && onDeleteResource !== undefined && (
              <button
                type="button"
                disabled={isDeleting}
                aria-label={`Delete resource ${resource.name}`}
                onClick={() => {
                  onDeleteResource(resource.id);
                }}
                className="inline-flex items-center gap-1 border border-red-900/60 px-2 py-1 text-xs text-red-300 hover:bg-red-950/30 disabled:opacity-50"
              >
                <TrashIcon className="h-3.5 w-3.5" />
                <span>Delete</span>
              </button>
            )}
            <button
              type="button"
              aria-label="Close resource proxy drawer"
              onClick={onClose}
              className="flex h-7 w-7 items-center justify-center text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100"
            >
              <CloseIcon className="h-4 w-4" />
            </button>
          </div>
        </header>

        <div className="flex-1 space-y-5 overflow-y-auto px-5 py-4 text-xs">
          {resource !== null && (
            <section className="space-y-3 border border-zinc-800/80 bg-zinc-900/20 p-3.5">
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800/70 pb-2">
                <span className="font-medium text-zinc-200">
                  Controlled Execution Console
                </span>
                <span className="inline-flex items-center gap-1 font-mono text-[11px] text-zinc-400">
                  <LockIcon className="h-3 w-3 text-emerald-400" />
                  <span>Zero-Secret Physical Isolation</span>
                </span>
              </div>

              <div className="grid grid-cols-2 gap-2 font-mono text-[11px] text-zinc-400">
                {resource.targetHost !== "" && (
                  <div>
                    target:{" "}
                    <span className="text-zinc-200">
                      {resource.targetUser !== ""
                        ? `${resource.targetUser}@`
                        : ""}
                      {resource.targetHost}
                      {resource.targetPort > 0
                        ? `:${String(resource.targetPort)}`
                        : ""}
                    </span>
                  </div>
                )}
                {resource.targetDatabase !== "" && (
                  <div>
                    database:{" "}
                    <span className="text-zinc-200">
                      {resource.targetDatabase}
                    </span>
                  </div>
                )}
                {resource.baseUrl !== "" && (
                  <div className="col-span-2 truncate">
                    baseUrl:{" "}
                    <span className="text-zinc-200">{resource.baseUrl}</span>
                  </div>
                )}
                {resource.hostKeyFingerprint !== "" && (
                  <div className="col-span-2 truncate">
                    hostKey:{" "}
                    <span className="text-zinc-200">
                      {resource.hostKeyFingerprint}
                    </span>
                  </div>
                )}
              </div>

              {/* SSH Console */}
              {resource.kind === "ssh" &&
                (!sshEnabled ? (
                  <p className="border border-zinc-800 bg-zinc-950 px-3 py-2 text-zinc-400">
                    Enable <span className="font-mono">ssh_secret_proxy</span> in
                    Capability Blocks to run commands.
                  </p>
                ) : (
                  <form
                    className="space-y-2"
                    onSubmit={(e) => {
                      e.preventDefault();
                      sshMutation.mutate();
                    }}
                  >
                    <label htmlFor="ssh-proxy-cmd" className="block text-zinc-400">
                      Command (metacharacters &amp; destructive ops blocked)
                    </label>
                    <div className="flex gap-2">
                      <input
                        id="ssh-proxy-cmd"
                        type="text"
                        value={sshCmd}
                        onChange={(e) => {
                          setSshCmd(e.target.value);
                        }}
                        className="min-w-0 flex-1 border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-zinc-100"
                      />
                      <button
                        type="submit"
                        disabled={sshMutation.isPending}
                        className="inline-flex items-center gap-1.5 border border-zinc-700 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                      >
                        <PlayIcon className="h-3.5 w-3.5" />
                        <span>{sshMutation.isPending ? "Running..." : "Run SSH"}</span>
                      </button>
                    </div>
                  </form>
                ))}

              {/* SQL Console */}
              {resource.kind === "sql" &&
                (!sqlEnabled ? (
                  <p className="border border-zinc-800 bg-zinc-950 px-3 py-2 text-zinc-400">
                    Enable <span className="font-mono">sql_secret_proxy</span> in
                    Capability Blocks to run AST-checked queries.
                  </p>
                ) : (
                  <form
                    className="space-y-2"
                    onSubmit={(e) => {
                      e.preventDefault();
                      sqlMutation.mutate();
                    }}
                  >
                    <label htmlFor="sql-proxy-input" className="block text-zinc-400">
                      SQL query (AST-validated · LIMIT clamped · columns masked)
                    </label>
                    <textarea
                      id="sql-proxy-input"
                      rows={3}
                      value={sqlText}
                      onChange={(e) => {
                        setSqlText(e.target.value);
                      }}
                      className="w-full border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-zinc-100"
                    />
                    <div className="flex justify-end">
                      <button
                        type="submit"
                        disabled={sqlMutation.isPending}
                        className="inline-flex items-center gap-1.5 border border-zinc-700 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                      >
                        <PlayIcon className="h-3.5 w-3.5" />
                        <span>{sqlMutation.isPending ? "Querying..." : "Run SQL"}</span>
                      </button>
                    </div>
                  </form>
                ))}

              {/* Container Console */}
              {resource.kind === "container" &&
                (!containerEnabled ? (
                  <p className="border border-zinc-800 bg-zinc-950 px-3 py-2 text-zinc-400">
                    Enable{" "}
                    <span className="font-mono">container_action_proxy</span> in
                    Capability Blocks to control containers.
                  </p>
                ) : (
                  <form
                    className="space-y-2"
                    onSubmit={(e) => {
                      e.preventDefault();
                      containerMutation.mutate();
                    }}
                  >
                    <div className="grid grid-cols-2 gap-2">
                      <div>
                        <label htmlFor="ctr-name" className="block text-zinc-400">
                          Container name
                        </label>
                        <input
                          id="ctr-name"
                          type="text"
                          value={effectiveContainer}
                          onChange={(e) => {
                            setContainerName(e.target.value);
                          }}
                          placeholder="web-staging"
                          className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-zinc-100"
                        />
                      </div>
                      <div>
                        <label htmlFor="ctr-action" className="block text-zinc-400">
                          Action
                        </label>
                        <select
                          id="ctr-action"
                          value={containerAction}
                          onChange={(e) => {
                            setContainerAction(
                              e.target.value as ContainerProxyAction,
                            );
                          }}
                          className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-zinc-100"
                        >
                          <option value="inspect_health">inspect_health</option>
                          <option value="logs">logs</option>
                          <option value="restart">restart</option>
                          <option value="rolling_update">rolling_update</option>
                        </select>
                      </div>
                    </div>
                    {containerAction === "rolling_update" && (
                      <div>
                        <label
                          htmlFor="ctr-image-tag"
                          className="block text-zinc-400"
                        >
                          Image Tag
                        </label>
                        <input
                          id="ctr-image-tag"
                          type="text"
                          value={imageTag}
                          onChange={(e) => {
                            setImageTagDraft({
                              key: drawerResetKey,
                              value: e.target.value,
                            });
                          }}
                          placeholder="e.g. ghcr.io/org/app:v2"
                          className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-zinc-100"
                        />
                      </div>
                    )}
                    <div className="flex justify-end">
                      <button
                        type="submit"
                        disabled={
                          containerMutation.isPending ||
                          (containerAction === "rolling_update" &&
                            imageTag.trim() === "")
                        }
                        className="inline-flex items-center gap-1.5 border border-zinc-700 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                      >
                        <PlayIcon className="h-3.5 w-3.5" />
                        <span>
                          {containerMutation.isPending
                            ? "Running..."
                            : "Run action"}
                        </span>
                      </button>
                    </div>
                  </form>
                ))}

              {/* HTTP API Console */}
              {resource.kind === "http_api" &&
                (!httpEnabled ? (
                  <p className="border border-zinc-800 bg-zinc-950 px-3 py-2 text-zinc-400">
                    Enable <span className="font-mono">model_auth_core</span> in
                    Capability Blocks to use HTTP API proxy.
                  </p>
                ) : (
                  <form
                    className="space-y-2"
                    onSubmit={(e) => {
                      e.preventDefault();
                      httpMutation.mutate();
                    }}
                  >
                    <div className="flex gap-2">
                      <select
                        aria-label="HTTP method"
                        value={httpMethod}
                        onChange={(e) => {
                          setHttpMethod(e.target.value as HTTPProxyMethod);
                        }}
                        className="border border-zinc-800 bg-zinc-950 px-2 py-1.5 font-mono text-zinc-100"
                      >
                        {(
                          ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"] as const
                        ).map((m) => (
                          <option key={m} value={m}>
                            {m}
                          </option>
                        ))}
                      </select>
                      <input
                        aria-label="Relative path"
                        type="text"
                        value={httpPath}
                        onChange={(e) => {
                          setHttpPath(e.target.value);
                        }}
                        placeholder="/v1/status"
                        className="min-w-0 flex-1 border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-zinc-100"
                      />
                      <button
                        type="submit"
                        disabled={httpMutation.isPending}
                        className="inline-flex items-center gap-1.5 border border-zinc-700 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                      >
                        <PlayIcon className="h-3.5 w-3.5" />
                        <span>Send</span>
                      </button>
                    </div>
                    {httpMethod !== "GET" && httpMethod !== "HEAD" && (
                      <textarea
                        aria-label="HTTP request body"
                        rows={2}
                        value={httpBody}
                        onChange={(e) => {
                          setHttpBody(e.target.value);
                        }}
                        placeholder='{"key":"value"}'
                        className="w-full border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-zinc-100"
                      />
                    )}
                  </form>
                ))}

              {liveApproval !== null && (
                <div
                  role="status"
                  className="space-y-2 border border-amber-800/70 bg-amber-950/20 p-3 text-xs"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-1.5 font-medium text-amber-300">
                      <LockIcon className="h-3.5 w-3.5" />
                      <span>Approval ticket: {liveApproval.status}</span>
                    </div>
                    <div className="flex items-center gap-2">
                      {(liveApproval.status === "pending" ||
                        liveApproval.status === "approved") && (
                        <span className="font-mono text-[11px] tabular-nums text-amber-300">
                          {formatCountdownMmSs(liveApproval.expiresAt, nowMs).label}
                        </span>
                      )}
                      <button
                        type="button"
                        onClick={() => {
                          void approvalStatusQuery.refetch();
                        }}
                        className="border border-zinc-800 bg-zinc-950 px-2 py-0.5 font-mono text-[11px] text-zinc-300 hover:bg-zinc-900"
                      >
                        Refresh status
                      </button>
                    </div>
                  </div>
                  <div className="font-mono text-[11px] text-zinc-400">
                    {liveApproval.id} · {liveApproval.actionSummary}
                  </div>
                  {approvalStatusQuery.isError && (
                    <p
                      role="alert"
                      className="border border-red-900/70 bg-red-950/30 px-2 py-1 text-[11px] text-red-300"
                    >
                      {extractApiErrorMessage(
                        approvalStatusQuery.error,
                        "Failed to refresh approval status",
                      )}
                    </p>
                  )}
                  {liveApproval.status === "approved" && liveApproval.canExecute && (
                    <div className="flex justify-end">
                      <button
                        type="button"
                        disabled={
                          executeApprovedMutation.isPending ||
                          approvalStatusQuery.isError
                        }
                        onClick={() => {
                          executeApprovedMutation.mutate(liveApproval.id);
                        }}
                        className="inline-flex items-center gap-1 border border-emerald-700/80 bg-emerald-950/50 px-2.5 py-1 text-[11px] font-medium text-emerald-200 hover:bg-emerald-900/50 disabled:opacity-50"
                      >
                        <CheckIcon className="h-3 w-3" />
                        <span>
                          {executeApprovedMutation.isPending
                            ? "Executing..."
                            : "Execute Approved"}
                        </span>
                      </button>
                    </div>
                  )}
                </div>
              )}

              {execError !== null && (
                <div
                  role="alert"
                  className="border border-red-900/70 bg-red-950/30 px-3 py-2 font-mono text-red-300"
                >
                  {execError}
                </div>
              )}

              {sshResult !== null && (
                <div className="space-y-1 border border-zinc-800 bg-zinc-950 p-2.5 font-mono text-[11px]">
                  <div className="flex justify-between text-zinc-400">
                    <span>
                      {sshResult.actionClass} · exit {String(sshResult.exitCode)}
                    </span>
                    <span className="tabular-nums">
                      {String(sshResult.durationMs)}ms
                    </span>
                  </div>
                  {sshResult.stdout !== "" && (
                    <pre className="whitespace-pre-wrap text-zinc-200">
                      {sshResult.stdout}
                    </pre>
                  )}
                  {sshResult.stderr !== "" && (
                    <pre className="whitespace-pre-wrap text-red-300">
                      {sshResult.stderr}
                    </pre>
                  )}
                </div>
              )}

              {sqlResult !== null && (
                <div className="space-y-2 border border-zinc-800 bg-zinc-950 p-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-2 font-mono text-[11px] text-zinc-400">
                    <span>
                      rewritten:{" "}
                      <span className="text-emerald-300">
                        {sqlResult.rewrittenSql}
                      </span>
                    </span>
                    <span className="tabular-nums">
                      {String(sqlResult.rowCount)} rows ·{" "}
                      {String(sqlResult.durationMs)}ms
                    </span>
                  </div>
                  {sqlResult.maskedColumns.length > 0 && (
                    <div className="flex flex-wrap items-center gap-1 font-mono text-[11px]">
                      <span className="text-zinc-500">masked:</span>
                      {sqlResult.maskedColumns.map((col) => (
                        <span
                          key={col}
                          className="border border-amber-800/70 bg-amber-950/30 px-1.5 py-0.5 text-amber-300"
                        >
                          {col}
                        </span>
                      ))}
                    </div>
                  )}
                  {sqlResult.columns.length > 0 && (
                    <div className="overflow-x-auto border border-zinc-800">
                      <table className="w-full border-collapse font-mono text-[11px]">
                        <thead>
                          <tr className="border-b border-zinc-800 bg-zinc-900/60 text-left text-zinc-300">
                            {sqlResult.columns.map((c) => (
                              <th key={c} className="px-2 py-1">
                                {c}
                              </th>
                            ))}
                          </tr>
                        </thead>
                        <tbody>
                          {sqlResult.rows.map((row, rIdx) => (
                            <tr
                              key={rIdx}
                              className="border-b border-zinc-900 text-zinc-200"
                            >
                              {row.map((cell, cIdx) => (
                                <td key={cIdx} className="px-2 py-1 tabular-nums">
                                  {formatCell(cell)}
                                </td>
                              ))}
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                </div>
              )}

              {containerResult !== null && (
                <div className="space-y-1 border border-zinc-800 bg-zinc-950 p-2.5 font-mono text-[11px]">
                  <div className="flex justify-between text-zinc-400">
                    <span>
                      {containerResult.containerName} · {containerResult.action}{" "}
                      · {containerResult.status}
                    </span>
                    <span className="tabular-nums">
                      {String(containerResult.durationMs)}ms
                    </span>
                  </div>
                  <pre className="whitespace-pre-wrap text-zinc-200">
                    {containerResult.output}
                  </pre>
                </div>
              )}

              {httpResult !== null && (
                <div className="space-y-1 border border-zinc-800 bg-zinc-950 p-2.5 font-mono text-[11px]">
                  <div className="flex justify-between text-zinc-400">
                    <span>
                      {httpResult.method} {httpResult.path} →{" "}
                      {String(httpResult.statusCode)}
                    </span>
                    <span className="tabular-nums">
                      {String(httpResult.durationMs)}ms
                    </span>
                  </div>
                  <pre className="whitespace-pre-wrap text-zinc-200">
                    {httpResult.body}
                  </pre>
                </div>
              )}
            </section>
          )}

          {/* Proxy Audit Log Table */}
          <section className="space-y-2">
            <div className="flex items-center justify-between border-b border-zinc-800/80 pb-2">
              <span className="font-medium text-zinc-200">
                Proxy &amp; Policy Audit Log
              </span>
              <button
                type="button"
                onClick={() => {
                  void auditQuery.refetch();
                }}
                className="inline-flex items-center gap-1 border border-zinc-800 px-2 py-0.5 text-[11px] text-zinc-300 hover:bg-zinc-900"
              >
                <RefreshIcon className="h-3 w-3" />
                <span>Refresh</span>
              </button>
            </div>

            {auditQuery.isPending ? (
              <p className="text-zinc-500">Loading audit logs...</p>
            ) : auditQuery.isError ? (
              <p role="alert" className="text-red-400">
                {extractApiErrorMessage(
                  auditQuery.error,
                  "Failed to load audit logs",
                )}
              </p>
            ) : auditQuery.data.length === 0 ? (
              <p className="text-zinc-500">
                No proxy decisions recorded yet.
              </p>
            ) : (
              <ul className="divide-y divide-zinc-900 border border-zinc-800/80 bg-zinc-900/15">
                {auditQuery.data.map((entry) => (
                  <li key={entry.id} className="space-y-1 px-3 py-2">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex items-center gap-2">
                        <span className="font-mono text-[11px] uppercase text-zinc-400">
                          {entry.kind}
                        </span>
                        <span className="font-mono text-[11px] text-zinc-300">
                          {entry.action}
                        </span>
                        <span
                          className={`border px-1.5 py-0.5 font-mono text-[10px] ${decisionBadgeClass(entry.decision)}`}
                        >
                          {entry.decision}
                        </span>
                      </div>
                      <span className="font-mono text-[11px] tabular-nums text-zinc-500">
                        {String(entry.durationMs)}ms
                      </span>
                    </div>
                    {entry.requestSummary !== "" && (
                      <div className="truncate font-mono text-[11px] text-zinc-300">
                        {entry.requestSummary}
                      </div>
                    )}
                    {entry.rewrittenSummary !== "" &&
                      entry.rewrittenSummary !== entry.requestSummary && (
                        <div className="truncate font-mono text-[11px] text-emerald-400/90">
                          rewritten: {entry.rewrittenSummary}
                        </div>
                      )}
                    {entry.errorMessage !== "" && (
                      <div className="truncate font-mono text-[11px] text-red-400">
                        {entry.errorMessage}
                      </div>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </section>
        </div>
      </div>
    </div>
  );
}
