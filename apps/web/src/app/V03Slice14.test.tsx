import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, describe, expect, it, vi } from "vitest";
import type {
  ArenaTopicDetail,
  CapabilityDefinition,
  CapabilityKey,
  DocCheckResult,
  DocCheckRule,
  PipelineRun,
  ReleaseRecord,
  Team,
  TriageInboxItem,
  TrustProofCard as TrustProofCardType,
} from "../api/types.ts";
import { TriageInboxDrawer } from "../features/approvals/TriageInboxDrawer.tsx";
import { BranchArenaView } from "../features/arena/BranchArenaView.tsx";
import { PipelinesChecksView } from "../features/pipelines/PipelinesChecksView.tsx";
import { SettingsDrawer } from "../features/settings/SettingsDrawer.tsx";
import { TrustProofCard } from "../shared/ui/TrustProofCard.tsx";
import { App } from "./App.tsx";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  window.localStorage.clear();
  window.history.pushState({}, "", "/");
});

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function requestUrl(input: RequestInfo | URL): string {
  if (typeof input === "string") {
    return input;
  }
  if (input instanceof URL) {
    return input.toString();
  }
  return input.url;
}

function requestMethod(input: RequestInfo | URL, init?: RequestInit): string {
  return (
    init?.method ??
    (typeof input !== "string" && !(input instanceof URL)
      ? input.method
      : "GET")
  ).toUpperCase();
}

async function readRequestJson(
  input: RequestInfo | URL,
  init?: RequestInit,
): Promise<Record<string, unknown>> {
  if (typeof init?.body === "string") {
    return (init.body === "" ? {} : JSON.parse(init.body)) as Record<
      string,
      unknown
    >;
  }
  if (typeof input !== "string" && !(input instanceof URL)) {
    const text = await input.clone().text();
    return (text === "" ? {} : JSON.parse(text)) as Record<string, unknown>;
  }
  return {};
}

const EMOJI_REGEX = /[\u{1F300}-\u{1FAFF}\u{2600}-\u{27BF}]/u;

describe("Slice 14: Trust Proof Card, Doc Check & Release Gates (35/35)", () => {
  it("renders zero Slice 14 DOM and zero Slice 14 queries on Day-0 teams", async () => {
    const teamId = "10101010-1010-4000-8000-000000000501";
    const memberId = "20202020-2020-4000-8000-000000000501";
    const day0Caps: CapabilityKey[] = [
      "team_space_core",
      "my_desk_cli",
      "workspace_sleep_limit",
      "model_auth_core",
      "simple_task_board",
      "task_branch_launch",
      "branch_arena_core",
      "preview_artifacts",
      "arena_compare_pins",
      "arena_adopt_cleanup",
    ];
    const team: Team = {
      id: teamId,
      name: "Day0-S14",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      enabledCapabilities: day0Caps,
      currentMemberId: memberId,
      currentMemberIsOwner: true,
      createdAt: "2026-12-06T00:00:00Z",
    };

    const calledUrls: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = requestUrl(input);
        calledUrls.push(url);
        if (url.endsWith("/api/v1/auth/me")) {
          return Promise.resolve(
            jsonResponse({
              user: {
                id: "90909090-9090-4000-8000-000000000501",
                email: "alice@hymn.dev",
                displayName: "Alice",
                createdAt: "2026-12-06T00:00:00Z",
              },
              teams: [team],
            }),
          );
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    const { container } = render(<App />);
    await screen.findByText("My Desk");
    expect(
      screen.queryByRole("button", { name: "Pipelines & Checks" }),
    ).toBeNull();
    expect(screen.queryByRole("button", { name: "Open triage inbox" })).toBeNull();
    expect(
      calledUrls.some(
        (u) =>
          u.includes("/proof-cards") ||
          u.includes("/doc-check/") ||
          u.includes("/releases") ||
          u.includes("/triage"),
      ),
    ).toBe(false);
    expect(EMOJI_REGEX.test(container.textContent)).toBe(false);
  });

  it("supports Pipelines Doc Check rules/run/remediation, stage reorder, Release Gate approve & 1-click rollback", async () => {
    const teamId = "10101010-1010-4000-8000-000000000502";
    const memberId = "20202020-2020-4000-8000-000000000502";
    const runId = "30303030-3030-4000-8000-000000000502";
    const ruleId = "40404040-4040-4000-8000-000000000502";
    const rel1Id = "50505050-5050-4000-8000-000000000501";
    const rel2Id = "50505050-5050-4000-8000-000000000502";
    const relRestoredId = "50505050-5050-4000-8000-000000000503";

    const team: Team = {
      id: teamId,
      name: "Delivery-S14",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      enabledCapabilities: [
        "team_space_core",
        "my_desk_cli",
        "simple_task_board",
        "pipeline_track",
        "dco_gate",
        "doc_check",
        "release_gate_rollback",
        "trust_proof_card",
      ],
      currentMemberId: memberId,
      currentMemberIsOwner: true,
      createdAt: "2026-12-06T00:00:00Z",
    };

    const runState: PipelineRun = {
      id: runId,
      teamId,
      branchName: "feat/release-v1",
      baseBranch: "main",
      commitSha: "deadbeef",
      status: "pending",
      triggerSource: "manual",
      rawConfigYaml: "",
      stages: [
        {
          id: "60606060-6060-4000-8000-000000000501",
          runId,
          stageKey: "checkout",
          label: "Checkout",
          position: 0,
          status: "passed",
          summary: "checked out",
          rawLog: "",
          metadataJson: "{}",
          updatedAt: "2026-12-06T00:00:00Z",
        },
        {
          id: "60606060-6060-4000-8000-000000000502",
          runId,
          stageKey: "doc_check",
          label: "Doc Check",
          position: 1,
          status: "pending",
          summary: "",
          rawLog: "",
          metadataJson: "{}",
          updatedAt: "2026-12-06T00:00:00Z",
        },
        {
          id: "60606060-6060-4000-8000-000000000503",
          runId,
          stageKey: "release_approval",
          label: "Release Gate",
          position: 2,
          status: "pending",
          summary: "",
          rawLog: "",
          metadataJson: "{}",
          updatedAt: "2026-12-06T00:00:00Z",
        },
      ],
      createdAt: "2026-12-06T00:00:00Z",
      updatedAt: "2026-12-06T00:00:00Z",
    };

    const rules: DocCheckRule[] = [];
    const docResults: DocCheckResult[] = [{
      id: "70707070-7070-4000-8000-000000000504",
      teamId,
      runId: rel2Id,
      branchName: "other-branch",
      commitSha: "bbbb2222",
      enforcement: "block",
      status: "passed",
      freshnessStatus: "fresh",
      brokenLinks: [],
      lintIssues: [],
      missingDocUpdates: [],
      summary: "Other run succeeded",
      checkedAt: "2026-12-06T01:05:00Z",
    }];
    const releases: ReleaseRecord[] = [
      {
        id: "50505050-5050-4000-8000-000000000504",
        teamId,
        targetEnvironment: "prod",
        versionTag: "v0.9.0",
        commitSha: "bbbb2222",
        branchName: "main",
        imageOrArtifactRef: "ghcr.io/acme/hymn:v0.9.0",
        status: "released",
        isActive: false,
        requestedByName: "Alice",
        approvedByName: "Alice",
        decisionNote: "",
        rolledBackByName: "",
        rollbackReason: "",
        createdAt: "2026-12-06T00:05:00Z",
        updatedAt: "2026-12-06T00:10:00Z",
        approvedAt: "2026-12-06T00:10:00Z",
      },
      {
        id: rel1Id,
        teamId,
        targetEnvironment: "prod",
        versionTag: "v1.0.0",
        commitSha: "aaaa1111",
        branchName: "main",
        imageOrArtifactRef: "ghcr.io/acme/hymn:v1.0.0",
        status: "released",
        isActive: true,
        requestedByName: "Alice",
        approvedByName: "Alice",
        decisionNote: "Initial release",
        rolledBackByName: "",
        rollbackReason: "",
        createdAt: "2026-12-06T00:00:00Z",
        updatedAt: "2026-12-06T00:00:00Z",
        approvedAt: "2026-12-06T00:15:00Z",
      },
    ];
    let reorderCalled = false;

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);
        if (url.endsWith(`/api/v1/teams/${teamId}/pipelines`) && method === "GET") {
          return jsonResponse({ items: [runState] });
        }
        if (
          url.endsWith(`/api/v1/teams/${teamId}/pipelines/${runId}/stages/reorder`) &&
          method === "PATCH"
        ) {
          reorderCalled = true;
          const body = await readRequestJson(input, init);
          const ids = body["stageIds"] as string[];
          const byId = new Map(runState.stages.map((s) => [s.id, s]));
          runState.stages = ids
            .map((id, idx) => {
              const s = byId.get(id);
              return s !== undefined ? { ...s, position: idx } : undefined;
            })
            .filter((s): s is NonNullable<typeof s> => s !== undefined);
          return jsonResponse(runState);
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/pipelines/doc-check/rules`) && method === "GET") {
          return jsonResponse({ items: rules });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/pipelines/doc-check/rules`) && method === "POST") {
          const body = await readRequestJson(input, init);
          const created: DocCheckRule = {
            id: ruleId,
            teamId,
            name: String(body["name"]),
            sourceGlob: String(body["sourceGlob"]),
            requiredDocGlobs: body["requiredDocGlobs"] as string[],
            enforcement: (body["enforcement"] as "warn" | "block" | undefined) ?? "warn",
            enabled: true,
            createdAt: "2026-12-06T01:00:00Z",
            updatedAt: "2026-12-06T01:00:00Z",
          };
          rules.push(created);
          return jsonResponse(created, 201);
        }
        if (
          url.endsWith(`/api/v1/teams/${teamId}/pipelines/doc-check/rules/${ruleId}`) &&
          method === "DELETE"
        ) {
          rules.splice(0, rules.length);
          return new Response(null, { status: 204 });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/pipelines/doc-check/results`) && method === "GET") {
          return jsonResponse({ items: docResults });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/pipelines/doc-check/run`) && method === "POST") {
          const res: DocCheckResult = {
            id: "70707070-7070-4000-8000-000000000502",
            teamId,
            runId,
            branchName: "feat/release-v1",
            commitSha: "deadbeef",
            enforcement: "block",
            status: "failed",
            brokenLinks: [
              {
                docPath: "docs/guide.md",
                line: 3,
                target: "./missing.md",
                reason: "target file not found",
              },
            ],
            lintIssues: [
              {
                docPath: "docs/guide.md",
                line: 5,
                ruleId: "MD001",
                severity: "warning",
                message: "Heading level jumped from H1 to H3",
              },
            ],
            missingDocUpdates: [
              {
                ruleName: "API contract docs",
                sourceGlob: "apps/server/internal/api/**",
                matchedSources: ["apps/server/internal/api/routes.go"],
                requiredDocGlobs: ["docs/api/**"],
                enforcement: "block",
              },
            ],
            freshnessStatus: "stale",
            summary: "1 broken link(s), 1 lint issue(s), 1 missing doc update(s)",
            checkedAt: "2026-12-06T01:05:00Z",
          };
          docResults.unshift(res);
          const docStage = runState.stages.find((s) => s.stageKey === "doc_check");
          if (docStage !== undefined) {
            docStage.status = "failed";
          }
          runState.status = "failed";
          return jsonResponse(res);
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/releases`) && method === "GET") {
          return jsonResponse({ items: releases });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/releases`) && method === "POST") {
          const body = await readRequestJson(input, init);
          const created: ReleaseRecord = {
            id: rel2Id,
            teamId,
            targetEnvironment: String(body["targetEnvironment"]),
            versionTag: String(body["versionTag"]),
            commitSha: String(body["commitSha"]),
            branchName: String(body["branchName"]),
            imageOrArtifactRef: String(body["imageOrArtifactRef"]),
            status: "waiting_approval",
            isActive: false,
            previousReleaseId: rel1Id,
            requestedByName: "Alice",
            approvedByName: "",
            decisionNote: "",
            rolledBackByName: "",
            rollbackReason: "",
            createdAt: "2026-12-06T01:10:00Z",
            updatedAt: "2026-12-06T01:10:00Z",
          };
          releases.unshift(created);
          return jsonResponse(created, 201);
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/releases/${rel2Id}/decide`) && method === "POST") {
          const target = releases.find((r) => r.id === rel2Id);
          if (target !== undefined) {
            target.status = "released";
            for (const release of releases) release.isActive = release.id === target.id;
            target.approvedByName = "Alice";
          }
          return jsonResponse(target);
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/releases/${rel2Id}/rollback`) && method === "POST") {
          const body = await readRequestJson(input, init);
          const orig = releases.find((r) => r.id === rel2Id);
          if (orig !== undefined) {
            orig.status = "rolled_back";
            orig.isActive = false;
            orig.rollbackReason =
              typeof body["reason"] === "string" ? body["reason"] : "";
          }
          const restored: ReleaseRecord = {
            id: relRestoredId,
            teamId,
            targetEnvironment: "prod",
            versionTag: "v1.0.0",
            commitSha: "aaaa1111",
            branchName: "main",
            imageOrArtifactRef: "ghcr.io/acme/hymn:v1.0.0",
            status: "released",
            isActive: true,
            previousReleaseId: rel2Id,
            requestedByName: "Alice",
            approvedByName: "Alice",
            decisionNote: "Rollback from v1.1.0",
            rolledBackByName: "",
            rollbackReason: "",
            createdAt: "2026-12-06T01:20:00Z",
            updatedAt: "2026-12-06T01:20:00Z",
          };
          releases.unshift(restored);
          return jsonResponse({ rolledBack: orig, restored });
        }
        return jsonResponse({ items: [] });
      }),
    );

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const { container } = render(
      <QueryClientProvider client={qc}>
        <PipelinesChecksView team={team} />
      </QueryClientProvider>,
    );

    // Reorder existing stage block.
    await screen.findByText("Not checked");
    expect(screen.queryByText("DOC PASS")).toBeNull();
    await screen.findByLabelText("Rollback reason for v1.0.0");
    expect(screen.queryByLabelText("Rollback reason for v0.9.0")).toBeNull();
    const moveDocEarlierBtn = await screen.findByRole("button", {
      name: "Move stage Doc Check earlier",
    });
    fireEvent.click(moveDocEarlierBtn);
    await waitFor(() => {
      expect(reorderCalled).toBe(true);
    });

    // Add a Doc Check rule, then run Doc Check and verify remediation card.
    fireEvent.change(screen.getByLabelText("Doc rule name"), {
      target: { value: "API contract docs" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Add Rule" }));
    await screen.findByText("API contract docs");

    fireEvent.click(screen.getByRole("button", { name: "Run Doc Check" }));
    await screen.findByLabelText("Doc Check remediation");
    expect(screen.getAllByText("DOC FAIL").length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText(/MD001/)).not.toBeNull();
    expect(screen.getByText(/target file not found/)).not.toBeNull();

    // Request release v1.1.0, approve it, then 1-click rollback.
    fireEvent.change(screen.getByLabelText("Version tag"), {
      target: { value: "v1.1.0" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Request Release" }));
    await screen.findByRole("button", { name: "Approve Release" });
    fireEvent.click(screen.getByRole("button", { name: "Approve Release" }));

    await screen.findByLabelText("Rollback reason for v1.1.0");
    fireEvent.change(screen.getByLabelText("Rollback reason for v1.1.0"), {
      target: { value: "Checkout error spike" },
    });
    const rollbackButtons = screen.getAllByRole("button", { name: "Rollback" });
    const firstRollback = rollbackButtons[0];
    expect(firstRollback).toBeDefined();
    if (firstRollback !== undefined) {
      fireEvent.click(firstRollback);
    }
    await screen.findByText(/Rollback from v1.1.0/);
    expect(EMOJI_REGEX.test(container.textContent)).toBe(false);
  });

  it("renders TrustProofCard blind spots, same-origin warning, http(s)-guarded previewUrl, and collapsible raw diff", () => {
    const card: TrustProofCardType = {
      id: "80808080-8080-4000-8000-000000000501",
      teamId: "10101010-1010-4000-8000-000000000501",
      branchName: "feat/pay-v2",
      baseBranch: "main",
      commitSha: "abcdef12",
      prNumber: 58,
      builderEngine: "claude_code",
      verifierEngine: "claude_code",
      heterogeneousVerified: false,
      fallbackSameOrigin: true,
      verifierReadonly: true,
      verifierEgressAllowlisted: true,
      overallStatus: "attention_required",
      acceptanceCriteria: [
        { name: "Payment idempotency", status: "passed", detail: "14/14" },
      ],
      visualContractSummary: {
        kind: "web",
        previewUrl: "javascript:alert(1)",
        screenshotUrl: "https://cdn.hymn.test/shot.png",
        hasOpenapiDiff: true,
        breakingChanges: 1,
        openapiSummary: "",
        perfSummary: "p99 18ms",
      },
      qaSignals: {
        dcoStatus: "passed",
        docCheckStatus: "warning",
        freshnessStatus: "stale",
        replayEventCount: 9,
        replayDurationMs: 3200,
        replaySummary: "[+0.0s] click #pay",
      },
      topRisks: [
        {
          severity: "high",
          title: "Missing retry lock",
          filePath: "pay/refund.go",
          line: 42,
          detail: "Concurrent duplicate refunds possible",
        },
      ],
      unverifiedScopes: [
        {
          scope: "payment_sandbox",
          reason: "External gateway sandbox unreachable",
        },
      ],
      rawDiffSummary: "+func Refund() error { return nil }",
      rawDiffLineCount: 842,
      diffTruncated: true,
      generatedByName: "Alice",
      createdAt: "2026-12-06T00:00:00Z",
      updatedAt: "2026-12-06T00:00:00Z",
    };

    const { container } = render(<TrustProofCard card={card} />);
    expect(screen.getByText("Same-Origin Isolated Review")).not.toBeNull();
    expect(screen.getByText("payment_sandbox")).not.toBeNull();
    expect(screen.getByText("pay/refund.go:42")).not.toBeNull();
    // Unsafe javascript: previewUrl must NOT be rendered as an Open Preview link; safe https screenshot IS rendered.
    expect(screen.queryByRole("link", { name: "Open Preview" })).toBeNull();
    expect(screen.getByRole("link", { name: "Screenshot" })).not.toBeNull();

    // Raw diff is collapsed by default, then expands on click.
    expect(
      screen.queryByText("+func Refund() error { return nil }"),
    ).toBeNull();
    fireEvent.click(
      screen.getByRole("button", { name: /Raw Diff Summary/i }),
    );
    expect(
      screen.getByText("+func Refund() error { return nil }"),
    ).not.toBeNull();
    expect(EMOJI_REGEX.test(container.textContent)).toBe(false);
  });

  it("handles Arena proof card errors honestly, generates proof cards, and handles DOC_CHECK_FAILED on Adopt", async () => {
    const teamId = "10101010-1010-4000-8000-000000000503";
    const topicId = "20202020-2020-4000-8000-000000000503";
    const candId = "30303030-3030-4000-8000-000000000503";
    const team: Team = {
      id: teamId,
      name: "Arena-S14",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      enabledCapabilities: [
        "team_space_core",
        "branch_arena_core",
        "preview_artifacts",
        "arena_adopt_cleanup",
        "trust_proof_card",
        "doc_check",
      ],
      currentMemberId: "40404040-4040-4000-8000-000000000503",
      currentMemberIsOwner: true,
      createdAt: "2026-12-06T00:00:00Z",
    };

    const detail: ArenaTopicDetail = {
      topic: {
        id: topicId,
        teamId,
        title: "Checkout Flow",
        description: "",
        baseBranch: "main",
        baseCommitSha: "abc1234",
        status: "open",
        candidateCount: 1,
        voteCount: 0,
        createdByMemberId: team.currentMemberId,
        createdAt: "2026-12-06T00:00:00Z",
        updatedAt: "2026-12-06T00:00:00Z",
      },
      candidates: [
        {
          id: candId,
          teamId,
          topicId,
          memberId: team.currentMemberId,
          memberDisplayName: "Alice",
          branchName: "arena/checkout-a",
          label: "Option A",
          previewContainerId: "",
          previewRouteSlug: "opt-a",
          canonicalPreviewHost: "opt-a.preview.hymn.test",
          status: "ready",
          cleanupStatus: "none",
          cleanupError: "",
          voteCount: 0,
          callerVoted: false,
          artifacts: [],
          createdAt: "2026-12-06T00:00:00Z",
          updatedAt: "2026-12-06T00:00:00Z",
        },
      ],
      pins: [],
    };

    let failProofList = true;
    const cards: TrustProofCardType[] = [];
    const onOpenPipelines = vi.fn();

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);
        if (url.endsWith(`/api/v1/teams/${teamId}/arena/topics`) && method === "GET") {
          return Promise.resolve(jsonResponse({ items: [detail.topic] }));
        }
        if (
          url.endsWith(`/api/v1/teams/${teamId}/arena/topics/${topicId}`) &&
          method === "GET"
        ) {
          return Promise.resolve(jsonResponse(detail));
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/proof-cards`) && method === "GET") {
          if (failProofList) {
            return Promise.resolve(
              jsonResponse(
                { code: "SOURCE_UNAVAILABLE", message: "proof store offline" },
                503,
              ),
            );
          }
          return Promise.resolve(jsonResponse({ items: cards }));
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/proof-cards`) && method === "POST") {
          const generated: TrustProofCardType = {
            id: "90909090-9090-4000-8000-000000000503",
            teamId,
            candidateId: candId,
            branchName: "arena/checkout-a",
            baseBranch: "main",
            commitSha: "",
            prNumber: 0,
            builderEngine: "claude_code",
            verifierEngine: "codex",
            heterogeneousVerified: true,
            fallbackSameOrigin: false,
            verifierReadonly: true,
            verifierEgressAllowlisted: true,
            overallStatus: "attention_required",
            acceptanceCriteria: [
              { name: "Preview & build checks", status: "unverified", detail: "no artifact" },
            ],
            visualContractSummary: {
              kind: "",
              previewUrl: "",
              screenshotUrl: "",
              hasOpenapiDiff: false,
              breakingChanges: 0,
              openapiSummary: "",
              perfSummary: "",
            },
            qaSignals: {
              dcoStatus: "unknown",
              docCheckStatus: "unknown",
              freshnessStatus: "unknown",
              replayEventCount: 0,
              replayDurationMs: 0,
              replaySummary: "",
            },
            topRisks: [],
            unverifiedScopes: [
              { scope: "criterion:Preview & build checks", reason: "unverified" },
            ],
            rawDiffSummary: "",
            rawDiffLineCount: 0,
            diffTruncated: false,
            generatedByName: "Alice",
            createdAt: "2026-12-06T00:00:00Z",
            updatedAt: "2026-12-06T00:00:00Z",
          };
          cards.unshift(generated);
          failProofList = false;
          return Promise.resolve(jsonResponse(generated, 201));
        }
        if (
          url.endsWith(`/api/v1/teams/${teamId}/arena/topics/${topicId}/adopt`) &&
          method === "POST"
        ) {
          return Promise.resolve(
            jsonResponse(
              {
                code: "DOC_CHECK_FAILED",
                message: "Doc Check required for branch arena/checkout-a before merge",
              },
              409,
            ),
          );
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    render(
      <QueryClientProvider client={qc}>
        <BranchArenaView
          team={team}
          onOpenDeskForWorkspace={vi.fn()}
          onOpenPipelines={onOpenPipelines}
        />
      </QueryClientProvider>,
    );

    // Honest role="alert" when proof-cards query fails!
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("proof store offline");

    // Generate proof card & render it on the candidate.
    fireEvent.click(screen.getByRole("button", { name: "Generate Proof Card" }));
    await screen.findByText(/claude_code -> codex/);

    // Adopt & Merge blocked by 409 DOC_CHECK_FAILED shows Open Pipelines & Checks jump button.
    fireEvent.click(screen.getByRole("button", { name: "Adopt & Merge" }));
    fireEvent.click(
      screen.getByRole("button", { name: "Confirm Adopt & Cleanup" }),
    );
    const jumpBtn = await screen.findByRole("button", {
      name: "Open Pipelines & Checks",
    });
    fireEvent.click(jumpBtn);
    expect(onOpenPipelines).toHaveBeenCalledTimes(1);
  });

  it("surfaces release_gate items in TriageInboxDrawer and removes static placeholders from SettingsDrawer", async () => {
    const teamId = "10101010-1010-4000-8000-000000000504";
    const relId = "60606060-6060-4000-8000-000000000504";
    const items: TriageInboxItem[] = [
      {
        id: `release_gate:${relId}`,
        kind: "release_gate",
        title: "Release · v1.2.0 -> prod",
        subtitle: "Bob · main (ghcr.io/acme/hymn:v1.2.0)",
        status: "waiting_approval",
        actionHint: "Approve or reject release",
        resourcePath: "/team/delivery",
        targetId: relId,
        createdAt: "2026-12-06T02:00:00Z",
        canApprove: true,
      },
    ];
    let decideCalls = 0;

    const all35Caps: CapabilityDefinition[] = [
      { key: "team_space_core", featureId: "F1.1", release: "v0.1", defaultEnabled: true, shipped: true },
      { key: "trust_proof_card", featureId: "F3.7", release: "v0.3", defaultEnabled: false, shipped: true },
      { key: "doc_check", featureId: "F6.4", release: "v0.3", defaultEnabled: false, shipped: true },
      { key: "release_gate_rollback", featureId: "F6.5", release: "v0.3", defaultEnabled: false, shipped: true },
    ];

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);
        if (url.endsWith(`/api/v1/teams/${teamId}/releases/${relId}/decide`) && method === "POST") {
          decideCalls++;
          return Promise.resolve(jsonResponse({ id: relId, status: "released" }));
        }
        if (url.endsWith("/api/v1/capabilities") && method === "GET") {
          return Promise.resolve(jsonResponse({ items: all35Caps }));
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    render(
      <QueryClientProvider client={qc}>
        <TriageInboxDrawer
          open
          teamId={teamId}
          teamName="Release-Team"
          items={items}
          approvals={[]}
          isLoading={false}
          errorMessage={null}
          onRefresh={vi.fn()}
          onNavigateDesk={vi.fn()}
          onOpenBugDetail={vi.fn()}
          onClose={vi.fn()}
        />
      </QueryClientProvider>,
    );

    await screen.findByText("Release · v1.2.0 -> prod");
    expect(screen.getByRole("button", { name: "Approve" })).not.toBeNull();
    expect(screen.getByRole("button", { name: "Reject" })).not.toBeNull();

    // Shortcut "3" approves the selected release_gate item!
    fireEvent.keyDown(window, { key: "3" });
    await waitFor(() => {
      expect(decideCalls).toBe(1);
    });

    cleanup();

    const team: Team = {
      id: teamId,
      name: "Release-Team",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      enabledCapabilities: ["team_space_core"],
      currentMemberId: "20202020-2020-4000-8000-000000000504",
      currentMemberIsOwner: true,
      createdAt: "2026-12-06T00:00:00Z",
    };

    const { container } = render(
      <QueryClientProvider client={qc}>
        <SettingsDrawer
          open
          activeTab="capabilities"
          onTabChange={vi.fn()}
          team={team}
          onTeamUpdated={vi.fn()}
          onClose={vi.fn()}
        />
      </QueryClientProvider>,
    );

    await screen.findByLabelText("Toggle trust_proof_card");
    expect(screen.getByLabelText("Toggle doc_check")).not.toBeNull();
    expect(screen.getByLabelText("Toggle release_gate_rollback")).not.toBeNull();
    expect(screen.queryByText("Trust Proof Card & Doc Gates")).toBeNull();
    expect(EMOJI_REGEX.test(container.textContent)).toBe(false);
  });

  it("surfaces role=alert for repos, workspaces, and dco/checks failures and syncs composerBlocks when Slice 14 capabilities toggle while mounted", async () => {
    const teamId = "10101010-1010-4000-8000-000000000505";
    const memberId = "20202020-2020-4000-8000-000000000505";
    const teamFull: Team = {
      id: teamId,
      name: "Errors-S14",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      enabledCapabilities: [
        "team_space_core",
        "my_desk_cli",
        "simple_task_board",
        "pipeline_track",
        "dco_gate",
        "doc_check",
      ],
      currentMemberId: memberId,
      currentMemberIsOwner: true,
      createdAt: "2026-12-06T00:00:00Z",
    };

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = requestUrl(input);
        if (url.endsWith(`/api/v1/teams/${teamId}/repos`)) {
          return Promise.resolve(
            jsonResponse({ code: "SOURCE_UNAVAILABLE", message: "repos backend offline" }, 503),
          );
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/workspaces`)) {
          return Promise.resolve(
            jsonResponse({ code: "ACL_DENIED", message: "workspaces forbidden" }, 403),
          );
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/pipelines/dco/checks`)) {
          return Promise.resolve(
            jsonResponse({ code: "SOURCE_UNAVAILABLE", message: "dco ledger unavailable" }, 503),
          );
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    const qc1 = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    render(
      <QueryClientProvider client={qc1}>
        <PipelinesChecksView team={teamFull} />
      </QueryClientProvider>,
    );

    await waitFor(() => {
      const alerts = screen.getAllByRole("alert");
      const texts = alerts.map((a) => a.textContent);
      expect(texts.some((t) => t.includes("repos backend offline"))).toBe(true);
      expect(texts.some((t) => t.includes("workspaces forbidden"))).toBe(true);
      expect(texts.some((t) => t.includes("dco ledger unavailable"))).toBe(true);
    });

    cleanup();

    // Verify composerBlocks updates when doc_check, trust_proof_card, and release_gate_rollback are enabled while mounted.
    const teamBase: Team = {
      ...teamFull,
      enabledCapabilities: ["team_space_core", "pipeline_track"],
    };
    const teamUpdated: Team = {
      ...teamFull,
      enabledCapabilities: [
        "team_space_core",
        "pipeline_track",
        "doc_check",
        "trust_proof_card",
        "release_gate_rollback",
      ],
    };

    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.resolve(jsonResponse({ items: [] }))),
    );

    const qc2 = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const { rerender } = render(
      <QueryClientProvider client={qc2}>
        <PipelinesChecksView team={teamBase} />
      </QueryClientProvider>,
    );

    fireEvent.click(
      screen.getByRole("button", { name: "Configure Pipeline Blocks" }),
    );
    expect(screen.queryByLabelText("Include Doc Check block")).toBeNull();
    expect(screen.queryByLabelText("Include Trust Proof block")).toBeNull();
    expect(screen.queryByLabelText("Include Release Gate block")).toBeNull();

    rerender(
      <QueryClientProvider client={qc2}>
        <PipelinesChecksView team={teamUpdated} />
      </QueryClientProvider>,
    );

    expect(screen.getByLabelText("Include Doc Check block")).not.toBeNull();
    expect(screen.getByLabelText("Include Trust Proof block")).not.toBeNull();
    expect(screen.getByLabelText("Include Release Gate block")).not.toBeNull();
  });
});
