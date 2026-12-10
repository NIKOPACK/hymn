import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type {
  BuilderEngine,
  PipelineRun,
  TrustProofCriterionStatus,
} from "../../api/types.ts";
import { FileCheckIcon, PlayIcon } from "../../shared/ui/Icons.tsx";
import { TrustProofCard } from "../../shared/ui/TrustProofCard.tsx";

interface ProofCardPanelProps {
  teamId: string;
  activeRun: PipelineRun | undefined;
  defaultBranchName: string;
}

export function ProofCardPanel({
  teamId,
  activeRun,
  defaultBranchName,
}: ProofCardPanelProps) {
  const queryClient = useQueryClient();
  const [branchName, setBranchName] = useState(defaultBranchName);
  const [builderEngine, setBuilderEngine] =
    useState<BuilderEngine>("claude_code");
  const [criterionName, setCriterionName] = useState("Unit & API tests");
  const [criterionStatus, setCriterionStatus] =
    useState<TrustProofCriterionStatus>("unverified");
  const [rawDiffSummary, setRawDiffSummary] = useState("");
  const [panelError, setPanelError] = useState<string | null>(null);

  const cardsQuery = useQuery({
    queryKey: ["proof-cards", teamId],
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/proof-cards", {
        params: { path: { teamId } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load Trust Proof Cards"),
        );
      }
      return res.data.items;
    },
  });

  const generateMutation = useMutation({
    mutationFn: async () => {
      const targetBranch =
        activeRun?.branchName ?? (branchName.trim() || defaultBranchName);
      const res = await apiClient.POST("/api/v1/teams/{teamId}/proof-cards", {
        params: { path: { teamId } },
        body: {
          branchName: targetBranch,
          builderEngine,
          ...(activeRun !== undefined ? { pipelineRunId: activeRun.id } : {}),
          ...(activeRun?.repoId !== undefined && activeRun.repoId !== ""
            ? { repoId: activeRun.repoId }
            : {}),
          ...(criterionName.trim() !== ""
            ? {
                acceptanceCriteria: [
                  {
                    name: criterionName.trim(),
                    status: criterionStatus,
                    detail:
                      criterionStatus === "unverified"
                        ? "manual verification pending"
                        : `recorded as ${criterionStatus}`,
                  },
                ],
              }
            : {}),
          ...(rawDiffSummary.trim() !== "" ? { rawDiffSummary } : {}),
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(
            res.error,
            "Failed to generate Trust Proof Card",
          ),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setPanelError(null);
      void queryClient.invalidateQueries({ queryKey: ["proof-cards", teamId] });
      void queryClient.invalidateQueries({
        queryKey: ["team-pipelines", teamId],
      });
    },
    onError: (err) => {
      setPanelError(
        err instanceof Error
          ? err.message
          : "Failed to generate Trust Proof Card",
      );
    },
  });

  const cards = cardsQuery.data ?? [];

  return (
    <section
      aria-label="Trust Proof Cards"
      className="space-y-4 border border-zinc-800/80 bg-zinc-900/20 p-4 text-xs"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800/70 pb-3">
        <div className="flex items-center gap-2">
          <FileCheckIcon className="h-4 w-4 text-zinc-300" />
          <h3 className="text-[13px] font-medium text-zinc-100">
            Heterogeneous Trust Proof Cards
          </h3>
        </div>
        <span className="font-mono text-[11px] tabular-nums text-zinc-400">
          {String(cards.length)} card(s)
        </span>
      </div>

      {panelError !== null && (
        <div
          role="alert"
          className="border border-red-900/70 bg-red-950/30 px-3 py-2 text-red-300"
        >
          {panelError}
        </div>
      )}

      {cardsQuery.isError && (
        <p role="alert" className="text-red-400">
          {extractApiErrorMessage(
            cardsQuery.error,
            "Failed to load Trust Proof Cards",
          )}
        </p>
      )}

      <form
        onSubmit={(e) => {
          e.preventDefault();
          generateMutation.mutate();
        }}
        className="grid grid-cols-1 gap-2.5 border border-zinc-800/70 bg-zinc-950 p-3 sm:grid-cols-4"
      >
        <label className="block">
          <span className="text-zinc-400">Branch</span>
          <input
            aria-label="Proof card branch"
            value={activeRun?.branchName ?? branchName}
            onChange={(e) => {
              setBranchName(e.target.value);
            }}
            disabled={activeRun !== undefined}
            className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-zinc-100 disabled:opacity-60"
          />
        </label>

        <label className="block">
          <span className="text-zinc-400">Builder engine</span>
          <select
            aria-label="Builder engine"
            value={builderEngine}
            onChange={(e) => {
              setBuilderEngine(e.target.value as BuilderEngine);
            }}
            className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-zinc-100"
          >
            <option value="claude_code">claude_code</option>
            <option value="codex">codex</option>
            <option value="local_llm">local_llm</option>
            <option value="human">human</option>
          </select>
        </label>

        <label className="block">
          <span className="text-zinc-400">Acceptance criterion</span>
          <div className="mt-1 flex gap-1.5">
            <input
              aria-label="Acceptance criterion"
              value={criterionName}
              onChange={(e) => {
                setCriterionName(e.target.value);
              }}
              className="min-w-0 flex-1 border border-zinc-800 bg-zinc-900/40 px-2 py-1 text-zinc-100"
            />
            <select
              aria-label="Acceptance criterion status"
              value={criterionStatus}
              onChange={(e) => {
                setCriterionStatus(e.target.value as TrustProofCriterionStatus);
              }}
              className="border border-zinc-800 bg-zinc-900/40 px-1.5 py-1 font-mono text-zinc-100"
            >
              <option value="unverified">unverified</option>
              <option value="passed">passed</option>
              <option value="failed">failed</option>
            </select>
          </div>
        </label>

        <div className="flex items-end justify-end">
          <button
            type="submit"
            disabled={generateMutation.isPending}
            className="inline-flex items-center gap-1.5 border border-zinc-700 bg-zinc-100 px-3 py-1 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
          >
            <PlayIcon className="h-3 w-3" />
            <span>
              {generateMutation.isPending
                ? "Generating..."
                : "Generate Proof Card"}
            </span>
          </button>
        </div>

        <label className="block sm:col-span-4">
          <span className="text-zinc-400">Raw diff summary</span>
          <textarea
            aria-label="Proof card diff summary"
            rows={2}
            value={rawDiffSummary}
            onChange={(e) => {
              setRawDiffSummary(e.target.value);
            }}
            placeholder="Paste unified diff excerpt for independent verification (optional)"
            className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-[11px] text-zinc-100 placeholder:text-zinc-600"
          />
        </label>
      </form>

      {cards.length === 0 ? (
        <p className="text-zinc-500">
          No Trust Proof Cards generated yet. Generate one above to trigger
          heterogeneous verification.
        </p>
      ) : (
        <div className="space-y-3">
          {cards.map((card) => (
            <TrustProofCard key={card.id} card={card} />
          ))}
        </div>
      )}
    </section>
  );
}
