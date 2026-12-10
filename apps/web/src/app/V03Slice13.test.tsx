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
  AclOverviewResponse,
  AsyncAgentJob,
  CapabilityKey,
  RuleProposal,
  TaskCard,
  Team,
  TeamBotProfile,
  TriageInboxItem,
} from "../api/types.ts";
import { AccessResourceMapView } from "../features/access/AccessResourceMapView.tsx";
import { TriageInboxDrawer } from "../features/approvals/TriageInboxDrawer.tsx";
import { BotQueueStrip } from "../features/desk/BotQueueStrip.tsx";
import { TaskBoardView } from "../features/tasks/TaskBoardView.tsx";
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

describe("Slice 13: Team Bots as Members & Autonomous Scheduling", () => {
  it("renders zero Slice 13 DOM and zero bot queries on Day-0 teams", async () => {
    const teamId = "10101010-1010-4000-8000-000000000401";
    const memberId = "20202020-2020-4000-8000-000000000401";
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
      name: "Day0-S13",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      enabledCapabilities: day0Caps,
      currentMemberId: memberId,
      currentMemberIsOwner: true,
      createdAt: "2026-12-06T00:00:00Z",
    };
    const task: TaskCard = {
      id: "40404040-4040-4000-8000-000000000401",
      teamId,
      seqNumber: 1,
      externalIssueId: "",
      title: "Regular task",
      description: "",
      kind: "task",
      status: "todo",
      priority: "medium",
      assigneeDisplayName: "",
      branchName: "",
      prUrl: "",
      prStatus: "none",
      createdAt: "2026-12-06T00:00:00Z",
      updatedAt: "2026-12-06T00:00:00Z",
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
                id: "90909090-9090-4000-8000-000000000401",
                email: "alice@hymn.dev",
                displayName: "Alice",
                createdAt: "2026-12-06T00:00:00Z",
              },
              teams: [team],
            }),
          );
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/tasks`)) {
          return Promise.resolve(jsonResponse({ items: [task] }));
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    const { container } = render(<App />);
    await screen.findByText("My Desk");
    expect(screen.queryByLabelText("Bot Queue")).toBeNull();
    expect(screen.queryByRole("button", { name: "Open triage inbox" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Branch Arena" }));
    await screen.findByText("Regular task");
    expect(screen.queryByRole("button", { name: /Assign @Bot/i })).toBeNull();

    expect(
      calledUrls.some(
        (u) =>
          u.includes("/bots") ||
          u.includes("/bot-jobs") ||
          u.includes("/rule-proposals") ||
          u.includes("/triage"),
      ),
    ).toBe(false);
    expect(EMOJI_REGEX.test(container.textContent)).toBe(false);
  });

  it("supports Settings bot CRUD, TaskBoard @Bot assign + #1 badge + Stop, MyDesk Bot Queue, and honest error alerts", async () => {
    const teamId = "10101010-1010-4000-8000-000000000402";
    const ownerMemberId = "20202020-2020-4000-8000-000000000402";
    const taskId = "40404040-4040-4000-8000-000000000402";
    const botMemberId = "30303030-3030-4000-8000-000000000402";
    const caps: CapabilityKey[] = [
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
      "team_bots",
    ];
    const team: Team = {
      id: teamId,
      name: "Bot-Ops-Team",
      gitProvider: "github",
      modelAuthMode: "litellm_gateway",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      enabledCapabilities: caps,
      currentMemberId: ownerMemberId,
      currentMemberIsOwner: true,
      createdAt: "2026-12-06T00:00:00Z",
    };

    let bots: TeamBotProfile[] = [];
    let jobs: AsyncAgentJob[] = [];
    let failNextDelete = false;
    let failNextStart = false;

    const task: TaskCard = {
      id: taskId,
      teamId,
      seqNumber: 51,
      externalIssueId: "",
      title: "Add refund idempotency tests",
      description: "",
      kind: "task",
      status: "todo",
      priority: "high",
      assigneeDisplayName: "",
      branchName: "",
      prUrl: "",
      prStatus: "none",
      createdAt: "2026-12-06T00:00:00Z",
      updatedAt: "2026-12-06T00:00:00Z",
    };

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);
        if (url.endsWith("/api/v1/auth/me")) {
          return jsonResponse({
            user: {
              id: "90909090-9090-4000-8000-000000000402",
              email: "alice@hymn.dev",
              displayName: "Alice",
              createdAt: "2026-12-06T00:00:00Z",
            },
            teams: [team],
          });
        }
        if (url.endsWith("/api/v1/capabilities")) {
          return jsonResponse({
            items: [
              {
                key: "team_bots",
                featureId: "F8.1",
                release: "v0.3",
                defaultEnabled: false,
                shipped: true,
              },
            ],
          });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/members`)) {
          return jsonResponse({
            items: [
              {
                id: ownerMemberId,
                teamId,
                memberType: "human",
                displayName: "Alice",
                email: "alice@hymn.dev",
                isOwner: true,
                createdAt: "2026-12-06T00:00:00Z",
              },
              ...bots.map((b) => ({
                id: b.memberId,
                teamId,
                memberType: "bot" as const,
                displayName: b.displayName,
                email: "",
                isOwner: false,
                createdAt: b.createdAt,
              })),
            ],
          });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/bots`) && method === "GET") {
          return jsonResponse({ items: bots });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/bots`) && method === "POST") {
          const body = await readRequestJson(input, init);
          const rawName = body["displayName"];
          const rawSlug = body["slug"];
          const rawModel = body["modelId"];
          const created: TeamBotProfile = {
            memberId: botMemberId,
            teamId,
            displayName:
              typeof rawName === "string" ? rawName : "Maintainer Bot",
            slug: typeof rawSlug === "string" ? rawSlug : "maintainer-bot",
            harnessType: "claude_code",
            modelId: typeof rawModel === "string" ? rawModel : "claude-sonnet-4",
            status: "idle",
            monthlyBudgetCents: Number(body["monthlyBudgetCents"] ?? 0),
            egressAllowlist: ["hymn-control-plane", "proxy.golang.org"],
            rulesReadonlyLocked: Boolean(body["rulesReadonlyLocked"] ?? true),
            maxConcurrentJobs: Number(body["maxConcurrentJobs"] ?? 1),
            runningJobCount: 0,
            queuedJobCount: 0,
            monthSpendCents: 0,
            createdAt: "2026-12-06T00:00:00Z",
            updatedAt: "2026-12-06T00:00:00Z",
          };
          bots = [created];
          return jsonResponse(created, 201);
        }
        if (
          url.endsWith(`/api/v1/teams/${teamId}/bots/${botMemberId}`) &&
          method === "PATCH"
        ) {
          const body = await readRequestJson(input, init);
          const nextStatus =
            body["status"] === "paused" || body["status"] === "idle"
              ? body["status"]
              : undefined;
          bots = bots.map((b) =>
            b.memberId === botMemberId
              ? {
                  ...b,
                  status: nextStatus ?? b.status,
                }
              : b,
          );
          return jsonResponse(bots[0]);
        }
        if (
          url.endsWith(`/api/v1/teams/${teamId}/bots/${botMemberId}`) &&
          method === "DELETE"
        ) {
          if (failNextDelete) {
            failNextDelete = false;
            return jsonResponse(
              {
                code: "CONFLICT",
                message: "cannot delete bot while running jobs exist",
              },
              409,
            );
          }
          bots = [];
          return new Response(null, { status: 204 });
        }
        if (
          url.endsWith(`/api/v1/teams/${teamId}/bot-jobs`) &&
          method === "GET"
        ) {
          return jsonResponse({ items: jobs });
        }
        if (
          url.endsWith(`/api/v1/teams/${teamId}/bot-jobs`) &&
          method === "POST"
        ) {
          const body = await readRequestJson(input, init);
          const createdJob: AsyncAgentJob = {
            id: "50505050-5050-4000-8000-000000000402",
            teamId,
            botMemberId: String(body["botMemberId"]),
            botDisplayName: "Maintainer Bot",
            botSlug: "maintainer-bot",
            sponsorMemberId: ownerMemberId,
            sponsorDisplayName: "Alice",
            taskId,
            title: String(body["title"]),
            instructions: "",
            baseBranch: "main",
            workingBranch: "bot/maintainer-bot-50505050-add-refund",
            priority: "urgent",
            queuePosition: 1,
            blockedReason: "",
            status: "queued",
            statusDetail: "",
            prNumber: 0,
            prUrl: "",
            prCommitSha: "",
            targetPaths: [],
            touchedPaths: [],
            ruleViolationBlocked: false,
            egressPolicyApplied: true,
            createdAt: "2026-12-06T00:00:00Z",
            updatedAt: "2026-12-06T00:00:00Z",
          };
          jobs = [createdJob];
          return jsonResponse(createdJob, 201);
        }
        if (url.endsWith("/start") && method === "POST") {
          if (failNextStart) {
            failNextStart = false;
            return jsonResponse(
              { code: "SOURCE_UNAVAILABLE", message: "git provider offline" },
              503,
            );
          }
          jobs = jobs.map((j) => ({
            ...j,
            status: "running",
            queuePosition: 0,
          }));
          return jsonResponse(jobs[0]);
        }
        if (url.endsWith("/stop") && method === "POST") {
          jobs = jobs.map((j) => ({
            ...j,
            status: "cancelled",
            queuePosition: 0,
          }));
          return jsonResponse(jobs[0]);
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/tasks`)) {
          return jsonResponse({ items: [task] });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/triage`)) {
          return jsonResponse({ pendingApprovalsCount: 0, items: [] });
        }
        return jsonResponse({ items: [] });
      }),
    );

    const { container } = render(<App />);
    await screen.findByText("My Desk");

    // 1. Open Settings -> Team & Invites -> create, pause, resume, error delete, delete bot.
    fireEvent.click(
      screen.getByRole("button", { name: "Capability Blocks Settings" }),
    );
    fireEvent.click(screen.getByRole("button", { name: "Team & Invites" }));
    await screen.findByText("Team Bots (F8.1)");

    fireEvent.change(screen.getByLabelText("Bot display name"), {
      target: { value: "Maintainer Bot" },
    });
    fireEvent.change(screen.getByLabelText("Slug"), {
      target: { value: "maintainer-bot" },
    });
    fireEvent.click(screen.getByRole("button", { name: /Add Bot Member/i }));

    await screen.findByText("@maintainer-bot");
    expect(screen.getByText(/2 egress hosts/)).toBeTruthy();
    expect(screen.getByText(/rules locked/)).toBeTruthy();

    fireEvent.click(
      screen.getByRole("button", { name: "Pause bot Maintainer Bot" }),
    );
    await screen.findByRole("button", { name: "Resume bot Maintainer Bot" });
    fireEvent.click(
      screen.getByRole("button", { name: "Resume bot Maintainer Bot" }),
    );
    await screen.findByRole("button", { name: "Pause bot Maintainer Bot" });

    failNextDelete = true;
    fireEvent.click(
      screen.getByRole("button", { name: "Delete bot Maintainer Bot" }),
    );
    const deleteAlert = await screen.findByRole("alert");
    expect(deleteAlert.textContent).toContain("CONFLICT");

    fireEvent.click(
      screen.getByRole("button", { name: "Close settings drawer" }),
    );

    // 2. TaskBoard @Bot assign popover, #1 badge, and Stop yield button.
    fireEvent.click(screen.getByRole("button", { name: "Branch Arena" }));
    await screen.findByText("Add refund idempotency tests");

    fireEvent.click(
      screen.getByRole("button", {
        name: "Assign @Bot to Add refund idempotency tests",
      }),
    );
    await screen.findByRole("region", {
      name: "Assign @Bot for Add refund idempotency tests",
    });
    fireEvent.click(screen.getByRole("button", { name: "Dispatch" }));

    await screen.findByText("#1");
    expect(screen.getByText(/Maintainer Bot · queued/)).toBeTruthy();

    // 3. MyDesk Bot Queue strip: honest 503 error alert, Start, and Stop.
    fireEvent.click(screen.getByRole("button", { name: "My Desk" }));
    await screen.findByLabelText("Bot Queue");
    await screen.findByText("bot/maintainer-bot-50505050-add-refund");

    failNextStart = true;
    fireEvent.click(
      screen.getByRole("button", {
        name: "Start bot job Add refund idempotency tests",
      }),
    );
    const startAlert = await screen.findByRole("alert");
    expect(startAlert.textContent).toContain("SOURCE_UNAVAILABLE");

    fireEvent.click(
      screen.getByRole("button", {
        name: "Start bot job Add refund idempotency tests",
      }),
    );
    await waitFor(() => {
      expect(screen.getByText(/Maintainer Bot · running/)).toBeTruthy();
    });

    fireEvent.click(
      screen.getByRole("button", {
        name: "Stop bot job Add refund idempotency tests",
      }),
    );
    await waitFor(() => {
      expect(screen.getByText(/Maintainer Bot · cancelled/)).toBeTruthy();
    });

    expect(EMOJI_REGEX.test(container.textContent)).toBe(false);
  });

  it("renders rule proposals in TriageInboxDrawer with Accept/Reject and shortcut 3, and disables Bot Owner in AccessResourceMapView", async () => {
    const teamId = "10101010-1010-4000-8000-000000000403";
    const proposalId = "60606060-6060-4000-8000-000000000403";
    const botMemberId = "30303030-3030-4000-8000-000000000403";

    const decidedCalls: string[] = [];
    const proposals: RuleProposal[] = [
      {
        id: proposalId,
        teamId,
        botMemberId,
        botDisplayName: "Maintainer Bot",
        targetFile: "CLAUDE.md",
        summary: "Always enforce idempotency keys on refund webhooks",
        diffSnippet: "+- Enforce idempotency keys on refund webhooks",
        rationale: "Prevents duplicate refunds",
        status: "pending",
        decidedByName: "",
        decisionNote: "",
        createdAt: "2026-12-06T00:00:00Z",
        updatedAt: "2026-12-06T00:00:00Z",
      },
    ];
    const triageItems: TriageInboxItem[] = [
      {
        id: `rule_proposal:${proposalId}`,
        kind: "rule_proposal",
        title: "Rule proposal · CLAUDE.md",
        subtitle:
          "Maintainer Bot · Always enforce idempotency keys on refund webhooks",
        status: "pending",
        actionHint: "Accept or reject rule proposal",
        resourcePath: "/team/code",
        targetId: proposalId,
        createdAt: "2026-12-06T00:00:00Z",
        canApprove: true,
      },
    ];

    const aclOverview: AclOverviewResponse = {
      aclMode: "tree_acl",
      nodes: [
        {
          id: "70707070-7070-4000-8000-000000000001",
          teamId,
          path: "/team",
          name: "Team Space",
          nodeKind: "root",
          isSystem: true,
          createdAt: "2026-12-06T00:00:00Z",
        },
      ],
      roles: [
        {
          id: "80808080-8080-4000-8000-000000000001",
          teamId,
          name: "Developer",
          slug: "developer",
          isPreset: true,
          defaultLandingView: "desk",
          memberCount: 1,
          createdAt: "2026-12-06T00:00:00Z",
          updatedAt: "2026-12-06T00:00:00Z",
        },
      ],
      members: [
        {
          id: botMemberId,
          teamId,
          memberType: "bot",
          displayName: "Maintainer Bot",
          email: "",
          isOwner: false,
          roleIds: ["80808080-8080-4000-8000-000000000001"],
          overrideCount: 0,
          createdAt: "2026-12-06T00:00:00Z",
        },
      ],
      entries: [],
      callerEffective: [],
      canManage: true,
    };

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);
        if (url.endsWith(`/api/v1/teams/${teamId}/rule-proposals`)) {
          return jsonResponse({ items: proposals });
        }
        if (
          url.endsWith(
            `/api/v1/teams/${teamId}/rule-proposals/${proposalId}/decide`,
          ) &&
          method === "POST"
        ) {
          const body = await readRequestJson(input, init);
          decidedCalls.push(String(body["decision"]));
          return jsonResponse({
            ...proposals[0],
            status: body["decision"] === "accept" ? "accepted" : "rejected",
          });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/acl/overview`)) {
          return jsonResponse(aclOverview);
        }
        if (url.includes(`/api/v1/teams/${teamId}/acl/effective`)) {
          return jsonResponse({
            aclMode: "tree_acl",
            memberId: botMemberId,
            items: [],
          });
        }
        return jsonResponse({ items: [] });
      }),
    );

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { container } = render(
      <QueryClientProvider client={qc}>
        <TriageInboxDrawer
          open
          teamId={teamId}
          teamName="Bot-Ops-Team"
          items={triageItems}
          approvals={[]}
          isLoading={false}
          errorMessage={null}
          onRefresh={() => {}}
          onNavigateDesk={() => {}}
          onOpenBugDetail={() => {}}
          onClose={() => {}}
        />
      </QueryClientProvider>,
    );

    await screen.findByText("CLAUDE.md");
    await screen.findByText(
      "Always enforce idempotency keys on refund webhooks",
    );
    expect(screen.getByRole("button", { name: "Accept" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Reject" })).toBeTruthy();

    fireEvent.keyDown(window, { key: "3" });
    await waitFor(() => {
      expect(decidedCalls).toEqual(["accept"]);
    });

    const team: Team = {
      id: teamId,
      name: "Bot-Ops-Team",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "tree_acl",
      enabledCapabilities: ["team_space_core", "tree_acl", "team_bots"],
      currentMemberId: "20202020-2020-4000-8000-000000000403",
      currentMemberIsOwner: true,
      createdAt: "2026-12-06T00:00:00Z",
    };

    render(
      <QueryClientProvider client={qc}>
        <AccessResourceMapView team={team} />
      </QueryClientProvider>,
    );

    const membersTab = await screen.findByRole("tab", { name: /Members/i });
    fireEvent.click(membersTab);

    await screen.findByText("Maintainer Bot");
    expect(screen.getByText("bot")).toBeTruthy();
    expect(screen.getByText("Bots cannot be Team Owner")).toBeTruthy();

    const promoteBtn = screen.getByRole("button", { name: "Promote" });
    expect((promoteBtn as HTMLButtonElement).disabled).toBe(true);
    expect(promoteBtn.getAttribute("title")).toBe("Bots cannot be Team Owner");

    expect(EMOJI_REGEX.test(container.textContent)).toBe(false);
  });

  it("omits unsafe javascript:/data: prUrl links in BotQueueStrip and TaskBoardView, and shows role=alert when ruleProposalsQuery fails in TriageInboxDrawer", async () => {
    const teamId = "10101010-1010-4000-8000-000000000404";
    const proposalId = "60606060-6060-4000-8000-000000000404";
    const botMemberId = "30303030-3030-4000-8000-000000000404";

    const jobs: AsyncAgentJob[] = [
      {
        id: "50505050-5050-4000-8000-000000000411",
        teamId,
        botMemberId,
        botDisplayName: "XSS Bot",
        botSlug: "xss-bot",
        sponsorMemberId: "20202020-2020-4000-8000-000000000404",
        sponsorDisplayName: "Alice",
        title: "Unsafe PR URL job",
        instructions: "",
        baseBranch: "main",
        workingBranch: "bot/xss-bot-1",
        priority: "normal",
        queuePosition: 0,
        blockedReason: "",
        status: "pr_opened",
        statusDetail: "",
        prNumber: 11,
        prUrl: "javascript:alert(1)",
        prCommitSha: "abcdef1",
        targetPaths: [],
        touchedPaths: [],
        ruleViolationBlocked: false,
        egressPolicyApplied: true,
        createdAt: "2026-12-06T00:00:00Z",
        updatedAt: "2026-12-06T00:00:00Z",
      },
      {
        id: "50505050-5050-4000-8000-000000000412",
        teamId,
        botMemberId,
        botDisplayName: "Safe Bot",
        botSlug: "safe-bot",
        sponsorMemberId: "20202020-2020-4000-8000-000000000404",
        sponsorDisplayName: "Alice",
        title: "Safe PR URL job",
        instructions: "",
        baseBranch: "main",
        workingBranch: "bot/safe-bot-2",
        priority: "normal",
        queuePosition: 0,
        blockedReason: "",
        status: "pr_opened",
        statusDetail: "",
        prNumber: 12,
        prUrl: "https://github.com/acme/core/pull/12",
        prCommitSha: "abcdef2",
        targetPaths: [],
        touchedPaths: [],
        ruleViolationBlocked: false,
        egressPolicyApplied: true,
        createdAt: "2026-12-06T00:00:00Z",
        updatedAt: "2026-12-06T00:00:00Z",
      },
    ];

    const tasks: TaskCard[] = [
      {
        id: "40404040-4040-4000-8000-000000000411",
        teamId,
        seqNumber: 11,
        externalIssueId: "",
        title: "Task with data URL",
        description: "",
        kind: "task",
        status: "in_review",
        priority: "medium",
        assigneeDisplayName: "Alice",
        branchName: "feat/xss",
        prUrl: "data:text/html,<script>alert(1)</script>",
        prStatus: "pr_open",
        createdAt: "2026-12-06T00:00:00Z",
        updatedAt: "2026-12-06T00:00:00Z",
      },
      {
        id: "40404040-4040-4000-8000-000000000412",
        teamId,
        seqNumber: 12,
        externalIssueId: "",
        title: "Task with https URL",
        description: "",
        kind: "task",
        status: "in_review",
        priority: "medium",
        assigneeDisplayName: "Alice",
        branchName: "feat/safe",
        prUrl: "https://github.com/acme/core/pull/12",
        prStatus: "pr_open",
        createdAt: "2026-12-06T00:00:00Z",
        updatedAt: "2026-12-06T00:00:00Z",
      },
    ];

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = requestUrl(input);
        if (url.endsWith(`/api/v1/teams/${teamId}/bot-jobs`)) {
          return Promise.resolve(jsonResponse({ items: jobs }));
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/tasks`)) {
          return Promise.resolve(jsonResponse({ items: tasks }));
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/bots`)) {
          return Promise.resolve(jsonResponse({ items: [] }));
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/repos`)) {
          return Promise.resolve(jsonResponse({ items: [] }));
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/rule-proposals`)) {
          return Promise.resolve(
            jsonResponse(
              { code: "ACL_DENIED", message: "cannot read rule proposals" },
              403,
            ),
          );
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    const team: Team = {
      id: teamId,
      name: "XSS-Check-Team",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      enabledCapabilities: ["team_space_core", "simple_task_board", "team_bots"],
      currentMemberId: "20202020-2020-4000-8000-000000000404",
      currentMemberIsOwner: true,
      createdAt: "2026-12-06T00:00:00Z",
    };

    const triageItems: TriageInboxItem[] = [
      {
        id: `rule_proposal:${proposalId}`,
        kind: "rule_proposal",
        title: "Rule proposal · CLAUDE.md",
        subtitle: "Bot · Summary",
        status: "pending",
        actionHint: "Accept or reject rule proposal",
        resourcePath: "/team/code",
        targetId: proposalId,
        createdAt: "2026-12-06T00:00:00Z",
        canApprove: true,
      },
    ];

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const { container } = render(
      <QueryClientProvider client={qc}>
        <BotQueueStrip teamId={teamId} />
        <TaskBoardView
          team={team}
          onOpenCreateTask={() => {}}
          onOpenDeskForWorkspace={() => {}}
        />
        <TriageInboxDrawer
          open
          teamId={teamId}
          teamName="XSS-Check-Team"
          items={triageItems}
          approvals={[]}
          isLoading={false}
          errorMessage={null}
          onRefresh={() => {}}
          onNavigateDesk={() => {}}
          onOpenBugDetail={() => {}}
          onClose={() => {}}
        />
      </QueryClientProvider>,
    );

    await screen.findByText("PR #12");
    const alerts = await screen.findAllByRole("alert");
    expect(
      alerts.some((el) =>
        el.textContent.includes("cannot read rule proposals"),
      ),
    ).toBe(true);

    const anchors = Array.from(container.querySelectorAll("a"));
    expect(anchors.length).toBe(2);
    for (const a of anchors) {
      const href = a.getAttribute("href") ?? "";
      expect(href.startsWith("https://")).toBe(true);
      expect(href).not.toContain("javascript:");
      expect(href).not.toContain("data:");
    }
    expect(screen.queryByText("PR #11")).toBeNull();
  });

  it("resets stale selectedBotId in TaskBoardView when the selected bot is deleted so Dispatch submits the displayed bot", async () => {
    const teamId = "10101010-1010-4000-8000-000000000405";
    const botAId = "30303030-3030-4000-8000-00000000040a";
    const botBId = "30303030-3030-4000-8000-00000000040b";
    const taskId = "40404040-4040-4000-8000-000000000405";

    const botA: TeamBotProfile = {
      memberId: botAId,
      teamId,
      displayName: "Bot Alpha",
      slug: "bot-alpha",
      harnessType: "claude_code",
      modelId: "claude-sonnet-4",
      status: "idle",
      monthlyBudgetCents: 0,
      egressAllowlist: ["hymn-control-plane"],
      rulesReadonlyLocked: true,
      maxConcurrentJobs: 1,
      runningJobCount: 0,
      queuedJobCount: 0,
      monthSpendCents: 0,
      createdAt: "2026-12-06T00:00:00Z",
      updatedAt: "2026-12-06T00:00:00Z",
    };
    const botB: TeamBotProfile = {
      ...botA,
      memberId: botBId,
      displayName: "Bot Beta",
      slug: "bot-beta",
    };

    let currentBots: TeamBotProfile[] = [botA, botB];
    const submittedBotIds: string[] = [];

    const task: TaskCard = {
      id: taskId,
      teamId,
      seqNumber: 1,
      externalIssueId: "",
      title: "Fix stale bot selection",
      description: "",
      kind: "task",
      status: "todo",
      priority: "medium",
      assigneeDisplayName: "",
      branchName: "",
      prUrl: "",
      prStatus: "none",
      createdAt: "2026-12-06T00:00:00Z",
      updatedAt: "2026-12-06T00:00:00Z",
    };

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);
        if (url.endsWith(`/api/v1/teams/${teamId}/bots`) && method === "GET") {
          return jsonResponse({ items: currentBots });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/tasks`)) {
          return jsonResponse({ items: [task] });
        }
        if (
          url.endsWith(`/api/v1/teams/${teamId}/bot-jobs`) &&
          method === "POST"
        ) {
          const body = await readRequestJson(input, init);
          submittedBotIds.push(String(body["botMemberId"]));
          const createdJob: AsyncAgentJob = {
            id: "50505050-5050-4000-8000-000000000405",
            teamId,
            botMemberId: String(body["botMemberId"]),
            botDisplayName: "Bot Alpha",
            botSlug: "bot-alpha",
            sponsorMemberId: "20202020-2020-4000-8000-000000000405",
            sponsorDisplayName: "Alice",
            taskId,
            title: task.title,
            instructions: "",
            baseBranch: "main",
            workingBranch: "bot/bot-alpha-1",
            priority: "normal",
            queuePosition: 1,
            blockedReason: "",
            status: "queued",
            statusDetail: "",
            prNumber: 0,
            prUrl: "",
            prCommitSha: "",
            targetPaths: [],
            touchedPaths: [],
            ruleViolationBlocked: false,
            egressPolicyApplied: true,
            createdAt: "2026-12-06T00:00:00Z",
            updatedAt: "2026-12-06T00:00:00Z",
          };
          return jsonResponse(createdJob, 201);
        }
        return jsonResponse({ items: [] });
      }),
    );

    const team: Team = {
      id: teamId,
      name: "Bot-Reset-Team",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      enabledCapabilities: [
        "team_space_core",
        "simple_task_board",
        "team_bots",
      ],
      currentMemberId: "20202020-2020-4000-8000-000000000405",
      currentMemberIsOwner: true,
      createdAt: "2026-12-06T00:00:00Z",
    };

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    render(
      <QueryClientProvider client={qc}>
        <TaskBoardView
          team={team}
          onOpenCreateTask={() => {}}
          onOpenDeskForWorkspace={() => {}}
        />
      </QueryClientProvider>,
    );

    await screen.findByText("Fix stale bot selection");

    // 1. Open @Bot popover, select Bot B, then Cancel.
    fireEvent.click(
      screen.getByRole("button", {
        name: "Assign @Bot to Fix stale bot selection",
      }),
    );
    const select = await screen.findByLabelText<HTMLSelectElement>(
      "Select bot member",
    );
    await waitFor(() => {
      expect(select.options.length).toBe(2);
    });
    fireEvent.change(select, { target: { value: botBId } });
    expect(select.value).toBe(botBId);
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));

    // 2. Delete Bot B while TaskBoardView remains mounted.
    currentBots = [botA];
    await qc.invalidateQueries({ queryKey: ["team-bots", teamId] });
    await waitFor(() => {
      expect(
        qc.getQueryData<TeamBotProfile[]>(["team-bots", teamId])?.length,
      ).toBe(1);
    });

    // 3. Re-add Bot B and reopen popover to confirm selectedBotId was actually reset, not merely masked.
    currentBots = [botA, botB];
    await qc.invalidateQueries({ queryKey: ["team-bots", teamId] });
    await waitFor(() => {
      expect(
        qc.getQueryData<TeamBotProfile[]>(["team-bots", teamId])?.length,
      ).toBe(2);
    });
    fireEvent.click(
      screen.getByRole("button", {
        name: "Assign @Bot to Fix stale bot selection",
      }),
    );
    const afterReaddSelect = await screen.findByLabelText<HTMLSelectElement>(
      "Select bot member",
    );
    expect(afterReaddSelect.value).toBe(botAId);
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));

    // 4. Delete Bot B again and reopen @Bot popover: Bot A must be displayed and submitted.
    currentBots = [botA];
    await qc.invalidateQueries({ queryKey: ["team-bots", teamId] });
    await waitFor(() => {
      expect(
        qc.getQueryData<TeamBotProfile[]>(["team-bots", teamId])?.length,
      ).toBe(1);
    });

    fireEvent.click(
      screen.getByRole("button", {
        name: "Assign @Bot to Fix stale bot selection",
      }),
    );
    const reopenedSelect = await screen.findByLabelText<HTMLSelectElement>(
      "Select bot member",
    );
    expect(reopenedSelect.value).toBe(botAId);

    fireEvent.click(screen.getByRole("button", { name: "Dispatch" }));
    await waitFor(() => {
      expect(submittedBotIds).toEqual([botAId]);
    });
  });
});
