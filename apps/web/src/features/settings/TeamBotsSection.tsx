import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type SubmitEvent } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type {
  BotHarnessType,
  TeamBotProfile,
  TeamBotStatus,
} from "../../api/types.ts";
import {
  BotIcon,
  PauseIcon,
  PlayIcon,
  PlusIcon,
  TrashIcon,
} from "../../shared/ui/Icons.tsx";

const BOT_STATUS_DOT: Record<TeamBotStatus, string> = {
  idle: "bg-zinc-400",
  running: "bg-emerald-400",
  paused: "bg-amber-400",
};

interface TeamBotsSectionProps {
  teamId: string;
  isOwner: boolean;
  canManage?: boolean;
}

export function TeamBotsSection({
  teamId,
  isOwner,
  canManage,
}: TeamBotsSectionProps) {
  const canManageBots = canManage ?? isOwner;
  const queryClient = useQueryClient();
  const [displayName, setDisplayName] = useState("");
  const [slug, setSlug] = useState("");
  const [harnessType, setHarnessType] = useState<BotHarnessType>("claude_code");
  const [modelId, setModelId] = useState("claude-sonnet-4");
  const [budgetCents, setBudgetCents] = useState("0");
  const [maxConcurrent, setMaxConcurrent] = useState("1");
  const [egressHosts, setEgressHosts] = useState("");
  const [rulesLocked, setRulesLocked] = useState(true);
  const [botError, setBotError] = useState<string | null>(null);

  const botsQuery = useQuery({
    queryKey: ["team-bots", teamId],
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/bots", {
        params: { path: { teamId } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load team bots"),
        );
      }
      return res.data.items;
    },
  });

  const invalidateBotQueries = () => {
    void queryClient.invalidateQueries({ queryKey: ["team-bots", teamId] });
    void queryClient.invalidateQueries({ queryKey: ["team-members", teamId] });
    void queryClient.invalidateQueries({ queryKey: ["acl-overview", teamId] });
    void queryClient.invalidateQueries({ queryKey: ["bot-jobs", teamId] });
  };

  const createBotMutation = useMutation({
    mutationFn: async () => {
      const parsedBudget = Number.parseInt(budgetCents, 10);
      const parsedConcurrent = Number.parseInt(maxConcurrent, 10);
      const customAllowlist = egressHosts
        .split(",")
        .map((h) => h.trim())
        .filter((h) => h !== "");
      const res = await apiClient.POST("/api/v1/teams/{teamId}/bots", {
        params: { path: { teamId } },
        body: {
          displayName: displayName.trim(),
          slug: slug.trim().toLowerCase(),
          harnessType,
          ...(modelId.trim() !== "" ? { modelId: modelId.trim() } : {}),
          monthlyBudgetCents: Number.isNaN(parsedBudget) ? 0 : parsedBudget,
          maxConcurrentJobs: Number.isNaN(parsedConcurrent)
            ? 1
            : parsedConcurrent,
          rulesReadonlyLocked: rulesLocked,
          ...(customAllowlist.length > 0
            ? { egressAllowlist: customAllowlist }
            : {}),
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to create team bot"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setBotError(null);
      setDisplayName("");
      setSlug("");
      setEgressHosts("");
      invalidateBotQueries();
    },
    onError: (err) => {
      setBotError(extractApiErrorMessage(err, "Failed to create team bot"));
    },
  });

  const togglePauseMutation = useMutation({
    mutationFn: async (bot: TeamBotProfile) => {
      const nextStatus: TeamBotStatus =
        bot.status === "paused" ? "idle" : "paused";
      const res = await apiClient.PATCH(
        "/api/v1/teams/{teamId}/bots/{botMemberId}",
        {
          params: { path: { teamId, botMemberId: bot.memberId } },
          body: { status: nextStatus },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to update bot status"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setBotError(null);
      invalidateBotQueries();
    },
    onError: (err) => {
      setBotError(extractApiErrorMessage(err, "Failed to update bot status"));
    },
  });

  const deleteBotMutation = useMutation({
    mutationFn: async (botMemberId: string) => {
      const res = await apiClient.DELETE(
        "/api/v1/teams/{teamId}/bots/{botMemberId}",
        {
          params: { path: { teamId, botMemberId } },
        },
      );
      if (!res.response.ok) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to delete team bot"),
        );
      }
    },
    onSuccess: () => {
      setBotError(null);
      invalidateBotQueries();
    },
    onError: (err) => {
      setBotError(extractApiErrorMessage(err, "Failed to delete team bot"));
    },
  });

  const handleSubmit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (displayName.trim() === "" || slug.trim() === "") {
      setBotError("Display name and slug are required");
      return;
    }
    setBotError(null);
    createBotMutation.mutate();
  };

  const bots = botsQuery.data ?? [];

  return (
    <section className="space-y-3 border-t border-zinc-800/80 pt-5">
      <div className="flex items-center justify-between border-b border-zinc-800/70 pb-2">
        <div className="flex items-center gap-2">
          <BotIcon className="h-3.5 w-3.5 text-zinc-300" />
          <h3 className="text-[13px] font-medium text-zinc-100">
            Team Bots (F8.1)
          </h3>
        </div>
        <span className="font-mono text-xs tabular-nums text-zinc-500">
          {String(bots.length)}
        </span>
      </div>

      {botError !== null && (
        <p
          role="alert"
          className="border border-red-900/70 bg-red-950/30 px-2.5 py-1.5 text-xs text-red-300"
        >
          {botError}
        </p>
      )}

      {botsQuery.isPending ? (
        <p className="text-xs text-zinc-400">Loading team bots...</p>
      ) : botsQuery.isError ? (
        <p role="alert" className="text-xs text-red-400">
          {extractApiErrorMessage(botsQuery.error, "Failed to load team bots")}
        </p>
      ) : bots.length === 0 ? (
        <p className="border border-zinc-800/70 bg-zinc-900/20 px-3 py-2 text-xs text-zinc-500">
          No shared bot members configured yet.
        </p>
      ) : (
        <ul className="divide-y divide-zinc-900 border border-zinc-800/80 bg-zinc-900/20">
          {bots.map((bot) => (
            <li key={bot.memberId} className="space-y-1.5 px-3 py-2.5 text-xs">
              <div className="flex items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                  <BotIcon className="h-3.5 w-3.5 shrink-0 text-zinc-300" />
                  <span
                    className={`h-1.5 w-1.5 shrink-0 rounded-full ${BOT_STATUS_DOT[bot.status]}`}
                    aria-label={`Bot status ${bot.status}`}
                  />
                  <span className="truncate font-medium text-zinc-100">
                    {bot.displayName}
                  </span>
                  <span className="font-mono text-[11px] text-zinc-500">
                    @{bot.slug}
                  </span>
                </div>

                {canManageBots && (
                  <div className="flex shrink-0 items-center gap-1">
                    <button
                      type="button"
                      aria-label={
                        bot.status === "paused"
                          ? `Resume bot ${bot.displayName}`
                          : `Pause bot ${bot.displayName}`
                      }
                      disabled={togglePauseMutation.isPending}
                      onClick={() => {
                        togglePauseMutation.mutate(bot);
                      }}
                      className="inline-flex items-center gap-1 border border-zinc-800 px-2 py-0.5 font-mono text-[11px] text-zinc-300 hover:bg-zinc-900 disabled:opacity-50"
                    >
                      {bot.status === "paused" ? (
                        <>
                          <PlayIcon className="h-3 w-3" />
                          <span>Resume</span>
                        </>
                      ) : (
                        <>
                          <PauseIcon className="h-3 w-3" />
                          <span>Pause</span>
                        </>
                      )}
                    </button>
                    <button
                      type="button"
                      aria-label={`Delete bot ${bot.displayName}`}
                      disabled={deleteBotMutation.isPending}
                      onClick={() => {
                        deleteBotMutation.mutate(bot.memberId);
                      }}
                      className="flex h-6 w-6 items-center justify-center text-zinc-500 hover:text-red-300 disabled:opacity-50"
                    >
                      <TrashIcon className="h-3.5 w-3.5" />
                    </button>
                  </div>
                )}
              </div>

              <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 font-mono text-[11px] tabular-nums text-zinc-400">
                <span>{bot.harnessType}</span>
                {bot.modelId !== "" && <span>· {bot.modelId}</span>}
                <span>
                  · {String(bot.runningJobCount)}/{String(bot.maxConcurrentJobs)}{" "}
                  run
                </span>
                <span>· {String(bot.queuedJobCount)} queued</span>
                <span>
                  · ${((bot.monthSpendCents || 0) / 100).toFixed(2)}/
                  {bot.monthlyBudgetCents > 0
                    ? `$${(bot.monthlyBudgetCents / 100).toFixed(2)}`
                    : "unbounded"}
                </span>
                <span>· {String(bot.egressAllowlist.length)} egress hosts</span>
                <span>
                  · {bot.rulesReadonlyLocked ? "rules locked" : "rules unlocked"}
                </span>
              </div>
            </li>
          ))}
        </ul>
      )}

      {canManageBots && (
        <form
          onSubmit={handleSubmit}
          className="space-y-2.5 border border-zinc-800/80 bg-zinc-900/20 p-3 text-xs"
        >
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <div>
              <label htmlFor="bot-display-name" className="block text-zinc-400">
                Bot display name
              </label>
              <input
                id="bot-display-name"
                required
                value={displayName}
                onChange={(e) => {
                  setDisplayName(e.target.value);
                }}
                placeholder="Maintainer Bot"
                className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2 py-1 text-zinc-100 placeholder:text-zinc-600"
              />
            </div>
            <div>
              <label htmlFor="bot-slug" className="block text-zinc-400">
                Slug
              </label>
              <input
                id="bot-slug"
                required
                value={slug}
                onChange={(e) => {
                  setSlug(e.target.value);
                }}
                placeholder="maintainer-bot"
                className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100 placeholder:text-zinc-600"
              />
            </div>
          </div>

          <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
            <div>
              <label htmlFor="bot-harness" className="block text-zinc-400">
                Harness
              </label>
              <select
                id="bot-harness"
                value={harnessType}
                onChange={(e) => {
                  setHarnessType(e.target.value as BotHarnessType);
                }}
                className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100"
              >
                <option value="claude_code">claude_code</option>
                <option value="codex">codex</option>
                <option value="openhands">openhands</option>
              </select>
            </div>
            <div>
              <label htmlFor="bot-model" className="block text-zinc-400">
                Model ID
              </label>
              <input
                id="bot-model"
                value={modelId}
                onChange={(e) => {
                  setModelId(e.target.value);
                }}
                placeholder="claude-sonnet-4"
                className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100"
              />
            </div>
            <div className="grid grid-cols-2 gap-1.5">
              <div>
                <label htmlFor="bot-budget" className="block text-zinc-400">
                  Budget (¢)
                </label>
                <input
                  id="bot-budget"
                  type="number"
                  min={0}
                  value={budgetCents}
                  onChange={(e) => {
                    setBudgetCents(e.target.value);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono tabular-nums text-zinc-100"
                />
              </div>
              <div>
                <label
                  htmlFor="bot-concurrency"
                  className="block text-zinc-400"
                >
                  Max jobs
                </label>
                <input
                  id="bot-concurrency"
                  type="number"
                  min={1}
                  max={4}
                  value={maxConcurrent}
                  onChange={(e) => {
                    setMaxConcurrent(e.target.value);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono tabular-nums text-zinc-100"
                />
              </div>
            </div>
          </div>

          <div>
            <label htmlFor="bot-egress" className="block text-zinc-400">
              Custom egress hosts (comma-separated, optional)
            </label>
            <input
              id="bot-egress"
              value={egressHosts}
              onChange={(e) => {
                setEgressHosts(e.target.value);
              }}
              placeholder="api.anthropic.com, pypi.org"
              className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100 placeholder:text-zinc-600"
            />
          </div>

          <div className="flex items-center justify-between gap-2 pt-1">
            <label className="flex items-center gap-2 text-zinc-300">
              <input
                type="checkbox"
                checked={rulesLocked}
                onChange={(e) => {
                  setRulesLocked(e.target.checked);
                }}
              />
              <span>Read-only rules lock (CLAUDE.md / AGENTS.md / lint)</span>
            </label>
            <button
              type="submit"
              disabled={createBotMutation.isPending}
              className="inline-flex items-center gap-1 border border-zinc-700 bg-zinc-100 px-2.5 py-1 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
            >
              <PlusIcon className="h-3 w-3" />
              <span>Add Bot Member</span>
            </button>
          </div>
        </form>
      )}
    </section>
  );
}
