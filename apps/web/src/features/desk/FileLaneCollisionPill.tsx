import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type SubmitEvent } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type {
  FileLaneCollisionResolutionStatus,
  PersonalWorkspace,
} from "../../api/types.ts";
import { useCloseFeatureModals } from "../../shared/hooks/useCloseFeatureModals.ts";
import { LockIcon, ZapIcon } from "../../shared/ui/Icons.tsx";

interface FileLaneCollisionPillProps {
  teamId: string;
  currentMemberId: string;
  currentMemberIsOwner: boolean;
  activeWorkspace?: PersonalWorkspace | undefined;
}

function parsePathsInput(raw: string): string[] {
  return raw
    .split(/[\n,]/)
    .map((s) => s.trim())
    .filter((s) => s !== "");
}

export function FileLaneCollisionPill({
  teamId,
  currentMemberId,
  currentMemberIsOwner,
  activeWorkspace,
}: FileLaneCollisionPillProps) {
  const queryClient = useQueryClient();
  const [open, setOpen] = useState(false);
  const [pathsRaw, setPathsRaw] = useState("src/pay/refund.ts");
  const [branchDraft, setBranchDraft] = useState("");
  const [ttlMinutes, setTtlMinutes] = useState("120");
  const [actionError, setActionError] = useState<string | null>(null);
  const [actionNotice, setActionNotice] = useState<string | null>(null);
  const [avoidancePrompts, setAvoidancePrompts] = useState<string[]>([]);

  useCloseFeatureModals(() => {
    setOpen(false);
  });

  const lanesQuery = useQuery({
    queryKey: ["file-lanes", teamId],
    refetchInterval: 3000,
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/file-lanes", {
        params: { path: { teamId } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load file lanes"),
        );
      }
      return res.data;
    },
  });

  const effectiveBranch =
    branchDraft.trim() !== ""
      ? branchDraft.trim()
      : activeWorkspace?.branchName ?? "feat/desk-work";

  const heartbeatMutation = useMutation({
    mutationFn: async () => {
      const paths = parsePathsInput(pathsRaw);
      if (paths.length === 0) {
        throw new Error("Enter at least one POSIX relative path or glob");
      }
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/file-lanes/heartbeat",
        {
          params: { path: { teamId } },
          body: {
            branchName: effectiveBranch,
            paths,
            harnessType: "claude_code",
            ...(activeWorkspace !== undefined
              ? { workspaceId: activeWorkspace.id }
              : {}),
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to send lane heartbeat"),
        );
      }
      return res.data;
    },
    onSuccess: (data) => {
      setActionError(null);
      setAvoidancePrompts(data.avoidancePrompts);
      setActionNotice(
        data.collisions.length > 0
          ? `${String(data.collisions.length)} collision(s) detected on ${data.claim.branchName}`
          : `Soft hot zone updated (${String(data.claim.paths.length)} path(s))`,
      );
      void queryClient.invalidateQueries({ queryKey: ["file-lanes", teamId] });
    },
    onError: (err) => {
      setActionNotice(null);
      setActionError(
        extractApiErrorMessage(err, "Failed to send lane heartbeat"),
      );
    },
  });

  const lockMutation = useMutation({
    mutationFn: async () => {
      const paths = parsePathsInput(pathsRaw);
      if (paths.length === 0) {
        throw new Error("Enter at least one POSIX relative path or glob");
      }
      const parsedTTL = Number.parseInt(ttlMinutes, 10);
      const res = await apiClient.PUT(
        "/api/v1/teams/{teamId}/file-lanes/lock",
        {
          params: { path: { teamId } },
          body: {
            branchName: effectiveBranch,
            paths,
            harnessType: "claude_code",
            ttlMinutes: Number.isNaN(parsedTTL) ? 120 : parsedTTL,
            ...(activeWorkspace !== undefined
              ? { workspaceId: activeWorkspace.id }
              : {}),
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to lock exclusive lane"),
        );
      }
      return res.data;
    },
    onSuccess: (data) => {
      setActionError(null);
      setAvoidancePrompts(data.avoidancePrompts);
      setActionNotice(`Exclusive hard lane locked on ${data.claim.branchName}`);
      void queryClient.invalidateQueries({ queryKey: ["file-lanes", teamId] });
    },
    onError: (err) => {
      setActionNotice(null);
      setActionError(
        extractApiErrorMessage(err, "Failed to lock exclusive lane"),
      );
    },
  });

  const releaseMutation = useMutation({
    mutationFn: async (claimId: string) => {
      const res = await apiClient.DELETE(
        "/api/v1/teams/{teamId}/file-lanes/{claimId}",
        {
          params: { path: { teamId, claimId } },
        },
      );
      if (!res.response.ok) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to release file lane"),
        );
      }
    },
    onSuccess: () => {
      setActionError(null);
      setActionNotice("File lane released");
      void queryClient.invalidateQueries({ queryKey: ["file-lanes", teamId] });
    },
    onError: (err) => {
      setActionNotice(null);
      setActionError(extractApiErrorMessage(err, "Failed to release file lane"));
    },
  });

  const resolveCollisionMutation = useMutation({
    mutationFn: async ({
      collisionId,
      status,
    }: {
      collisionId: string;
      status: FileLaneCollisionResolutionStatus;
    }) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/file-lanes/collisions/{collisionId}/resolve",
        {
          params: { path: { teamId, collisionId } },
          body: { status },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to update collision"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setActionError(null);
      void queryClient.invalidateQueries({ queryKey: ["file-lanes", teamId] });
    },
    onError: (err) => {
      setActionError(extractApiErrorMessage(err, "Failed to update collision"));
    },
  });

  const claims = lanesQuery.data?.claims ?? [];
  const collisions = lanesQuery.data?.collisions ?? [];
  const openCollisions = collisions.filter((c) => c.status === "open");
  const hasHardBlock = openCollisions.some((c) => c.severity === "hard_block");

  const dotClass = lanesQuery.isError
    ? "bg-red-400"
    : lanesQuery.isPending
      ? "bg-zinc-600"
      : hasHardBlock
        ? "bg-red-400"
        : openCollisions.length > 0
          ? "bg-amber-400"
          : "bg-zinc-500";

  return (
    <div className="relative">
      <button
        type="button"
        aria-expanded={open}
        aria-label="File lane collision guard"
        onClick={() => {
          setOpen((prev) => !prev);
        }}
        className={`inline-flex items-center gap-1.5 border px-2.5 py-1 hover:bg-zinc-900 ${
          hasHardBlock
            ? "border-red-900/70 text-red-200"
            : openCollisions.length > 0
              ? "border-amber-800/70 text-amber-200"
              : "border-zinc-800 text-zinc-300"
        }`}
      >
        <ZapIcon className="h-3.5 w-3.5" />
        <span
          className={`h-1.5 w-1.5 rounded-full ${dotClass}`}
          aria-hidden="true"
        />
        <span className="font-mono text-[11px] tabular-nums">
          {lanesQuery.isError
            ? "Lanes error"
            : lanesQuery.isPending
              ? "Lanes · checking"
              : openCollisions.length > 0
                ? `Lanes · ${String(openCollisions.length)}`
                : "Lanes · clear"}
        </span>
      </button>

      {open && (
        <div
          role="region"
          aria-label="File lane radar and locks"
          className="absolute left-0 top-full z-30 mt-1.5 w-96 border border-zinc-800 bg-zinc-950 p-3 text-xs text-zinc-200"
        >
          <div className="mb-2.5 flex items-center justify-between border-b border-zinc-800/80 pb-2">
            <span className="font-medium text-zinc-100">
              Live File-Lane Guardrails (F3.6)
            </span>
            <span className="font-mono text-[11px] tabular-nums text-zinc-400">
              {String(claims.length)} active · {String(openCollisions.length)} open
            </span>
          </div>

          {lanesQuery.isError ? (
            <p role="alert" className="mb-2 text-red-400">
              {extractApiErrorMessage(
                lanesQuery.error,
                "Failed to load file lanes",
              )}
            </p>
          ) : lanesQuery.isPending ? (
            <p className="mb-2 text-zinc-500">Loading active hot zones...</p>
          ) : (
            <div className="space-y-3">
              {collisions.length > 0 && (
                <div className="space-y-1.5">
                  <div className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                    Collisions
                  </div>
                  <ul className="max-h-40 space-y-1.5 overflow-y-auto">
                    {collisions.map((col) => (
                      <li
                        key={col.id}
                        className={`space-y-1 border p-2 ${
                          col.status !== "open"
                            ? "border-zinc-800/70 bg-zinc-900/20 text-zinc-400"
                            : col.severity === "hard_block"
                              ? "border-red-900/70 bg-red-950/20 text-red-200"
                              : "border-amber-900/70 bg-amber-950/20 text-amber-200"
                        }`}
                      >
                        <div className="flex items-center justify-between gap-2 font-mono text-[11px]">
                          <span className="truncate font-medium">
                            {col.path}
                          </span>
                          <span className="shrink-0 uppercase text-[10px]">
                            {col.severity} · {col.status}
                          </span>
                        </div>
                        <p className="font-mono text-[10px] text-zinc-400">
                          {col.activeMemberDisplayName} ({col.activeBranchName}) ↔{" "}
                          {col.collidingMemberDisplayName} (
                          {col.collidingBranchName})
                        </p>
                        {col.avoidanceHint !== "" && (
                          <p className="text-[11px] text-zinc-300">
                            {col.avoidanceHint}
                          </p>
                        )}
                        {col.status === "open" && (
                          <div className="flex items-center justify-end gap-1.5 pt-1">
                            <button
                              type="button"
                              disabled={resolveCollisionMutation.isPending}
                              onClick={() => {
                                resolveCollisionMutation.mutate({
                                  collisionId: col.id,
                                  status: "acknowledged",
                                });
                              }}
                              className="border border-zinc-700 px-2 py-0.5 text-[10px] text-zinc-200 hover:bg-zinc-900"
                            >
                              Acknowledge
                            </button>
                            <button
                              type="button"
                              disabled={resolveCollisionMutation.isPending}
                              onClick={() => {
                                resolveCollisionMutation.mutate({
                                  collisionId: col.id,
                                  status: "resolved",
                                });
                              }}
                              className="border border-zinc-700 bg-zinc-100 px-2 py-0.5 text-[10px] font-medium text-zinc-950 hover:bg-white"
                            >
                              Resolve
                            </button>
                          </div>
                        )}
                      </li>
                    ))}
                  </ul>
                </div>
              )}

              <div className="space-y-1.5">
                <div className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                  Team Hot Zones
                </div>
                {claims.length === 0 ? (
                  <p className="text-zinc-500">No active file-lane claims.</p>
                ) : (
                  <ul className="max-h-32 divide-y divide-zinc-900 overflow-y-auto border border-zinc-800/80">
                    {claims.map((claim) => {
                      const canRelease =
                        claim.memberId === currentMemberId ||
                        currentMemberIsOwner;
                      return (
                        <li
                          key={claim.id}
                          className="flex items-start justify-between gap-2 px-2 py-1.5"
                        >
                          <div className="min-w-0 space-y-0.5">
                            <div className="flex items-center gap-1.5 font-mono text-[11px]">
                              {claim.laneMode === "hard" && (
                                <LockIcon className="h-3 w-3 text-amber-300" />
                              )}
                              <span className="truncate text-zinc-100">
                                {claim.memberDisplayName} · {claim.branchName}
                              </span>
                              <span className="border border-zinc-800 px-1 text-[10px] uppercase text-zinc-400">
                                {claim.laneMode}
                              </span>
                            </div>
                            <p className="truncate font-mono text-[10px] text-zinc-400">
                              {claim.paths.join(", ")}
                            </p>
                          </div>
                          {canRelease && (
                            <button
                              type="button"
                              disabled={releaseMutation.isPending}
                              onClick={() => {
                                releaseMutation.mutate(claim.id);
                              }}
                              className="shrink-0 border border-zinc-800 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300 hover:border-red-900 hover:text-red-300"
                            >
                              Release
                            </button>
                          )}
                        </li>
                      );
                    })}
                  </ul>
                )}
              </div>
            </div>
          )}

          {avoidancePrompts.length > 0 && (
            <div className="mt-2.5 space-y-1 border border-amber-900/60 bg-amber-950/20 p-2 text-[11px] text-amber-200">
              {avoidancePrompts.map((prompt) => (
                <p key={prompt}>{prompt}</p>
              ))}
            </div>
          )}

          {actionError !== null && (
            <p role="alert" className="mt-2 text-[11px] text-red-400">
              {actionError}
            </p>
          )}
          {actionNotice !== null && (
            <p className="mt-2 text-[11px] text-emerald-400">{actionNotice}</p>
          )}

          <form
            className="mt-3 space-y-2 border-t border-zinc-800/80 pt-2.5"
            onSubmit={(e: SubmitEvent<HTMLFormElement>) => {
              e.preventDefault();
              heartbeatMutation.mutate();
            }}
          >
            <div className="grid grid-cols-3 gap-2">
              <div className="col-span-2">
                <label
                  htmlFor="file-lane-branch"
                  className="block text-[11px] text-zinc-400"
                >
                  Branch
                </label>
                <input
                  id="file-lane-branch"
                  value={branchDraft}
                  onChange={(e) => {
                    setBranchDraft(e.target.value);
                  }}
                  placeholder={activeWorkspace?.branchName ?? "feat/desk-work"}
                  className="mt-0.5 w-full border border-zinc-800 bg-zinc-900/60 px-2 py-1 font-mono text-[11px] text-zinc-100"
                />
              </div>
              <div>
                <label
                  htmlFor="file-lane-ttl"
                  className="block text-[11px] text-zinc-400"
                >
                  Lock TTL (m)
                </label>
                <input
                  id="file-lane-ttl"
                  type="number"
                  min={5}
                  max={1440}
                  value={ttlMinutes}
                  onChange={(e) => {
                    setTtlMinutes(e.target.value);
                  }}
                  className="mt-0.5 w-full border border-zinc-800 bg-zinc-900/60 px-2 py-1 font-mono text-[11px] tabular-nums text-zinc-100"
                />
              </div>
            </div>

            <div>
              <label
                htmlFor="file-lane-paths"
                className="block text-[11px] text-zinc-400"
              >
                Active paths / globs (comma or newline)
              </label>
              <textarea
                id="file-lane-paths"
                rows={2}
                value={pathsRaw}
                onChange={(e) => {
                  setPathsRaw(e.target.value);
                }}
                placeholder="src/pay/refund.ts, src/pay/**"
                className="mt-0.5 w-full border border-zinc-800 bg-zinc-900/60 px-2 py-1 font-mono text-[11px] text-zinc-100"
              />
            </div>

            <div className="flex items-center justify-end gap-2">
              <button
                type="submit"
                disabled={heartbeatMutation.isPending}
                className="border border-zinc-700 px-2.5 py-1 text-[11px] text-zinc-200 hover:bg-zinc-900 disabled:opacity-50"
              >
                {heartbeatMutation.isPending ? "Sending..." : "Send Heartbeat"}
              </button>
              <button
                type="button"
                disabled={lockMutation.isPending}
                onClick={() => {
                  lockMutation.mutate();
                }}
                className="inline-flex items-center gap-1 border border-zinc-200 bg-zinc-100 px-2.5 py-1 text-[11px] font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
              >
                <LockIcon className="h-3 w-3" />
                <span>{lockMutation.isPending ? "Locking..." : "Lock Lane"}</span>
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
