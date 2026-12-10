import { useState } from "react";
import { safeHttpUrl } from "../url.ts";
import {
  ChevronDownIcon,
  ChevronRightIcon,
  ExternalLinkIcon,
  FileCheckIcon,
  ShieldIcon,
} from "./Icons.tsx";

export interface TrustProofCriterionProp {
  name: string;
  status: "passed" | "failed" | "unverified";
  detail: string;
}

export interface TrustProofVisualContractProp {
  kind: string;
  previewUrl: string;
  screenshotUrl: string;
  hasOpenapiDiff: boolean;
  breakingChanges: number;
  openapiSummary: string;
  perfSummary: string;
}

export interface TrustProofQASignalsProp {
  dcoStatus: string;
  docCheckStatus: string;
  freshnessStatus: string;
  replayEventCount: number;
  replayDurationMs: number;
  replaySummary: string;
}

export interface TrustProofRiskProp {
  severity: "high" | "medium" | "low";
  title: string;
  filePath: string;
  line: number;
  detail: string;
}

export interface TrustProofUnverifiedScopeProp {
  scope: string;
  reason: string;
}

export interface TrustProofCardData {
  id: string;
  branchName: string;
  baseBranch: string;
  commitSha: string;
  prNumber: number;
  builderEngine: string;
  verifierEngine: string;
  heterogeneousVerified: boolean;
  fallbackSameOrigin: boolean;
  verifierReadonly: boolean;
  verifierEgressAllowlisted: boolean;
  overallStatus: "verified" | "attention_required" | "failed";
  acceptanceCriteria: ReadonlyArray<TrustProofCriterionProp>;
  visualContractSummary: TrustProofVisualContractProp;
  qaSignals: TrustProofQASignalsProp;
  topRisks: ReadonlyArray<TrustProofRiskProp>;
  unverifiedScopes: ReadonlyArray<TrustProofUnverifiedScopeProp>;
  rawDiffSummary: string;
  rawDiffLineCount: number;
  diffTruncated: boolean;
  generatedByName: string;
  createdAt: string;
}

const OVERALL_STATUS_CLASS: Record<
  TrustProofCardData["overallStatus"],
  string
> = {
  verified: "border-emerald-800/80 bg-emerald-950/30 text-emerald-300",
  attention_required: "border-amber-800/80 bg-amber-950/30 text-amber-300",
  failed: "border-red-900/80 bg-red-950/30 text-red-300",
};

const OVERALL_DOT_CLASS: Record<TrustProofCardData["overallStatus"], string> = {
  verified: "bg-emerald-400",
  attention_required: "bg-amber-400",
  failed: "bg-red-400",
};

const CRITERION_DOT_CLASS: Record<TrustProofCriterionProp["status"], string> = {
  passed: "bg-emerald-400",
  failed: "bg-red-400",
  unverified: "bg-amber-400",
};

const RISK_DOT_CLASS: Record<TrustProofRiskProp["severity"], string> = {
  high: "bg-red-400",
  medium: "bg-amber-400",
  low: "bg-zinc-400",
};

function signalTone(value: string): string {
  switch (value) {
    case "passed":
    case "fresh":
      return "border-emerald-800/70 bg-emerald-950/25 text-emerald-300";
    case "warning":
    case "stale":
      return "border-amber-800/70 bg-amber-950/25 text-amber-300";
    case "failed":
    case "broken":
      return "border-red-900/70 bg-red-950/25 text-red-300";
    default:
      return "border-zinc-800 bg-zinc-900 text-zinc-400";
  }
}

export function TrustProofCard({ card }: { card: TrustProofCardData }) {
  const [diffExpanded, setDiffExpanded] = useState(false);
  const safePreview = safeHttpUrl(card.visualContractSummary.previewUrl);
  const safeScreenshot = safeHttpUrl(card.visualContractSummary.screenshotUrl);

  return (
    <article
      aria-label={`Trust Proof Card ${card.branchName}`}
      className="space-y-3 border border-zinc-800/90 bg-zinc-950 p-4 text-xs"
    >
      <header className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800/80 pb-2.5">
        <div className="flex flex-wrap items-center gap-2">
          <FileCheckIcon className="h-4 w-4 text-zinc-200" />
          <span className="font-medium text-zinc-100">Trust Proof Card</span>
          <span className="font-mono text-[11px] text-zinc-400">
            {card.branchName} -&gt; {card.baseBranch}
          </span>
          {card.commitSha !== "" && (
            <span className="font-mono text-[11px] tabular-nums text-zinc-500">
              {card.commitSha.slice(0, 7)}
            </span>
          )}
          {card.prNumber > 0 && (
            <span className="font-mono text-[11px] tabular-nums text-zinc-400">
              PR #{String(card.prNumber)}
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <span className="inline-flex items-center gap-1 border border-zinc-800 bg-zinc-900 px-2 py-0.5 font-mono text-[11px] text-zinc-300">
            <ShieldIcon className="h-3 w-3 text-zinc-400" />
            <span>
              {card.builderEngine} -&gt; {card.verifierEngine}
            </span>
          </span>

          {card.fallbackSameOrigin && (
            <span className="inline-flex items-center gap-1.5 border border-amber-800/80 bg-amber-950/30 px-2 py-0.5 font-mono text-[11px] text-amber-300">
              <span className="h-1.5 w-1.5 rounded-full bg-amber-400" />
              <span>Same-Origin Isolated Review</span>
            </span>
          )}

          <span
            className={`inline-flex items-center gap-1.5 border px-2 py-0.5 font-mono text-[11px] uppercase ${OVERALL_STATUS_CLASS[card.overallStatus]}`}
          >
            <span
              className={`h-1.5 w-1.5 rounded-full ${OVERALL_DOT_CLASS[card.overallStatus]}`}
            />
            <span>{card.overallStatus}</span>
          </span>
        </div>
      </header>

      <div className="grid gap-3 md:grid-cols-2">
        <section className="space-y-1.5 border-t border-zinc-900 pt-2">
          <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-500">
            1. Acceptance Criteria
          </p>
          {card.acceptanceCriteria.length === 0 ? (
            <p className="text-[11px] text-amber-300">
              No verified acceptance criteria recorded.
            </p>
          ) : (
            <ul className="space-y-1">
              {card.acceptanceCriteria.map((crit, idx) => (
                <li
                  key={`${crit.name}-${String(idx)}`}
                  className="flex items-start justify-between gap-2 text-[11px]"
                >
                  <span className="inline-flex items-center gap-1.5 text-zinc-200">
                    <span
                      className={`h-1.5 w-1.5 shrink-0 rounded-full ${CRITERION_DOT_CLASS[crit.status]}`}
                    />
                    <span>{crit.name}</span>
                  </span>
                  <span className="font-mono text-zinc-400">
                    {crit.detail !== "" ? crit.detail : crit.status}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </section>

        <section className="space-y-1.5 border-t border-zinc-900 pt-2">
          <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-500">
            2. Visual &amp; Contract Diff
          </p>
          <div className="flex flex-wrap items-center gap-2 text-[11px]">
            {card.visualContractSummary.kind !== "" && (
              <span className="border border-zinc-800 bg-zinc-900 px-1.5 py-0.5 font-mono text-zinc-300">
                {card.visualContractSummary.kind}
              </span>
            )}
            {safePreview !== null && (
              <a
                href={safePreview}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 border border-zinc-800 px-2 py-0.5 font-mono text-zinc-200 hover:bg-zinc-900"
              >
                <span>Open Preview</span>
                <ExternalLinkIcon className="h-3 w-3" />
              </a>
            )}
            {safeScreenshot !== null && (
              <a
                href={safeScreenshot}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 border border-zinc-800 px-2 py-0.5 font-mono text-zinc-300 hover:bg-zinc-900"
              >
                <span>Screenshot</span>
                <ExternalLinkIcon className="h-3 w-3" />
              </a>
            )}
            {card.visualContractSummary.hasOpenapiDiff && (
              <span
                className={`border px-1.5 py-0.5 font-mono ${
                  card.visualContractSummary.breakingChanges > 0
                    ? "border-red-900/70 bg-red-950/30 text-red-300"
                    : "border-zinc-800 bg-zinc-900 text-zinc-300"
                }`}
              >
                OpenAPI breaking:{" "}
                {String(card.visualContractSummary.breakingChanges)}
              </span>
            )}
            {safePreview === null &&
              safeScreenshot === null &&
              !card.visualContractSummary.hasOpenapiDiff &&
              card.visualContractSummary.perfSummary === "" && (
                <span className="text-zinc-500">
                  No preview or contract diff attached.
                </span>
              )}
          </div>
          {card.visualContractSummary.perfSummary !== "" && (
            <p className="font-mono text-[11px] text-zinc-400">
              perf: {card.visualContractSummary.perfSummary}
            </p>
          )}
        </section>
      </div>

      <section className="space-y-1.5 border-t border-zinc-900 pt-2">
        <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-500">
          3. Delivery &amp; 60s Replay Signals
        </p>
        <div className="flex flex-wrap items-center gap-2 font-mono text-[11px]">
          <span
            className={`border px-1.5 py-0.5 ${signalTone(card.qaSignals.dcoStatus)}`}
          >
            DCO {card.qaSignals.dcoStatus}
          </span>
          <span
            className={`border px-1.5 py-0.5 ${signalTone(card.qaSignals.docCheckStatus)}`}
          >
            DOC {card.qaSignals.docCheckStatus}
          </span>
          <span
            className={`border px-1.5 py-0.5 ${signalTone(card.qaSignals.freshnessStatus)}`}
          >
            FRESHNESS {card.qaSignals.freshnessStatus}
          </span>
          <span className="border border-zinc-800 bg-zinc-900 px-1.5 py-0.5 tabular-nums text-zinc-300">
            REPLAY {String(card.qaSignals.replayEventCount)} events ·{" "}
            {String(card.qaSignals.replayDurationMs)}ms
          </span>
          <span className="text-zinc-500">
            readonly:{String(card.verifierReadonly)} · egress_allowlist:
            {String(card.verifierEgressAllowlisted)}
          </span>
        </div>
        {card.qaSignals.replaySummary !== "" && (
          <p className="truncate font-mono text-[11px] text-zinc-400">
            {card.qaSignals.replaySummary}
          </p>
        )}
      </section>

      <div className="grid gap-3 md:grid-cols-2">
        <section className="space-y-1.5 border-t border-zinc-900 pt-2">
          <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-500">
            4. Top 3 Risks
          </p>
          {card.topRisks.length === 0 ? (
            <p className="text-[11px] text-zinc-500">No high or medium risks flagged.</p>
          ) : (
            <ul className="space-y-1.5">
              {card.topRisks.slice(0, 3).map((risk, idx) => (
                <li
                  key={`${risk.title}-${String(idx)}`}
                  className="space-y-0.5 border border-zinc-900 bg-zinc-900/30 px-2.5 py-1.5 text-[11px]"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="inline-flex items-center gap-1.5 font-medium text-zinc-200">
                      <span
                        className={`h-1.5 w-1.5 rounded-full ${RISK_DOT_CLASS[risk.severity]}`}
                      />
                      <span>{risk.title}</span>
                    </span>
                    {risk.filePath !== "" && (
                      <span className="font-mono tabular-nums text-zinc-400">
                        {risk.filePath}
                        {risk.line > 0 ? `:${String(risk.line)}` : ""}
                      </span>
                    )}
                  </div>
                  {risk.detail !== "" && (
                    <p className="text-zinc-400">{risk.detail}</p>
                  )}
                </li>
              ))}
            </ul>
          )}
        </section>

        <section className="space-y-1.5 border-t border-zinc-900 pt-2">
          <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-500">
            5. Unverified Scope
          </p>
          {card.unverifiedScopes.length === 0 ? (
            <p className="text-[11px] text-zinc-500">
              All declared scopes verified without blind spots.
            </p>
          ) : (
            <ul className="space-y-1">
              {card.unverifiedScopes.map((item, idx) => (
                <li
                  key={`${item.scope}-${String(idx)}`}
                  className="flex items-start gap-2 border border-amber-900/60 bg-amber-950/20 px-2.5 py-1.5 text-[11px] text-amber-200"
                >
                  <span className="mt-1 h-1.5 w-1.5 shrink-0 rounded-full bg-amber-400" />
                  <div className="min-w-0">
                    <span className="font-mono">{item.scope}</span>
                    <span className="text-amber-300/90"> — {item.reason}</span>
                  </div>
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>

      <div className="border-t border-zinc-900 pt-2">
        <button
          type="button"
          aria-expanded={diffExpanded}
          onClick={() => {
            setDiffExpanded((prev) => !prev);
          }}
          className="inline-flex items-center gap-1.5 border border-zinc-800 bg-zinc-900/40 px-2.5 py-1 font-mono text-[11px] text-zinc-300 hover:bg-zinc-900"
        >
          {diffExpanded ? (
            <ChevronDownIcon className="h-3.5 w-3.5" />
          ) : (
            <ChevronRightIcon className="h-3.5 w-3.5" />
          )}
          <span>
            Raw Diff Summary ({String(card.rawDiffLineCount)} lines
            {card.diffTruncated ? " · truncated" : ""})
          </span>
        </button>

        {diffExpanded && (
          <pre className="mt-2 max-h-56 overflow-auto border border-zinc-800 bg-zinc-900/40 p-2.5 font-mono text-[11px] text-zinc-300">
            {card.rawDiffSummary || "No raw diff attached."}
          </pre>
        )}
      </div>
    </article>
  );
}
