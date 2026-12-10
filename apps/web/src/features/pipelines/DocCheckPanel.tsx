import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type {
  DocCheckEnforcement,
  DocCheckResult,
  DocCheckStatus,
  GitRepository,
  PipelineRun,
} from "../../api/types.ts";
import { FileCheckIcon, PlayIcon, PlusIcon, TrashIcon } from "../../shared/ui/Icons.tsx";

interface DocCheckPanelProps {
  teamId: string;
  activeRun: PipelineRun | undefined;
  repos: ReadonlyArray<GitRepository>;
  reposError?: string | null;
  defaultBranchName: string;
}

const DOC_BADGE_CLASS: Record<DocCheckStatus, string> = {
  passed: "border-emerald-800/80 bg-emerald-950/40 text-emerald-300",
  warning: "border-amber-800/80 bg-amber-950/40 text-amber-300",
  failed: "border-red-900/80 bg-red-950/40 text-red-300",
};

function getDocStampText(status: DocCheckStatus): string {
  switch (status) {
    case "passed":
      return "DOC PASS";
    case "warning":
      return "DOC WARN";
    case "failed":
      return "DOC FAIL";
  }
}

export function DocCheckPanel({
  teamId,
  activeRun,
  repos,
  reposError,
  defaultBranchName,
}: DocCheckPanelProps) {
  const queryClient = useQueryClient();
  const [ruleName, setRuleName] = useState("");
  const [sourceGlob, setSourceGlob] = useState("apps/server/internal/api/**");
  const [requiredDocGlobsRaw, setRequiredDocGlobsRaw] = useState(
    "docs/api/**, contracts/openapi.yaml",
  );
  const [ruleEnforcement, setRuleEnforcement] =
    useState<DocCheckEnforcement>("block");
  const [ruleRepoId, setRuleRepoId] = useState("");

  const [runBranch, setRunBranch] = useState(defaultBranchName);
  const [runBaseBranch, setRunBaseBranch] = useState("");
  const [runRepoId, setRunRepoId] = useState("");
  const [runCommitSha, setRunCommitSha] = useState("");
  const [runEnforcement, setRunEnforcement] =
    useState<DocCheckEnforcement>("warn");
  const [changedFilesRaw, setChangedFilesRaw] = useState("");
  const [docPathInput, setDocPathInput] = useState("docs/guide.md");
  const [docContentInput, setDocContentInput] = useState("# Guide\n\nUpdated.");
  const [panelError, setPanelError] = useState<string | null>(null);

  const rulesQuery = useQuery({
    queryKey: ["doc-check-rules", teamId],
    queryFn: async () => {
      const res = await apiClient.GET(
        "/api/v1/teams/{teamId}/pipelines/doc-check/rules",
        {
          params: { path: { teamId } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load doc check rules"),
        );
      }
      return res.data.items;
    },
  });

  const resultsQuery = useQuery({
    queryKey: ["doc-check-results", teamId],
    queryFn: async () => {
      const res = await apiClient.GET(
        "/api/v1/teams/{teamId}/pipelines/doc-check/results",
        {
          params: { path: { teamId } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load doc check results"),
        );
      }
      return res.data.items;
    },
  });

  const createRuleMutation = useMutation({
    mutationFn: async () => {
      const requiredDocGlobs = requiredDocGlobsRaw
        .split(",")
        .map((s) => s.trim())
        .filter((s) => s !== "");
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/pipelines/doc-check/rules",
        {
          params: { path: { teamId } },
          body: {
            name: ruleName.trim(),
            sourceGlob: sourceGlob.trim(),
            requiredDocGlobs,
            enforcement: ruleEnforcement,
            ...(ruleRepoId !== "" ? { repoId: ruleRepoId } : {}),
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to create doc check rule"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setPanelError(null);
      setRuleName("");
      void queryClient.invalidateQueries({
        queryKey: ["doc-check-rules", teamId],
      });
    },
    onError: (err) => {
      setPanelError(
        err instanceof Error ? err.message : "Failed to create doc check rule",
      );
    },
  });

  const deleteRuleMutation = useMutation({
    mutationFn: async (ruleId: string) => {
      const res = await apiClient.DELETE(
        "/api/v1/teams/{teamId}/pipelines/doc-check/rules/{ruleId}",
        {
          params: { path: { teamId, ruleId } },
        },
      );
      if (!res.response.ok) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to delete doc check rule"),
        );
      }
    },
    onSuccess: () => {
      setPanelError(null);
      void queryClient.invalidateQueries({
        queryKey: ["doc-check-rules", teamId],
      });
    },
    onError: (err) => {
      setPanelError(
        err instanceof Error ? err.message : "Failed to delete doc check rule",
      );
    },
  });

  const runDocCheckMutation = useMutation({
    mutationFn: async () => {
      const targetBranch =
        activeRun?.branchName ?? (runBranch.trim() || defaultBranchName);
      const changedFiles = changedFilesRaw
        .split(/[\n,]/)
        .map((s) => s.trim())
        .filter((s) => s !== "");
      const docs =
        docPathInput.trim() !== ""
          ? [{ path: docPathInput.trim(), content: docContentInput }]
          : [];
      const effectiveRepoId =
        activeRun?.repoId !== undefined && activeRun.repoId !== ""
          ? activeRun.repoId
          : runRepoId;
      const effectiveBaseBranch =
        activeRun?.baseBranch ?? runBaseBranch.trim();
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/pipelines/doc-check/run",
        {
          params: { path: { teamId } },
          body: {
            branchName: targetBranch,
            ...(effectiveBaseBranch !== ""
              ? { baseBranch: effectiveBaseBranch }
              : {}),
            ...(activeRun !== undefined ? { runId: activeRun.id } : {}),
            ...(effectiveRepoId !== "" ? { repoId: effectiveRepoId } : {}),
            ...(runCommitSha.trim() !== ""
              ? { commitSha: runCommitSha.trim() }
              : {}),
            enforcement: runEnforcement,
            changedFiles,
            docs,
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to run Doc Check"),
        );
      }
      return res.data;
    },
    onSuccess: (data) => {
      setPanelError(null);
      queryClient.setQueryData<DocCheckResult[]>(
        ["doc-check-results", teamId],
        (prev) => [data, ...(prev ?? []).filter((item) => item.id !== data.id)],
      );
      void queryClient.invalidateQueries({
        queryKey: ["doc-check-results", teamId],
      });
      void queryClient.invalidateQueries({
        queryKey: ["team-pipelines", teamId],
      });
    },
    onError: (err) => {
      setPanelError(
        err instanceof Error ? err.message : "Failed to run Doc Check",
      );
    },
  });

  const rules = rulesQuery.data ?? [];
  const results = resultsQuery.data ?? [];
  const latestResult =
    activeRun !== undefined
      ? results.find((r) => r.runId === activeRun.id)
      : results[0];

  return (
    <section
      aria-label="Doc Check Gate"
      className="space-y-4 border border-zinc-800/80 bg-zinc-900/20 p-4 text-xs"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800/70 pb-3">
        <div className="flex items-center gap-2">
          <FileCheckIcon className="h-4 w-4 text-zinc-300" />
          <h3 className="text-[13px] font-medium text-zinc-100">
            Doc Check Gate
          </h3>
          {latestResult !== undefined && (
            <span
              className={`border px-1.5 py-0.5 font-mono text-[11px] ${DOC_BADGE_CLASS[latestResult.status]}`}
            >
              {getDocStampText(latestResult.status)}
            </span>
          )}
          {activeRun !== undefined && latestResult === undefined && resultsQuery.isSuccess && (
            <span className="text-zinc-400">Not checked</span>
          )}
        </div>
        {latestResult !== undefined && (
          <span className="font-mono text-[11px] text-zinc-400">
            freshness: {latestResult.freshnessStatus} · {latestResult.branchName}
          </span>
        )}
      </div>

      {panelError !== null && (
        <div
          role="alert"
          className="border border-red-900/70 bg-red-950/30 px-3 py-2 text-red-300"
        >
          {panelError}
        </div>
      )}

      {rulesQuery.isError && (
        <p role="alert" className="text-red-400">
          {extractApiErrorMessage(
            rulesQuery.error,
            "Failed to load doc check rules",
          )}
        </p>
      )}

      {resultsQuery.isError && (
        <p role="alert" className="text-red-400">
          {extractApiErrorMessage(
            resultsQuery.error,
            "Failed to load doc check results",
          )}
        </p>
      )}

      {reposError !== undefined && reposError !== null && (
        <p role="alert" className="text-red-400">
          {reposError}
        </p>
      )}

      <div className="grid gap-4 lg:grid-cols-2">
        <div className="space-y-3 border border-zinc-800/70 bg-zinc-950 p-3">
          <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-400">
            Source-to-Doc Rules
          </p>

          <form
            onSubmit={(e) => {
              e.preventDefault();
              createRuleMutation.mutate();
            }}
            className="space-y-2"
          >
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <label className="block">
                <span className="text-zinc-400">Rule name</span>
                <input
                  aria-label="Doc rule name"
                  required
                  value={ruleName}
                  onChange={(e) => {
                    setRuleName(e.target.value);
                  }}
                  placeholder="API contract docs"
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 text-zinc-100"
                />
              </label>
              <label className="block">
                <span className="text-zinc-400">Source glob</span>
                <input
                  aria-label="Doc rule source glob"
                  required
                  value={sourceGlob}
                  onChange={(e) => {
                    setSourceGlob(e.target.value);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-zinc-100"
                />
              </label>
            </div>

            <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
              <label className="block sm:col-span-2">
                <span className="text-zinc-400">
                  Required doc globs (comma-separated)
                </span>
                <input
                  aria-label="Required doc globs"
                  required
                  value={requiredDocGlobsRaw}
                  onChange={(e) => {
                    setRequiredDocGlobsRaw(e.target.value);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-zinc-100"
                />
              </label>
              <label className="block">
                <span className="text-zinc-400">Enforcement</span>
                <select
                  aria-label="Doc rule enforcement"
                  value={ruleEnforcement}
                  onChange={(e) => {
                    setRuleEnforcement(e.target.value as DocCheckEnforcement);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 text-zinc-100"
                >
                  <option value="warn">warn</option>
                  <option value="block">block</option>
                </select>
              </label>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2">
              <select
                aria-label="Doc rule repository"
                value={ruleRepoId}
                onChange={(e) => {
                  setRuleRepoId(e.target.value);
                }}
                className="border border-zinc-800 bg-zinc-900/40 px-2 py-1 text-zinc-200"
              >
                <option value="">All repositories</option>
                {repos.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.name}
                  </option>
                ))}
              </select>

              <button
                type="submit"
                disabled={createRuleMutation.isPending}
                className="inline-flex items-center gap-1 border border-zinc-700 bg-zinc-100 px-2.5 py-1 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
              >
                <PlusIcon className="h-3 w-3" />
                <span>Add Rule</span>
              </button>
            </div>
          </form>

          {rules.length === 0 ? (
            <p className="text-zinc-500">No source-to-doc rules configured.</p>
          ) : (
            <ul className="divide-y divide-zinc-900 border-t border-zinc-800/80 pt-1">
              {rules.map((r) => (
                <li
                  key={r.id}
                  className="flex items-center justify-between gap-2 py-2"
                >
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="font-medium text-zinc-200">
                        {r.name}
                      </span>
                      <span
                        className={`border px-1.5 py-0.5 font-mono text-[10px] ${
                          r.enforcement === "block"
                            ? "border-red-900/70 bg-red-950/30 text-red-300"
                            : "border-amber-800/70 bg-amber-950/30 text-amber-300"
                        }`}
                      >
                        {r.enforcement}
                      </span>
                    </div>
                    <p className="truncate font-mono text-[11px] text-zinc-400">
                      {r.sourceGlob} -&gt; {r.requiredDocGlobs.join(", ")}
                    </p>
                  </div>
                  <button
                    type="button"
                    aria-label={`Delete rule ${r.name}`}
                    disabled={deleteRuleMutation.isPending}
                    onClick={() => {
                      deleteRuleMutation.mutate(r.id);
                    }}
                    className="border border-zinc-800 p-1 text-zinc-400 hover:bg-zinc-900 hover:text-red-300"
                  >
                    <TrashIcon className="h-3.5 w-3.5" />
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>

        <div className="space-y-3 border border-zinc-800/70 bg-zinc-950 p-3">
          <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-400">
            Run Doc Check
          </p>

          <form
            onSubmit={(e) => {
              e.preventDefault();
              runDocCheckMutation.mutate();
            }}
            className="space-y-2"
          >
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
              <label className="block">
                <span className="text-zinc-400">Branch</span>
                <input
                  aria-label="Doc check branch"
                  value={activeRun?.branchName ?? runBranch}
                  onChange={(e) => {
                    setRunBranch(e.target.value);
                  }}
                  disabled={activeRun !== undefined}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-zinc-100 disabled:opacity-60"
                />
              </label>
              <label className="block">
                <span className="text-zinc-400">Commit SHA</span>
                <input
                  aria-label="Doc check commit SHA"
                  value={runCommitSha}
                  onChange={(e) => {
                    setRunCommitSha(e.target.value);
                  }}
                  placeholder="deadbeef"
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-zinc-100"
                />
              </label>
              <label className="block">
                <span className="text-zinc-400">Enforcement</span>
                <select
                  aria-label="Run doc check enforcement"
                  value={runEnforcement}
                  onChange={(e) => {
                    setRunEnforcement(e.target.value as DocCheckEnforcement);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 text-zinc-100"
                >
                  <option value="warn">warn</option>
                  <option value="block">block</option>
                </select>
              </label>
            </div>

            {activeRun === undefined && (
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                <label className="block">
                  <span className="text-zinc-400">Repository (optional)</span>
                  <select
                    aria-label="Run doc check repository"
                    value={runRepoId}
                    onChange={(e) => {
                      setRunRepoId(e.target.value);
                    }}
                    className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 text-zinc-100"
                  >
                    <option value="">Manual diff (no repository)</option>
                    {repos.map((r) => (
                      <option key={r.id} value={r.id}>
                        {r.name}
                      </option>
                    ))}
                  </select>
                </label>
                <label className="block">
                  <span className="text-zinc-400">Base branch (optional)</span>
                  <input
                    aria-label="Doc check base branch"
                    value={runBaseBranch}
                    onChange={(e) => {
                      setRunBaseBranch(e.target.value);
                    }}
                    placeholder="main"
                    className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-zinc-100"
                  />
                </label>
              </div>
            )}

            <label className="block">
              <span className="text-zinc-400">
                Changed files (comma or newline separated)
              </span>
              <input
                aria-label="Changed files"
                value={changedFilesRaw}
                onChange={(e) => {
                  setChangedFilesRaw(e.target.value);
                }}
                placeholder="apps/server/internal/api/routes.go"
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-zinc-100"
              />
            </label>

            <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
              <label className="block">
                <span className="text-zinc-400">Markdown path</span>
                <input
                  aria-label="Markdown path"
                  value={docPathInput}
                  onChange={(e) => {
                    setDocPathInput(e.target.value);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-zinc-100"
                />
              </label>
              <label className="block sm:col-span-2">
                <span className="text-zinc-400">Markdown content</span>
                <textarea
                  aria-label="Markdown content"
                  rows={2}
                  value={docContentInput}
                  onChange={(e) => {
                    setDocContentInput(e.target.value);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-[11px] text-zinc-100"
                />
              </label>
            </div>

            <div className="flex justify-end">
              <button
                type="submit"
                disabled={runDocCheckMutation.isPending}
                className="inline-flex items-center gap-1.5 border border-zinc-700 bg-zinc-100 px-3 py-1 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
              >
                <PlayIcon className="h-3 w-3" />
                <span>
                  {runDocCheckMutation.isPending
                    ? "Running..."
                    : "Run Doc Check"}
                </span>
              </button>
            </div>
          </form>

          {latestResult !== undefined && (
            <div
              aria-label="Doc Check remediation"
              className="space-y-2 border-t border-zinc-800/80 pt-2.5"
            >
              <div className="flex items-center justify-between">
                <span className="font-medium text-zinc-200">
                  {latestResult.summary}
                </span>
                <span
                  className={`border px-1.5 py-0.5 font-mono text-[10px] ${DOC_BADGE_CLASS[latestResult.status]}`}
                >
                  {getDocStampText(latestResult.status)}
                </span>
              </div>

              {latestResult.missingDocUpdates.length > 0 && (
                <ul className="space-y-1">
                  {latestResult.missingDocUpdates.map((m, idx) => (
                    <li
                      key={`${m.ruleName}-${String(idx)}`}
                      className="border border-red-900/60 bg-red-950/20 px-2 py-1 font-mono text-[11px] text-red-200"
                    >
                      Missing doc update ({m.ruleName}): matched{" "}
                      {m.matchedSources.join(", ")} -&gt; require{" "}
                      {m.requiredDocGlobs.join(", ")}
                    </li>
                  ))}
                </ul>
              )}

              {latestResult.brokenLinks.length > 0 && (
                <ul className="space-y-1">
                  {latestResult.brokenLinks.map((bl, idx) => (
                    <li
                      key={`${bl.docPath}-${String(bl.line)}-${String(idx)}`}
                      className="border border-amber-900/60 bg-amber-950/20 px-2 py-1 font-mono text-[11px] text-amber-200"
                    >
                      {bl.docPath}:{String(bl.line)} [{bl.target}] — {bl.reason}
                    </li>
                  ))}
                </ul>
              )}

              {latestResult.lintIssues.length > 0 && (
                <ul className="space-y-1">
                  {latestResult.lintIssues.map((li, idx) => (
                    <li
                      key={`${li.ruleId}-${String(li.line)}-${String(idx)}`}
                      className="border border-zinc-800 bg-zinc-900/40 px-2 py-1 font-mono text-[11px] text-zinc-300"
                    >
                      {li.ruleId} {li.docPath}:{String(li.line)} — {li.message}
                    </li>
                  ))}
                </ul>
              )}
            </div>
          )}
        </div>
      </div>
    </section>
  );
}
