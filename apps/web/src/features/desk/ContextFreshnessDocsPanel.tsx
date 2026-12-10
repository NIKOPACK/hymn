import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type SubmitEvent } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type {
  ContextFreshnessDoc,
  ContextFreshnessStatus,
  RuleLintStatus,
  RuleLintTargetLinter,
  SyncFreshnessDocResponse,
} from "../../api/types.ts";
import { LeafIcon, RefreshIcon, WrenchIcon } from "../../shared/ui/Icons.tsx";

const FRESHNESS_DOT: Record<ContextFreshnessStatus, string> = {
  fresh: "bg-emerald-400",
  stale: "bg-amber-400",
  broken: "bg-red-400",
};

interface ContextFreshnessDocsPanelProps {
  teamId: string;
}

export function ContextFreshnessDocsPanel({
  teamId,
}: ContextFreshnessDocsPanelProps) {
  const queryClient = useQueryClient();
  const [scanOpen, setScanOpen] = useState(false);
  const [scanPath, setScanPath] = useState("CLAUDE.md");
  const [scanVerifiedSha, setScanVerifiedSha] = useState("");
  const [scanLatestSha, setScanLatestSha] = useState("");
  const [scanContent, setScanContent] = useState("");
  const [scanChangedFiles, setScanChangedFiles] = useState("");
  const [scanDeletedFiles, setScanDeletedFiles] = useState("");

  const [distillOpen, setDistillOpen] = useState(false);
  const [distillDocId, setDistillDocId] = useState<string>("");
  const [distillRuleText, setDistillRuleText] = useState("");
  const [distillLinter, setDistillLinter] =
    useState<RuleLintTargetLinter>("golangci_lint");
  const [distillViolations, setDistillViolations] = useState("2");

  const [panelError, setPanelError] = useState<string | null>(null);
  const [syncNotice, setSyncNotice] = useState<SyncFreshnessDocResponse | null>(
    null,
  );

  const overviewQuery = useQuery({
    queryKey: ["context-freshness", teamId],
    queryFn: async () => {
      const res = await apiClient.GET(
        "/api/v1/teams/{teamId}/context-freshness",
        {
          params: { path: { teamId } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(
            res.error,
            "Failed to load context freshness",
          ),
        );
      }
      return res.data;
    },
  });

  const scanMutation = useMutation({
    mutationFn: async () => {
      const changed = scanChangedFiles
        .split(",")
        .map((s) => s.trim())
        .filter((s) => s !== "");
      const deleted = scanDeletedFiles
        .split(",")
        .map((s) => s.trim())
        .filter((s) => s !== "");
      const trimmedDocPath = scanPath.trim();
      const existingDoc = overviewQuery.data?.docs.find(
        (d) => d.docPath === trimmedDocPath,
      );
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/context-freshness/scan",
        {
          params: { path: { teamId } },
          body: {
            ...(scanLatestSha.trim() !== ""
              ? { latestCommitSha: scanLatestSha.trim() }
              : {}),
            ...(changed.length > 0
              ? { changedFilesSinceVerified: changed }
              : {}),
            ...(deleted.length > 0
              ? { deletedFilesSinceVerified: deleted }
              : {}),
            docs: [
              {
                docPath: trimmedDocPath,
                content: scanContent,
                ...(existingDoc?.repoId !== undefined &&
                existingDoc.repoId !== ""
                  ? { repoId: existingDoc.repoId }
                  : {}),
                ...(scanVerifiedSha.trim() !== ""
                  ? { verifiedAtCommitSha: scanVerifiedSha.trim() }
                  : {}),
              },
            ],
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Freshness scan failed"),
        );
      }
      return res.data;
    },
    onSuccess: (data) => {
      setPanelError(null);
      queryClient.setQueryData(["context-freshness", teamId], data);
      setScanOpen(false);
    },
    onError: (err) => {
      setPanelError(extractApiErrorMessage(err, "Freshness scan failed"));
    },
  });

  const syncDocMutation = useMutation({
    mutationFn: async (doc: ContextFreshnessDoc) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/context-freshness/docs/{docId}/sync",
        {
          params: { path: { teamId, docId: doc.id } },
          body: {
            createBranch: doc.repoId !== undefined && doc.repoId !== "",
            markVerified: true,
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to sync freshness"),
        );
      }
      return res.data;
    },
    onSuccess: (data) => {
      setPanelError(null);
      setSyncNotice(data);
      void queryClient.invalidateQueries({
        queryKey: ["context-freshness", teamId],
      });
    },
    onError: (err) => {
      setSyncNotice(null);
      setPanelError(extractApiErrorMessage(err, "Failed to sync freshness"));
    },
  });

  const distillMutation = useMutation({
    mutationFn: async () => {
      const parsedCount = Number.parseInt(distillViolations, 10);
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/context-freshness/distill-lint",
        {
          params: { path: { teamId } },
          body: {
            ...(distillDocId !== "" ? { docId: distillDocId } : {}),
            ruleText: distillRuleText.trim(),
            targetLinter: distillLinter,
            violationCount:
              Number.isNaN(parsedCount) || parsedCount < 1 ? 1 : parsedCount,
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to distill rule to lint"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setPanelError(null);
      setDistillRuleText("");
      setDistillOpen(false);
      void queryClient.invalidateQueries({
        queryKey: ["context-freshness", teamId],
      });
    },
    onError: (err) => {
      setPanelError(
        extractApiErrorMessage(err, "Failed to distill rule to lint"),
      );
    },
  });

  const updateDistillMutation = useMutation({
    mutationFn: async (vars: {
      distillationId: string;
      status: RuleLintStatus;
    }) => {
      const res = await apiClient.PATCH(
        "/api/v1/teams/{teamId}/context-freshness/distillations/{distillationId}",
        {
          params: {
            path: { teamId, distillationId: vars.distillationId },
          },
          body: { status: vars.status },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to update guardrail"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setPanelError(null);
      void queryClient.invalidateQueries({
        queryKey: ["context-freshness", teamId],
      });
    },
    onError: (err) => {
      setPanelError(
        extractApiErrorMessage(err, "Failed to update guardrail"),
      );
    },
  });

  const handleScanSubmit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (scanPath.trim() === "") {
      setPanelError("docPath is required");
      return;
    }
    scanMutation.mutate();
  };

  const handleDistillSubmit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (distillRuleText.trim() === "") {
      setPanelError("Rule text is required");
      return;
    }
    distillMutation.mutate();
  };

  const overview = overviewQuery.data;

  return (
    <div className="space-y-3 text-xs">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800/80 pb-2">
        <div className="flex flex-wrap items-center gap-2 font-mono text-[11px] text-zinc-400">
          {overview !== undefined ? (
            <>
              <span className="inline-flex items-center gap-1 text-zinc-200">
                <span className="h-1.5 w-1.5 rounded-full bg-emerald-400" />
                {String(overview.summary.fresh)} fresh
              </span>
              <span className="inline-flex items-center gap-1">
                <span className="h-1.5 w-1.5 rounded-full bg-amber-400" />
                {String(overview.summary.stale)} stale
              </span>
              <span className="inline-flex items-center gap-1">
                <span className="h-1.5 w-1.5 rounded-full bg-red-400" />
                {String(overview.summary.broken)} broken
              </span>
            </>
          ) : (
            <span>Context Freshness</span>
          )}
        </div>

        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={() => {
              setScanOpen((prev) => !prev);
            }}
            className="inline-flex items-center gap-1 border border-zinc-800 px-2 py-1 text-[11px] text-zinc-300 hover:bg-zinc-900"
          >
            <RefreshIcon className="h-3 w-3" />
            <span>Scan Freshness</span>
          </button>
          <button
            type="button"
            onClick={() => {
              setDistillDocId("");
              setDistillOpen((prev) => !prev);
            }}
            className="inline-flex items-center gap-1 border border-zinc-800 px-2 py-1 text-[11px] text-zinc-300 hover:bg-zinc-900"
          >
            <WrenchIcon className="h-3 w-3" />
            <span>Distill to Lint</span>
          </button>
        </div>
      </div>

      {panelError !== null && (
        <p
          role="alert"
          className="border border-red-900/70 bg-red-950/30 px-2.5 py-1.5 text-[11px] text-red-300"
        >
          {panelError}
        </p>
      )}

      {syncNotice !== null && (
        <div
          className={`border px-2.5 py-1.5 text-[11px] ${
            syncNotice.branchCreated
              ? "border-emerald-900/70 bg-emerald-950/20 text-emerald-300"
              : "border-amber-900/70 bg-amber-950/20 text-amber-200"
          }`}
        >
          <div className="font-mono">{syncNotice.syncBranchName}</div>
          <div
            className={
              syncNotice.branchCreated
                ? "text-emerald-400/90"
                : "text-amber-300/90"
            }
          >
            branchCreated={String(syncNotice.branchCreated)} ·{" "}
            rulesUnlockedForBranch={String(syncNotice.rulesUnlockedForBranch)} ·{" "}
            {syncNotice.message}
          </div>
        </div>
      )}

      {scanOpen && (
        <form
          onSubmit={handleScanSubmit}
          className="space-y-2 border border-zinc-800 bg-zinc-950 p-2.5 text-[11px]"
        >
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
            <input
              aria-label="Scan doc path"
              value={scanPath}
              onChange={(e) => {
                setScanPath(e.target.value);
              }}
              placeholder="CLAUDE.md"
              className="border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-zinc-100"
            />
            <input
              aria-label="Verified commit SHA"
              value={scanVerifiedSha}
              onChange={(e) => {
                setScanVerifiedSha(e.target.value);
              }}
              placeholder="verified SHA"
              className="border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-zinc-100"
            />
            <input
              aria-label="Latest commit SHA"
              value={scanLatestSha}
              onChange={(e) => {
                setScanLatestSha(e.target.value);
              }}
              placeholder="latest SHA"
              className="border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-zinc-100"
            />
          </div>
          <textarea
            aria-label="Scan markdown content"
            rows={3}
            value={scanContent}
            onChange={(e) => {
              setScanContent(e.target.value);
            }}
            placeholder="# Context&#10;See `apps/server/internal/api/server.go`"
            className="w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-zinc-100"
          />
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <input
              aria-label="Changed files since verified"
              value={scanChangedFiles}
              onChange={(e) => {
                setScanChangedFiles(e.target.value);
              }}
              placeholder="Changed files (comma-separated)"
              className="border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-zinc-100"
            />
            <input
              aria-label="Deleted files since verified"
              value={scanDeletedFiles}
              onChange={(e) => {
                setScanDeletedFiles(e.target.value);
              }}
              placeholder="Deleted files (comma-separated)"
              className="border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-zinc-100"
            />
          </div>
          <div className="flex justify-end gap-1.5">
            <button
              type="button"
              onClick={() => {
                setScanOpen(false);
              }}
              className="border border-zinc-800 px-2 py-1 text-zinc-400 hover:text-zinc-200"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={scanMutation.isPending}
              className="border border-zinc-700 bg-zinc-100 px-2.5 py-1 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
            >
              Run Scan
            </button>
          </div>
        </form>
      )}

      {distillOpen && (
        <form
          onSubmit={handleDistillSubmit}
          className="space-y-2 border border-zinc-800 bg-zinc-950 p-2.5 text-[11px]"
        >
          <input
            aria-label="Rule text to distill"
            value={distillRuleText}
            onChange={(e) => {
              setDistillRuleText(e.target.value);
            }}
            placeholder="Never import net/http inside domain packages"
            className="w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1 text-zinc-100"
          />
          <div className="flex flex-wrap items-center gap-2">
            <select
              aria-label="Target linter"
              value={distillLinter}
              onChange={(e) => {
                setDistillLinter(e.target.value as RuleLintTargetLinter);
              }}
              className="border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-zinc-100"
            >
              <option value="golangci_lint">golangci_lint</option>
              <option value="eslint">eslint</option>
              <option value="custom_script">custom_script</option>
            </select>
            <input
              aria-label="Violation count"
              type="number"
              min={1}
              value={distillViolations}
              onChange={(e) => {
                setDistillViolations(e.target.value);
              }}
              className="w-20 border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono tabular-nums text-zinc-100"
            />
            <button
              type="submit"
              disabled={distillMutation.isPending}
              className="ml-auto border border-zinc-700 bg-zinc-100 px-2.5 py-1 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
            >
              Generate Lint
            </button>
          </div>
        </form>
      )}

      {overviewQuery.isPending ? (
        <p className="text-zinc-500">Loading context freshness...</p>
      ) : overviewQuery.isError ? (
        <p role="alert" className="text-red-400">
          {extractApiErrorMessage(
            overviewQuery.error,
            "Failed to load context freshness",
          )}
        </p>
      ) : overview === undefined || overview.docs.length === 0 ? (
        <p className="text-zinc-500">
          No tracked context documents yet. Click Scan Freshness to index
          CLAUDE.md, AGENTS.md, or docs/.
        </p>
      ) : (
        <ul className="divide-y divide-zinc-800/80 border border-zinc-800/80">
          {overview.docs.map((doc) => (
            <li key={doc.id} className="space-y-1.5 p-2.5">
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5">
                    <span
                      className={`h-1.5 w-1.5 shrink-0 rounded-full ${FRESHNESS_DOT[doc.status]}`}
                      aria-label={`Status ${doc.status}`}
                    />
                    <span className="truncate font-mono text-zinc-100">
                      {doc.docPath}
                    </span>
                    <span className="font-mono text-[10px] text-zinc-500">
                      {doc.docKind}
                    </span>
                  </div>
                  <div className="mt-0.5 font-mono text-[11px] tabular-nums text-zinc-500">
                    <span>
                      sha:{" "}
                      {doc.verifiedAtCommitSha !== ""
                        ? doc.verifiedAtCommitSha.slice(0, 7)
                        : "unverified"}
                    </span>
                    {" · "}
                    <span
                      className={
                        doc.rulesOverBudget ? "text-amber-300" : undefined
                      }
                    >
                      {String(doc.lineCount)}/{String(doc.lineBudget)} lines
                    </span>
                  </div>
                </div>
              </div>

              {doc.driftReasons.length > 0 && (
                <ul className="space-y-0.5 text-[11px] text-zinc-400">
                  {doc.driftReasons.map((reason, idx) => (
                    <li key={`${doc.id}-reason-${String(idx)}`}>{reason}</li>
                  ))}
                </ul>
              )}

              <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
                <button
                  type="button"
                  disabled={syncDocMutation.isPending}
                  onClick={() => {
                    syncDocMutation.mutate(doc);
                  }}
                  className="inline-flex items-center gap-1 border border-zinc-800 px-2 py-0.5 text-[11px] text-zinc-200 hover:bg-zinc-900 disabled:opacity-50"
                >
                  <LeafIcon className="h-3 w-3" />
                  <span>Sync Freshness</span>
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setDistillDocId(doc.id);
                    setDistillOpen(true);
                  }}
                  className="inline-flex items-center gap-1 border border-zinc-800 px-2 py-0.5 text-[11px] text-zinc-300 hover:bg-zinc-900"
                >
                  <WrenchIcon className="h-3 w-3" />
                  <span>Distill to Lint</span>
                </button>
              </div>
            </li>
          ))}
        </ul>
      )}

      {overview !== undefined && overview.distillations.length > 0 && (
        <div className="space-y-1.5 border-t border-zinc-800/80 pt-2.5">
          <div className="flex items-center justify-between text-[11px] text-zinc-400">
            <span>Distilled Lint Guardrails</span>
            <span className="font-mono">
              {String(overview.distillations.length)}
            </span>
          </div>
          <ul className="space-y-2">
            {overview.distillations.map((dist) => (
              <li
                key={dist.id}
                className="space-y-1.5 border border-zinc-800/80 bg-zinc-950 p-2 text-[11px]"
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="font-mono text-zinc-300">
                    {dist.targetLinter} · -{String(dist.promptLinesSaved)} lines
                  </span>
                  <span className="border border-zinc-800 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
                    {dist.status}
                  </span>
                </div>
                <p className="text-zinc-300">{dist.ruleText}</p>
                <pre className="overflow-x-auto border border-zinc-900 bg-black/50 p-1.5 font-mono text-[10px] text-zinc-300">
                  {dist.generatedLintSnippet}
                </pre>
                {dist.status === "proposed" && (
                  <div className="flex justify-end gap-1.5">
                    <button
                      type="button"
                      disabled={updateDistillMutation.isPending}
                      onClick={() => {
                        updateDistillMutation.mutate({
                          distillationId: dist.id,
                          status: "dismissed",
                        });
                      }}
                      className="border border-zinc-800 px-2 py-0.5 text-zinc-400 hover:text-zinc-200"
                    >
                      Dismiss
                    </button>
                    <button
                      type="button"
                      disabled={updateDistillMutation.isPending}
                      onClick={() => {
                        updateDistillMutation.mutate({
                          distillationId: dist.id,
                          status: "applied",
                        });
                      }}
                      className="border border-zinc-700 bg-zinc-100 px-2 py-0.5 font-medium text-zinc-950 hover:bg-white"
                    >
                      Apply
                    </button>
                  </div>
                )}
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}
