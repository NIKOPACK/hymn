import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type {
  ArenaCandidate,
  ArenaGuestFeedbackResponse,
  ArenaPinComment,
  ArenaShareLink,
  ArenaSynthesis,
  ArenaTopicDetail,
  ArenaTopicSummary,
  CapabilityKey,
  FileLaneClaim,
  FileLaneCollision,
  PublicReviewTopicResponse,
  Team,
} from "../api/types.ts";
import { App } from "./App.tsx";

afterEach(() => {
  cleanup();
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

describe("Slice 11: File-Lane Guardrails, Hybrid Synthesis & Shareable Review Links", () => {
  it("renders zero Slice 11 DOM and makes zero Slice 11 API calls on Day-0 teams", async () => {
    const teamId = "10101010-1010-4000-8000-000000000201";
    const memberId = "20202020-2020-4000-8000-000000000201";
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
      name: "Day0-S11",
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
                id: "90909090-9090-4000-8000-000000000201",
                email: "alice@hymn.dev",
                displayName: "Alice",
                createdAt: "2026-12-06T00:00:00Z",
              },
              teams: [team],
            }),
          );
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/workspaces`)) {
          return Promise.resolve(
            jsonResponse({
              items: [
                {
                  id: "30303030-3030-4000-8000-000000000201",
                  teamId,
                  memberId,
                  name: "desk-day0",
                  branchName: "feat/day0",
                  status: "running",
                  harnessType: "t3_code",
                  harnessUrl: "",
                  credentialMountPolicy: "per_member_volume",
                  directLoginAllowed: true,
                  upstreamSecretsInWorkspace: false,
                  cpuMillicores: 2000,
                  memoryMb: 2048,
                  idleTimeoutMinutes: 30,
                  lastActiveAt: "2026-12-06T00:00:00Z",
                  createdAt: "2026-12-06T00:00:00Z",
                  updatedAt: "2026-12-06T00:00:00Z",
                },
              ],
            }),
          );
        }
        if (url.endsWith("/model-auth/budget")) {
          return Promise.resolve(
            jsonResponse({
              teamId,
              usedCents: 0,
              limitCents: 0,
              percentUsed: 0,
              currentRpm: 0,
              rpmLimit: 0,
              status: "ok",
              monthStart: "2026-12-01T00:00:00Z",
            }),
          );
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    render(<App />);
    await screen.findByRole("heading", { name: "My Desk" });
    await screen.findByText("T3 Code Session");

    expect(
      screen.queryByRole("button", { name: "File lane collision guard" }),
    ).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Branch Arena" }));
    fireEvent.click(screen.getByRole("tab", { name: "Arena" }));
    await screen.findByRole("button", { name: "New Exploration" });
    expect(
      screen.queryByRole("button", { name: /Synthesize Selected/i }),
    ).toBeNull();
    expect(screen.queryByRole("button", { name: "Share Link" })).toBeNull();

    expect(
      calledUrls.some(
        (u) =>
          u.includes("/file-lanes") ||
          u.includes("/syntheses") ||
          u.includes("/share-links") ||
          u.includes("/guest-feedback"),
      ),
    ).toBe(false);
  });

  it("supports My Desk File-Lane Collision Pill, Branch Arena Hybrid Synthesis & Share Links, honest errors, and zero emojis", async () => {
    const teamId = "10101010-1010-4000-8000-000000000202";
    const memberId = "20202020-2020-4000-8000-000000000202";
    const otherMemberId = "20202020-2020-4000-8000-000000000299";
    const wsId = "30303030-3030-4000-8000-000000000202";
    const topicId = "40404040-4040-4000-8000-000000000202";
    const candAId = "50505050-5050-4000-8000-000000000201";
    const candBId = "50505050-5050-4000-8000-000000000202";
    const candHybId = "50505050-5050-4000-8000-000000000203";
    const pin1Id = "60606060-6060-4000-8000-000000000201";
    const pin2Id = "60606060-6060-4000-8000-000000000202";
    const linkId = "70707070-7070-4000-8000-000000000201";

    const enabledCaps: CapabilityKey[] = [
      "team_space_core",
      "my_desk_cli",
      "simple_task_board",
      "branch_arena_core",
      "preview_artifacts",
      "arena_compare_pins",
      "file_lane_guard",
      "hybrid_synthesis",
      "shareable_review_link",
    ];
    const team: Team = {
      id: teamId,
      name: "Slice11-Team",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      enabledCapabilities: enabledCaps,
      currentMemberId: memberId,
      currentMemberIsOwner: true,
      createdAt: "2026-12-06T00:00:00Z",
    };

    const claims: FileLaneClaim[] = [
      {
        id: "80808080-8080-4000-8000-000000000001",
        teamId,
        memberId: otherMemberId,
        memberDisplayName: "Bob",
        branchName: "arena/var-a",
        laneMode: "soft",
        paths: ["src/pay/refund.ts"],
        harnessType: "codex",
        lastHeartbeatAt: "2026-12-06T10:00:00Z",
        expiresAt: "2026-12-06T10:10:00Z",
        createdAt: "2026-12-06T10:00:00Z",
        updatedAt: "2026-12-06T10:00:00Z",
      },
    ];
    let collisions: FileLaneCollision[] = [
      {
        id: "81818181-8181-4000-8000-000000000001",
        teamId,
        path: "src/pay/refund.ts",
        activeClaimId: "80808080-8080-4000-8000-000000000001",
        collidingClaimId: "80808080-8080-4000-8000-000000000002",
        activeMemberId: memberId,
        activeMemberDisplayName: "Alice",
        collidingMemberId: otherMemberId,
        collidingMemberDisplayName: "Bob",
        activeBranchName: "feat/pay-v2",
        collidingBranchName: "arena/var-a",
        severity: "warning",
        status: "open",
        avoidanceHint:
          "COLLISION WARNING: Bob (codex on arena/var-a) is actively editing src/pay/refund.ts.",
        createdAt: "2026-12-06T10:00:00Z",
        updatedAt: "2026-12-06T10:00:00Z",
      },
      {
        id: "81818181-8181-4000-8000-000000000002",
        teamId,
        path: "src/pay/webhook.ts",
        activeClaimId: "80808080-8080-4000-8000-000000000001",
        collidingClaimId: "80808080-8080-4000-8000-000000000002",
        activeMemberId: memberId,
        activeMemberDisplayName: "Alice",
        collidingMemberId: otherMemberId,
        collidingMemberDisplayName: "Bob",
        activeBranchName: "feat/pay-v2",
        collidingBranchName: "arena/var-a",
        severity: "warning",
        status: "open",
        avoidanceHint:
          "COLLISION WARNING: Bob (codex on arena/var-a) is actively editing src/pay/webhook.ts.",
        createdAt: "2026-12-06T10:00:05Z",
        updatedAt: "2026-12-06T10:00:05Z",
      },
    ];

    const topicSummary: ArenaTopicSummary = {
      id: topicId,
      teamId,
      title: "Checkout v2",
      description: "Compare variants",
      baseBranch: "main",
      baseCommitSha: "abc1234",
      status: "open",
      candidateCount: 2,
      voteCount: 0,
      createdByMemberId: memberId,
      createdAt: "2026-12-06T10:00:00Z",
      updatedAt: "2026-12-06T10:00:00Z",
    };

    const candidates: ArenaCandidate[] = [
      {
        id: candAId,
        teamId,
        topicId,
        memberId: otherMemberId,
        memberDisplayName: "Bob",
        branchName: "arena/var-a",
        label: "Variant A",
        previewContainerId: "",
        previewRouteSlug: "var-a-1",
        canonicalPreviewHost: "var-a-1.preview.localhost",
        status: "ready",
        cleanupStatus: "none",
        cleanupError: "",
        voteCount: 2,
        callerVoted: false,
        artifacts: [],
        createdAt: "2026-12-06T10:01:00Z",
        updatedAt: "2026-12-06T10:01:00Z",
      },
      {
        id: candBId,
        teamId,
        topicId,
        memberId,
        memberDisplayName: "Alice",
        branchName: "arena/var-b",
        label: "Variant B",
        previewContainerId: "",
        previewRouteSlug: "var-b-1",
        canonicalPreviewHost: "var-b-1.preview.localhost",
        status: "ready",
        cleanupStatus: "none",
        cleanupError: "",
        voteCount: 1,
        callerVoted: false,
        artifacts: [],
        createdAt: "2026-12-06T10:02:00Z",
        updatedAt: "2026-12-06T10:02:00Z",
      },
    ];

    const pins: ArenaPinComment[] = [
      {
        id: pin1Id,
        teamId,
        topicId,
        candidateId: candAId,
        authorMemberId: memberId,
        authorDisplayName: "Alice",
        xPct: 20,
        yPct: 30,
        anchorPath: "",
        body: "Keep Variant A grid",
        resolved: false,
        createdAt: "2026-12-06T10:03:00Z",
        updatedAt: "2026-12-06T10:03:00Z",
      },
      {
        id: pin2Id,
        teamId,
        topicId,
        candidateId: candBId,
        authorMemberId: memberId,
        authorDisplayName: "Alice",
        xPct: 50,
        yPct: 60,
        anchorPath: "",
        body: "Keep Variant B motion",
        resolved: false,
        createdAt: "2026-12-06T10:04:00Z",
        updatedAt: "2026-12-06T10:04:00Z",
      },
    ];

    const syntheses: ArenaSynthesis[] = [];
    let shareLinks: ArenaShareLink[] = [];
    const guestFeedback: ArenaGuestFeedbackResponse = {
      pins: [
        {
          id: "91919191-9191-4000-8000-000000000001",
          candidateId: candAId,
          shareLinkId: linkId,
          guestName: "Client Design Lead",
          xPct: 40,
          yPct: 45,
          body: "Header typography looks sharp",
          createdAt: "2026-12-06T10:05:00Z",
        },
      ],
      voteTotals: [{ candidateId: candAId, guestVoteCount: 1 }],
    };

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);

        if (url.endsWith("/api/v1/auth/me")) {
          return jsonResponse({
            user: {
              id: "90909090-9090-4000-8000-000000000202",
              email: "alice@hymn.dev",
              displayName: "Alice",
              createdAt: "2026-12-06T00:00:00Z",
            },
            teams: [team],
          });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/workspaces`)) {
          return jsonResponse({
            items: [
              {
                id: wsId,
                teamId,
                memberId,
                name: "alice-desk",
                branchName: "feat/pay-v2",
                status: "running",
                harnessType: "t3_code",
                harnessUrl: "",
                credentialMountPolicy: "per_member_volume",
                directLoginAllowed: true,
                upstreamSecretsInWorkspace: false,
                cpuMillicores: 2000,
                memoryMb: 2048,
                idleTimeoutMinutes: 30,
                lastActiveAt: "2026-12-06T10:00:00Z",
                createdAt: "2026-12-06T10:00:00Z",
                updatedAt: "2026-12-06T10:00:00Z",
              },
            ],
          });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/file-lanes`) && method === "GET") {
          return jsonResponse({ claims, collisions });
        }
        if (
          url.endsWith(`/api/v1/teams/${teamId}/file-lanes/lock`) &&
          method === "PUT"
        ) {
          return jsonResponse(
            {
              code: "CONFLICT",
              message:
                "exclusive hard lane already held by Bob (arena/var-a) on src/pay/refund.ts",
            },
            409,
          );
        }
        if (
          url.includes(`/api/v1/teams/${teamId}/file-lanes/collisions/`) &&
          url.endsWith("/resolve") &&
          method === "POST"
        ) {
          const body = await readRequestJson(input, init);
          const colId = url.split("/").slice(-2)[0];
          const nextStatus =
            body["status"] === "resolved" ? "resolved" : "acknowledged";
          collisions = collisions.map((c) =>
            c.id === colId ? { ...c, status: nextStatus } : c,
          );
          const updated = collisions.find((c) => c.id === colId) ?? collisions[0];
          return jsonResponse(updated);
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/arena/topics`) && method === "GET") {
          return jsonResponse({ items: [topicSummary] });
        }
        if (
          url.endsWith(`/api/v1/teams/${teamId}/arena/topics/${topicId}`) &&
          method === "GET"
        ) {
          const detail: ArenaTopicDetail = {
            topic: { ...topicSummary, candidateCount: candidates.length },
            candidates,
            pins,
          };
          return jsonResponse(detail);
        }
        if (
          url.endsWith(`/api/v1/teams/${teamId}/arena/topics/${topicId}/syntheses`) &&
          method === "GET"
        ) {
          return jsonResponse({ items: syntheses });
        }
        if (
          url.endsWith(`/api/v1/teams/${teamId}/arena/topics/${topicId}/synthesize`) &&
          method === "POST"
        ) {
          const body = await readRequestJson(input, init);
          const newCand: ArenaCandidate = {
            id: candHybId,
            teamId,
            topicId,
            memberId,
            memberDisplayName: "Alice",
            branchName: "hybrid/40404040-hybrid-final",
            label:
              typeof body["label"] === "string"
                ? body["label"]
                : "Hybrid Final",
            previewContainerId: "",
            previewRouteSlug: "hyb-01",
            canonicalPreviewHost: "hyb-01.preview.localhost",
            status: "synthesizing",
            cleanupStatus: "none",
            cleanupError: "",
            voteCount: 0,
            callerVoted: false,
            artifacts: [],
            createdAt: "2026-12-06T10:06:00Z",
            updatedAt: "2026-12-06T10:06:00Z",
          };
          candidates.push(newCand);
          const newSyn: ArenaSynthesis = {
            id: "82828282-8282-4000-8000-000000000001",
            teamId,
            topicId,
            resultCandidateId: candHybId,
            sourcePinIds: [pin1Id, pin2Id],
            sourceCandidateIds: [candAId, candBId],
            synthesisPrompt: "Hybrid prompt combining Variant A and Variant B",
            harnessType: "claude_code",
            status: "synthesizing",
            createdByMemberId: memberId,
            createdAt: "2026-12-06T10:06:00Z",
            updatedAt: "2026-12-06T10:06:00Z",
          };
          syntheses.push(newSyn);
          return jsonResponse(
            {
              synthesis: newSyn,
              candidate: newCand,
              sourcePins: pins,
            },
            201,
          );
        }
        if (
          url.endsWith(`/api/v1/teams/${teamId}/arena/topics/${topicId}/share-links`) &&
          method === "GET"
        ) {
          return jsonResponse({ items: shareLinks });
        }
        if (
          url.endsWith(`/api/v1/teams/${teamId}/arena/topics/${topicId}/share-links`) &&
          method === "POST"
        ) {
          const link: ArenaShareLink = {
            id: linkId,
            teamId,
            topicId,
            label: "Client Review",
            allowPins: true,
            allowVotes: true,
            expiresAt: "2026-12-07T10:00:00Z",
            revoked: false,
            createdByMemberId: memberId,
            createdAt: "2026-12-06T10:06:00Z",
            guestPinCount: 1,
            guestVoteCount: 1,
          };
          shareLinks = [link];
          return jsonResponse(
            {
              link,
              shareToken: "hymn_rev_mocktoken123",
              sharePath: "/review/hymn_rev_mocktoken123",
              accessCode: "4821",
            },
            201,
          );
        }
        if (
          url.endsWith(
            `/api/v1/teams/${teamId}/arena/topics/${topicId}/share-links/${linkId}`,
          ) &&
          method === "DELETE"
        ) {
          shareLinks = shareLinks.map((l) => ({ ...l, revoked: true }));
          return new Response(null, { status: 204 });
        }
        if (
          url.endsWith(
            `/api/v1/teams/${teamId}/arena/topics/${topicId}/guest-feedback`,
          ) &&
          method === "GET"
        ) {
          return jsonResponse(guestFeedback);
        }
        return jsonResponse({ items: [] });
      }),
    );

    const { container } = render(<App />);

    // 1. My Desk File-Lane Collision Pill
    const lanePill = await screen.findByRole("button", {
      name: "File lane collision guard",
    });
    await screen.findByText(/Lanes · 2/i);
    fireEvent.click(lanePill);
    await screen.findByText(/COLLISION WARNING: Bob.*refund\.ts/i);

    // Honest 409 error when locking conflicting lane
    fireEvent.click(screen.getByRole("button", { name: "Lock Lane" }));
    const lockAlert = await screen.findByRole("alert");
    expect(lockAlert.textContent).toContain("exclusive hard lane already held");

    // Acknowledge first collision (leaving second collision open for Arena badge)
    const ackButtons = screen.getAllByRole("button", { name: "Acknowledge" });
    const firstAck = ackButtons[0];
    if (firstAck === undefined) {
      throw new Error("Acknowledge button not found");
    }
    fireEvent.click(firstAck);
    await waitFor(() => {
      expect(screen.getByText(/warning · acknowledged/i)).toBeTruthy();
    });

    // Escape closes popover cleanly
    fireEvent.keyDown(window, { key: "Escape" });
    expect(
      screen.queryByRole("region", { name: "File lane radar and locks" }),
    ).toBeNull();

    // 2. Branch Arena: Lane collision badge, Highlight Synthesis, Share Link & Guest Feedback
    fireEvent.click(screen.getByRole("button", { name: "Branch Arena" }));
    fireEvent.click(screen.getByRole("tab", { name: "Arena" }));
    await screen.findByText("Variant A");
    await screen.findByText("Lane collision");
    await screen.findByText("External Guest Feedback (F4.7)");
    await screen.findByText("Header typography looks sharp");

    const synBtn = screen.getByRole<HTMLButtonElement>("button", {
      name: /Synthesize Selected \(0\)/i,
    });
    expect(synBtn.disabled).toBe(true);

    // Select 1 pin -> still disabled with hint
    fireEvent.click(
      screen.getByRole("checkbox", {
        name: /Highlight pin Keep Variant A grid/i,
      }),
    );
    await screen.findByText("Select pins from 2+ branches");

    // Select 2nd pin on Variant B -> enabled
    fireEvent.click(
      screen.getByRole("checkbox", {
        name: /Highlight pin Keep Variant B motion/i,
      }),
    );
    const enabledSynBtn = screen.getByRole<HTMLButtonElement>("button", {
      name: /Synthesize Selected \(2\)/i,
    });
    expect(enabledSynBtn.disabled).toBe(false);
    fireEvent.click(enabledSynBtn);

    await screen.findByRole("dialog", { name: "Synthesize highlighted pins" });
    fireEvent.click(
      screen.getByRole("button", { name: "Create Hybrid Branch" }),
    );
    await screen.findByText(/Synthesized hybrid branch hybrid\/40404040/i);
    await screen.findByText("Hybrid (2)");

    // Open Share Link modal, create link, inspect one-time secret, revoke link
    fireEvent.click(screen.getByRole("button", { name: "Share Link" }));
    await screen.findByRole("dialog", {
      name: "Shareable external review links",
    });
    fireEvent.click(screen.getByRole("button", { name: "Create Share Link" }));
    await screen.findByText("/review/hymn_rev_mocktoken123");
    await screen.findByText("4821");

    fireEvent.click(
      screen.getByRole("button", { name: /Revoke link Client Review/i }),
    );
    await screen.findByText("revoked");

    expect(EMOJI_REGEX.test(container.textContent)).toBe(false);
  });

  it("renders unauthenticated /review/:token guest gate, handles wrong code, unlocks compare/vote/pin, and shows zero emojis", async () => {
    window.history.pushState({}, "", "/review/hymn_rev_guest123");

    const candAId = "50505050-5050-4000-8000-000000000301";
    const candBId = "50505050-5050-4000-8000-000000000302";

    let guestTopic: PublicReviewTopicResponse = {
      topic: {
        id: "40404040-4040-4000-8000-000000000301",
        title: "Public Pricing Redesign",
        description: "Client external review",
        baseBranch: "main",
        baseCommitSha: "deadbeef",
        status: "open",
        createdAt: "2026-12-06T10:00:00Z",
      },
      candidates: [
        {
          id: candAId,
          topicId: "40404040-4040-4000-8000-000000000301",
          memberDisplayName: "Alice",
          branchName: "arena/pricing-a",
          label: "Minimal Cards",
          previewRouteSlug: "price-a",
          status: "ready",
          voteCount: 2,
          guestVoteCount: 0,
          callerVoted: false,
          artifacts: [
            {
              id: "61616161-6161-4000-8000-000000000301",
              candidateId: candAId,
              artifactType: "web",
              status: "ready",
              previewUrl: "https://price-a.preview.localhost",
              screenshotUrl: "",
              commitSha: "aaa",
              platform: "",
              screenshots: [],
              pixelDiffHeatmapUrl: "",
              recordingUrl: "",
              installBinaryUrl: "",
              openapiDiffJson: "{}",
              perfMetricsJson: "{}",
              sampleResponseJson: "{}",
              createdAt: "2026-12-06T10:01:00Z",
            },
          ],
          createdAt: "2026-12-06T10:01:00Z",
        },
        {
          id: candBId,
          topicId: "40404040-4040-4000-8000-000000000301",
          memberDisplayName: "Bob",
          branchName: "arena/pricing-b",
          label: "Tier Table",
          previewRouteSlug: "price-b",
          status: "ready",
          voteCount: 1,
          guestVoteCount: 0,
          callerVoted: false,
          artifacts: [],
          createdAt: "2026-12-06T10:02:00Z",
        },
      ],
      pins: [],
      allowPins: true,
      allowVotes: true,
      expiresAt: "2026-12-07T10:00:00Z",
      guestName: "Alex Guest",
    };

    const calledUrls: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);
        calledUrls.push(url);

        if (
          url.endsWith("/api/v1/public/review/hymn_rev_guest123/verify") &&
          method === "POST"
        ) {
          const body = await readRequestJson(input, init);
          if (body["accessCode"] !== "4242") {
            return jsonResponse(
              { code: "ACL_DENIED", message: "invalid access code" },
              403,
            );
          }
          return jsonResponse({
            guestToken: "guest-signed-token",
            guestName:
              typeof body["guestName"] === "string"
                ? body["guestName"]
                : "Alex Guest",
            expiresAt: "2026-12-07T10:00:00Z",
            allowPins: true,
            allowVotes: true,
            topicTitle: "Public Pricing Redesign",
          });
        }
        if (
          url.endsWith("/api/v1/public/review/hymn_rev_guest123") &&
          method === "GET"
        ) {
          return jsonResponse(guestTopic);
        }
        if (
          url.endsWith("/api/v1/public/review/hymn_rev_guest123/vote") &&
          method === "PUT"
        ) {
          const body = await readRequestJson(input, init);
          const voted = Boolean(body["voted"]);
          guestTopic = {
            ...guestTopic,
            candidates: guestTopic.candidates.map((c) =>
              c.id === candAId
                ? { ...c, guestVoteCount: voted ? 1 : 0, callerVoted: voted }
                : c,
            ),
          };
          return jsonResponse({
            candidateId: candAId,
            guestVoteCount: voted ? 1 : 0,
            callerVoted: voted,
          });
        }
        if (
          url.endsWith("/api/v1/public/review/hymn_rev_guest123/pins") &&
          method === "POST"
        ) {
          const body = await readRequestJson(input, init);
          return jsonResponse(
            {
              id: "92929292-9292-4000-8000-000000000301",
              candidateId: candAId,
              authorDisplayName: "Alex Guest",
              isGuest: true,
              xPct: Number(body["xPct"] ?? 50),
              yPct: Number(body["yPct"] ?? 50),
              anchorPath: "",
              body: typeof body["body"] === "string" ? body["body"] : "",
              resolved: false,
              createdAt: "2026-12-06T10:05:00Z",
            },
            201,
          );
        }
        return jsonResponse({ code: "NOT_FOUND", message: "not found" }, 404);
      }),
    );

    const { container } = render(<App />);

    await screen.findByRole("heading", { name: "External Branch Review" });
    expect(calledUrls.some((u) => u.includes("/api/v1/auth/me"))).toBe(false);

    fireEvent.change(screen.getByLabelText("Your name"), {
      target: { value: "Alex Guest" },
    });
    fireEvent.change(screen.getByLabelText("4-digit access code"), {
      target: { value: "9999" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Unlock Review" }));
    const errAlert = await screen.findByRole("alert");
    expect(errAlert.textContent).toContain("invalid access code");

    fireEvent.change(screen.getByLabelText("4-digit access code"), {
      target: { value: "4242" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Unlock Review" }));

    await screen.findByRole("heading", { name: "Public Pricing Redesign" });
    await screen.findByText("Minimal Cards");

    // Vote for Minimal Cards (2 team + 1 guest = 3)
    const voteBtn = screen.getAllByRole("button", { name: "2" })[0];
    if (voteBtn === undefined) {
      throw new Error("Vote button not found");
    }
    fireEvent.click(voteBtn);
    await screen.findByRole("button", { name: "3" });

    // Submit a guest pin comment
    const addPinBtns = screen.getAllByRole("button", { name: "Add Pin" });
    const firstAddPin = addPinBtns[0];
    if (firstAddPin === undefined) {
      throw new Error("Add Pin button not found");
    }
    fireEvent.click(firstAddPin);
    fireEvent.change(screen.getByLabelText("Guest pin comment"), {
      target: { value: "Prefer this card spacing" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Submit Pin" }));
    await screen.findByText("Prefer this card spacing");

    expect(EMOJI_REGEX.test(container.textContent)).toBe(false);
    expect(window.localStorage.length).toBe(0);
  });

  it("renders honest error banners when Branch Arena Slice 11 queries fail", async () => {
    const teamId = "10101010-1010-4000-8000-000000000209";
    const memberId = "20202020-2020-4000-8000-000000000209";
    const topicId = "40404040-4040-4000-8000-000000000209";

    const team: Team = {
      id: teamId,
      name: "Error-Team",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      enabledCapabilities: [
        "team_space_core",
        "my_desk_cli",
        "simple_task_board",
        "branch_arena_core",
        "file_lane_guard",
        "hybrid_synthesis",
        "shareable_review_link",
      ],
      currentMemberId: memberId,
      currentMemberIsOwner: true,
      createdAt: "2026-12-06T00:00:00Z",
    };

    const topicSummary: ArenaTopicSummary = {
      id: topicId,
      teamId,
      title: "Error Banner Topic",
      description: "",
      baseBranch: "main",
      baseCommitSha: "abc1234",
      status: "open",
      candidateCount: 0,
      voteCount: 0,
      createdByMemberId: memberId,
      createdAt: "2026-12-06T10:00:00Z",
      updatedAt: "2026-12-06T10:00:00Z",
    };

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = requestUrl(input);
        if (url.endsWith("/api/v1/auth/me")) {
          return Promise.resolve(
            jsonResponse({
              user: {
                id: "90909090-9090-4000-8000-000000000209",
                email: "alice@hymn.dev",
                displayName: "Alice",
                createdAt: "2026-12-06T00:00:00Z",
              },
              teams: [team],
            }),
          );
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/arena/topics`)) {
          return Promise.resolve(jsonResponse({ items: [topicSummary] }));
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/arena/topics/${topicId}`)) {
          return Promise.resolve(
            jsonResponse({
              topic: topicSummary,
              candidates: [],
              pins: [],
            }),
          );
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/file-lanes`)) {
          return Promise.resolve(
            jsonResponse(
              { code: "SOURCE_UNAVAILABLE", message: "lanes store down" },
              503,
            ),
          );
        }
        if (url.endsWith(`/syntheses`)) {
          return Promise.resolve(
            jsonResponse(
              { code: "SOURCE_UNAVAILABLE", message: "syntheses store down" },
              503,
            ),
          );
        }
        if (url.endsWith(`/guest-feedback`)) {
          return Promise.resolve(
            jsonResponse(
              { code: "SOURCE_UNAVAILABLE", message: "guest feedback store down" },
              503,
            ),
          );
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    render(<App />);
    await screen.findByRole("heading", { name: "My Desk" });
    fireEvent.click(screen.getByRole("button", { name: "Branch Arena" }));
    fireEvent.click(screen.getByRole("tab", { name: "Arena" }));

    await screen.findByText(/lanes store down/i);
    await screen.findByText(/syntheses store down/i);
    await screen.findByText(/guest feedback store down/i);
    expect(screen.getAllByRole("alert").length).toBeGreaterThanOrEqual(3);
  });

  it("rejects non-http(s) URLs such as javascript: and data: in PublicReviewView", async () => {
    window.history.pushState({}, "", "/review/hymn_rev_safeurl");
    const candId = "50505050-5050-4000-8000-000000000401";

    const unsafeTopic: PublicReviewTopicResponse = {
      topic: {
        id: "40404040-4040-4000-8000-000000000401",
        title: "URL Sanitization Topic",
        description: "",
        baseBranch: "main",
        baseCommitSha: "deadbeef",
        status: "open",
        createdAt: "2026-12-06T10:00:00Z",
      },
      candidates: [
        {
          id: candId,
          topicId: "40404040-4040-4000-8000-000000000401",
          memberDisplayName: "Alice",
          branchName: "arena/unsafe",
          label: "Unsafe Variant",
          previewRouteSlug: "unsafe-1",
          status: "ready",
          voteCount: 0,
          guestVoteCount: 0,
          callerVoted: false,
          artifacts: [
            {
              id: "61616161-6161-4000-8000-000000000401",
              candidateId: candId,
              artifactType: "web",
              status: "ready",
              previewUrl: "javascript:alert(1)",
              screenshotUrl: "data:text/html,<script>alert(1)</script>",
              commitSha: "aaa",
              platform: "",
              screenshots: [],
              pixelDiffHeatmapUrl: "",
              recordingUrl: "javascript:alert(2)",
              installBinaryUrl: "data:application/octet-stream,evil",
              openapiDiffJson: "{}",
              perfMetricsJson: "{}",
              sampleResponseJson: "{}",
              createdAt: "2026-12-06T10:01:00Z",
            },
          ],
          createdAt: "2026-12-06T10:01:00Z",
        },
      ],
      pins: [],
      allowPins: false,
      allowVotes: false,
      expiresAt: "2026-12-07T10:00:00Z",
      guestName: "Auditor",
    };

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);
        if (
          url.endsWith("/api/v1/public/review/hymn_rev_safeurl/verify") &&
          method === "POST"
        ) {
          return Promise.resolve(
            jsonResponse({
              guestToken: "guest-signed-token",
              guestName: "Auditor",
              expiresAt: "2026-12-07T10:00:00Z",
              allowPins: false,
              allowVotes: false,
              topicTitle: "URL Sanitization Topic",
            }),
          );
        }
        if (
          url.endsWith("/api/v1/public/review/hymn_rev_safeurl") &&
          method === "GET"
        ) {
          return Promise.resolve(jsonResponse(unsafeTopic));
        }
        return Promise.resolve(jsonResponse({}, 404));
      }),
    );

    const { container } = render(<App />);
    await screen.findByRole("heading", { name: "External Branch Review" });
    fireEvent.change(screen.getByLabelText("Your name"), {
      target: { value: "Auditor" },
    });
    fireEvent.change(screen.getByLabelText("4-digit access code"), {
      target: { value: "1234" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Unlock Review" }));

    await screen.findByText("Unsafe Variant");
    expect(container.querySelector("a")).toBeNull();
    expect(container.querySelector("img")).toBeNull();
    expect(container.querySelector("video")).toBeNull();
  });
});
