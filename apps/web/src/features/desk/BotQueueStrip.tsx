import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type { AsyncAgentJobStatus } from "../../api/types.ts";
import {
  BotIcon,
  ExternalLinkIcon,
  GitBranchIcon,
  PlayIcon,
  SquareIcon,
} from "../../shared/ui/Icons.tsx";
import { safeHttpUrl } from "../../shared/url.ts";

const JOB_STATUS_DOT: Record<AsyncAgentJobStatus, string> = {
  queued: "bg-amber-400",
  running: "bg-emerald-400",
  validating_pr: "bg-emerald-300",
  pr_opened: "bg-zinc-400",
  conflict_handoff: "bg-red-400",
  cancelled: "bg-zinc-600",
  failed: "bg-red-500",
};

interface BotQueueStripProps {
  teamId: string;
}

export function BotQueueStrip({ teamId }: BotQueueStripProps) {
  const queryClient = useQueryClient();
  const [actionError, setActionError] = useState<string | null>(null);

  const botJobsQuery = useQuery({
    queryKey: ["bot-jobs", teamId],
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/bot-jobs", {
        params: { path: { teamId } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load bot queue"),
        );
      }
      return res.data.items;
    },
  });

  const startJobMutation = useMutation({
    mutationFn: async (jobId: string) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/bot-jobs/{jobId}/start",
        {
          params: { path: { teamId, jobId } },
          body: {},
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to start bot job"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setActionError(null);
      void queryClient.invalidateQueries({ queryKey: ["bot-jobs", teamId] });
      void queryClient.invalidateQueries({ queryKey: ["team-bots", teamId] });
      void queryClient.invalidateQueries({ queryKey: ["file-lanes", teamId] });
    },
    onError: (err) => {
      setActionError(extractApiErrorMessage(err, "Failed to start bot job"));
    },
  });

  const stopJobMutation = useMutation({
    mutationFn: async (jobId: string) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/bot-jobs/{jobId}/stop",
        {
          params: { path: { teamId, jobId } },
          body: { reason: "stopped from My Desk" },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to stop bot job"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setActionError(null);
      void queryClient.invalidateQueries({ queryKey: ["bot-jobs", teamId] });
      void queryClient.invalidateQueries({ queryKey: ["team-bots", teamId] });
      void queryClient.invalidateQueries({ queryKey: ["file-lanes", teamId] });
    },
    onError: (err) => {
      setActionError(extractApiErrorMessage(err, "Failed to stop bot job"));
    },
  });

  const jobs = botJobsQuery.data ?? [];

  return (
    <section
      aria-label="Bot Queue"
      className="space-y-2 border border-zinc-800/80 bg-zinc-900/20 p-3.5 text-xs"
    >
      <div className="flex items-center justify-between border-b border-zinc-800/70 pb-2">
        <div className="flex items-center gap-2">
          <BotIcon className="h-3.5 w-3.5 text-zinc-300" />
          <span className="font-medium text-zinc-200">Bot Queue (F8.1)</span>
        </div>
        <span className="font-mono text-[11px] tabular-nums text-zinc-500">
          {String(jobs.length)} job(s)
        </span>
      </div>

      {actionError !== null && (
        <p
          role="alert"
          className="border border-red-900/70 bg-red-950/30 px-2.5 py-1.5 text-xs text-red-300"
        >
          {actionError}
        </p>
      )}

      {botJobsQuery.isPending ? (
        <p className="text-zinc-500">Loading bot queue...</p>
      ) : botJobsQuery.isError ? (
        <p role="alert" className="text-red-400">
          {extractApiErrorMessage(
            botJobsQuery.error,
            "Failed to load bot queue",
          )}
        </p>
      ) : jobs.length === 0 ? (
        <p className="text-zinc-500">
          No queued or active bot jobs. Assign a task card with @Bot in Tasks.
        </p>
      ) : (
        <ul className="divide-y divide-zinc-800/70">
          {jobs.map((job) => {
            const safePrUrl = safeHttpUrl(job.prUrl);
            return (
              <li
                key={job.id}
                className="flex flex-wrap items-center justify-between gap-2 py-2"
              >
                <div className="min-w-0 space-y-0.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <BotIcon className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
                    <span
                      className={`h-1.5 w-1.5 shrink-0 rounded-full ${JOB_STATUS_DOT[job.status]}`}
                      aria-label={`Job status ${job.status}`}
                    />
                    {job.queuePosition > 0 && (
                      <span className="font-mono text-[11px] tabular-nums text-zinc-200">
                        #{String(job.queuePosition)}
                      </span>
                    )}
                    <span className="truncate font-medium text-zinc-100">
                      {job.title}
                    </span>
                    <span className="font-mono text-[11px] text-zinc-400">
                      {job.botDisplayName} · {job.status}
                    </span>
                  </div>

                  <div className="flex flex-wrap items-center gap-2 font-mono text-[11px] text-zinc-500">
                    {job.workingBranch !== "" && (
                      <span className="inline-flex items-center gap-1">
                        <GitBranchIcon className="h-3 w-3" />
                        <span>{job.workingBranch}</span>
                      </span>
                    )}
                    {job.blockedReason !== "" && (
                      <span className="text-amber-300">
                        blocked: {job.blockedReason}
                      </span>
                    )}
                    {job.status === "conflict_handoff" && (
                      <span className="text-amber-300">
                        Conflict snapshot frozen to Triage Inbox
                      </span>
                    )}
                    {safePrUrl !== null && (
                      <a
                        href={safePrUrl}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1 text-zinc-300 hover:text-white"
                      >
                        <ExternalLinkIcon className="h-3 w-3" />
                        <span>PR #{String(job.prNumber)}</span>
                      </a>
                    )}
                  </div>
                </div>

                <div className="flex shrink-0 items-center gap-1.5">
                  {job.status === "queued" && (
                    <button
                      type="button"
                      aria-label={`Start bot job ${job.title}`}
                      disabled={startJobMutation.isPending}
                      onClick={() => {
                        startJobMutation.mutate(job.id);
                      }}
                      className="inline-flex items-center gap-1 border border-zinc-700 bg-zinc-100 px-2 py-0.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                    >
                      <PlayIcon className="h-3 w-3" />
                      <span>Start</span>
                    </button>
                  )}
                  {(job.status === "queued" ||
                    job.status === "running" ||
                    job.status === "validating_pr") && (
                    <button
                      type="button"
                      aria-label={`Stop bot job ${job.title}`}
                      disabled={stopJobMutation.isPending}
                      onClick={() => {
                        stopJobMutation.mutate(job.id);
                      }}
                      className="inline-flex items-center gap-1 border border-zinc-800 px-2 py-0.5 text-zinc-200 hover:border-red-800 hover:text-red-300 disabled:opacity-50"
                    >
                      <SquareIcon className="h-3 w-3" />
                      <span>Stop</span>
                    </button>
                  )}
                </div>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}
