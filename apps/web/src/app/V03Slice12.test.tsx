import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { BugReport, CapabilityKey, TaskCard, Team } from "../api/types.ts";
import { BugCaptureModal, BugDetailDrawer } from "../features/bugs/BugModals.tsx";
import { ReplayPlayer } from "../features/bugs/ReplayPlayer.tsx";
import { App } from "./App.tsx";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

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

describe("Slice 12: rrweb 60s Replay & Bug-to-AI Fix Handoff", () => {
  it("renders zero Slice 12 DOM and zero /ai-fix calls on Day-0 teams", async () => {
    const teamId = "10101010-1010-4000-8000-000000000301";
    const memberId = "20202020-2020-4000-8000-000000000301";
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
      "bug_floating_ball",
    ];
    const team: Team = {
      id: teamId,
      name: "Day0-S12",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      enabledCapabilities: day0Caps,
      currentMemberId: memberId,
      currentMemberIsOwner: true,
      createdAt: "2026-12-06T00:00:00Z",
    };
    const bugTask: TaskCard = {
      id: "40404040-4040-4000-8000-000000000301",
      teamId,
      seqNumber: 12,
      externalIssueId: "",
      title: "Button misaligned",
      description: "Layout bug",
      kind: "bug",
      status: "todo",
      priority: "high",
      assigneeDisplayName: "",
      branchName: "arena/opt-a",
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
                id: "90909090-9090-4000-8000-000000000301",
                email: "alice@hymn.dev",
                displayName: "Alice",
                createdAt: "2026-12-06T00:00:00Z",
              },
              teams: [team],
            }),
          );
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/workspaces`)) {
          return Promise.resolve(jsonResponse({ items: [] }));
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/repos`)) {
          return Promise.resolve(jsonResponse({ items: [] }));
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/tasks`)) {
          return Promise.resolve(jsonResponse({ items: [bugTask] }));
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    const { container } = render(<App />);
    await screen.findByText("My Desk");

    fireEvent.click(screen.getByRole("button", { name: "Branch Arena" }));
    await screen.findByText("Button misaligned");

    expect(screen.getByRole("button", { name: /Bug Detail/i })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^AI Fix$/i })).toBeNull();
    expect(calledUrls.some((u) => u.includes("/ai-fix"))).toBe(false);
    expect(EMOJI_REGEX.test(container.textContent)).toBe(false);

    // BugCaptureModal and BugDetailDrawer render zero replay/AI Fix DOM when disabled.
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <BugCaptureModal
          open
          teamId={teamId}
          initialContext={{ branchName: "arena/opt-a" }}
          rrwebReplayEnabled={false}
          onClose={() => {}}
        />
        <BugDetailDrawer
          open
          teamId={teamId}
          bugId={null}
          taskId={null}
          rrwebReplayEnabled={false}
          bugToAiFixEnabled={false}
          onClose={() => {}}
        />
      </QueryClientProvider>,
    );
    expect(
      screen.queryByLabelText("Attach 60s Replay Events (JSON)"),
    ).toBeNull();
    expect(screen.queryByLabelText("60s interaction replay")).toBeNull();
    expect(screen.queryByRole("button", { name: /Hand off to AI Fix/i })).toBeNull();
  });

  it("renders ReplayPlayer safely with play/pause, scrub, speed, filters, and zero HTML injection", () => {
    vi.useFakeTimers();
    const eventsJson = JSON.stringify([
      {
        type: "snapshot",
        timestamp: 1000,
        url: "/checkout",
        viewport: "390x844",
      },
      {
        type: "click",
        timestamp: 3000,
        target: "<img src=x onerror=alert(1)>",
        x: 195,
        y: 422,
      },
      {
        type: "network",
        timestamp: 5000,
        method: "POST",
        url: "/api/orders",
        status: 500,
      },
      {
        type: "console",
        timestamp: 7000,
        level: "error",
        message: "Order submit failed",
      },
    ]);

    const { container } = render(
      <ReplayPlayer
        replayEventsJson={eventsJson}
        replayDurationMs={6000}
        replayEventCount={4}
        replaySummary="[+0.0s] snapshot /checkout"
      />,
    );

    // Must render malicious payload strictly as plain text (zero <img> DOM nodes).
    expect(container.querySelector("img")).toBeNull();
    expect(screen.getByText(/<img src=x onerror=alert\(1\)>/)).toBeTruthy();
    expect(EMOJI_REGEX.test(container.textContent)).toBe(false);

    // Filter buttons work.
    fireEvent.click(screen.getByRole("button", { name: "Network" }));
    expect(screen.getByText(/POST \/api\/orders -> 500/)).toBeTruthy();
    expect(screen.queryByText(/Order submit failed/)).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Console" }));
    expect(screen.getByText(/Order submit failed/)).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "All" }));

    // Scrubbing updates readout and active cursor indicator.
    const scrubber = screen.getByLabelText("Replay timeline scrubber");
    fireEvent.change(scrubber, { target: { value: "2500" } });
    expect(screen.getByText("2.5s / 6.0s")).toBeTruthy();
    expect(screen.getByLabelText("Replay cursor position")).toBeTruthy();

    // Speed toggle + Play/Pause + Reset work cleanly.
    fireEvent.click(screen.getByRole("button", { name: "Toggle replay speed" }));
    expect(screen.getByRole("button", { name: "Toggle replay speed" }).textContent).toBe("2x");

    fireEvent.click(screen.getByRole("button", { name: "Play replay" }));
    act(() => {
      vi.advanceTimersByTime(1000);
    });
    expect(screen.getByText("4.5s / 6.0s")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Reset replay" }));
    expect(screen.getByText("0.0s / 6.0s")).toBeTruthy();
  });

  it("supports TaskBoard [AI Fix], BugDetailDrawer Replay + AI Fix dispatch, Open Workspace, Retest, and honest errors", async () => {
    const teamId = "10101010-1010-4000-8000-000000000302";
    const memberId = "20202020-2020-4000-8000-000000000302";
    const taskId = "40404040-4040-4000-8000-000000000302";
    const bugId = "50505050-5050-4000-8000-000000000302";
    const wsId = "30303030-3030-4000-8000-000000000302";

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
      "bug_floating_ball",
      "rrweb_replay",
      "bug_to_ai_fix",
    ];
    const team: Team = {
      id: teamId,
      name: "Slice12-Team",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      enabledCapabilities: caps,
      currentMemberId: memberId,
      currentMemberIsOwner: true,
      createdAt: "2026-12-06T00:00:00Z",
    };

    const bugTask: TaskCard = {
      id: taskId,
      teamId,
      seqNumber: 42,
      externalIssueId: "",
      title: "Pay CTA clipped on 390px",
      description: "Mobile button overflow",
      kind: "bug",
      status: "todo",
      priority: "urgent",
      assigneeDisplayName: "",
      branchName: "arena/checkout",
      prUrl: "",
      prStatus: "none",
      createdAt: "2026-12-06T00:00:00Z",
      updatedAt: "2026-12-06T00:00:00Z",
    };

    let currentBug: BugReport = {
      id: bugId,
      teamId,
      taskId,
      reporterMemberId: memberId,
      reporterDisplayName: "Alice",
      previewUrl: "https://arena.preview.hymn.test/checkout",
      branchName: "arena/checkout",
      commitSha: "deadbeef1234",
      viewport: "390x844",
      userAgent: "HymnQA/1.0",
      reproSteps: "1. Tap Pay",
      screenshotDataUrl: "",
      annotationsJson: "[]",
      consoleErrorsJson: `[{"message":"Checkout failed"}]`,
      networkErrorsJson: `[{"url":"/api/orders","status":500}]`,
      replayEventsJson: JSON.stringify([
        {
          type: "snapshot",
          timestamp: 1000,
          url: "/checkout",
          viewport: "390x844",
        },
        { type: "click", timestamp: 3500, target: "button#pay", x: 180, y: 600 },
      ]),
      replayDurationMs: 2500,
      replayEventCount: 2,
      replaySummary: "[+0.0s] snapshot /checkout\n[+2.5s] click button#pay",
      aiFixStatus: "none",
      aiFixBranch: "",
      aiFixHarness: "",
      aiFixPromptSummary: "",
      aiFixPreviewUrl: "",
      taskSeqNumber: 42,
      taskTitle: "Pay CTA clipped on 390px",
      taskDescription: "Mobile button overflow",
      taskStatus: "todo",
      taskPriority: "urgent",
      createdAt: "2026-12-06T00:00:00Z",
    };

    let failFirstHandoff = true;

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);

        if (url.endsWith("/api/v1/auth/me")) {
          return jsonResponse({
            user: {
              id: "90909090-9090-4000-8000-000000000302",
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
                name: "fix/bug-42-pay-cta",
                branchName: "fix/bug-42-pay-cta",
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
          });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/repos`)) {
          return jsonResponse({ items: [] });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/tasks`)) {
          return jsonResponse({ items: [bugTask] });
        }
        if (url.includes(`/api/v1/teams/${teamId}/bugs?taskId=`)) {
          return jsonResponse({
            items: [{ ...currentBug, replayEventsJson: "[]" }],
          });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/bugs/${bugId}`) && method === "GET") {
          return jsonResponse(currentBug);
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/bugs/${bugId}/ai-fix`) && method === "POST") {
          if (failFirstHandoff) {
            failFirstHandoff = false;
            return jsonResponse(
              {
                code: "CONFLICT",
                message: "AI fix already running in another session",
              },
              409,
            );
          }
          const body = await readRequestJson(input, init);
          const rawHarness = body["harnessType"];
          const selectedHarness =
            typeof rawHarness === "string" ? rawHarness : "codex";
          currentBug = {
            ...currentBug,
            aiFixStatus: "running",
            aiFixBranch: "fix/bug-42-pay-cta",
            aiFixWorkspaceId: wsId,
            aiFixHarness: selectedHarness,
            aiFixPromptSummary:
              "# Bug Fix Context (#42)\n[+2.5s] click button#pay",
            taskStatus: "in_progress",
          };
          return jsonResponse({
            bug: currentBug,
            task: {
              ...bugTask,
              status: "in_progress",
              branchName: "fix/bug-42-pay-cta",
              workspaceId: wsId,
            },
            branchName: "fix/bug-42-pay-cta",
            promptSummary: currentBug.aiFixPromptSummary,
            workspace: {
              id: wsId,
              teamId,
              memberId,
              name: "fix/bug-42-pay-cta",
              branchName: "fix/bug-42-pay-cta",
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
          });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/bugs/${bugId}/ai-fix`) && method === "PATCH") {
          const body = await readRequestJson(input, init);
          const rawPreview = body["previewUrl"];
          currentBug = {
            ...currentBug,
            aiFixStatus: "ready_for_retest",
            aiFixPreviewUrl: typeof rawPreview === "string" ? rawPreview : "",
          };
          return jsonResponse(currentBug);
        }
        return jsonResponse({ items: [] });
      }),
    );

    const { container } = render(<App />);
    await screen.findByText("My Desk");

    // Navigate to Task Board and click [AI Fix] on the bug card.
    fireEvent.click(screen.getByRole("button", { name: "Branch Arena" }));
    await screen.findByText("Pay CTA clipped on 390px");

    const aiFixBtn = screen.getByRole("button", { name: /^AI Fix$/i });
    fireEvent.click(aiFixBtn);

    // Drawer opens and loads ReplayPlayer + [Hand off to AI Fix].
    await screen.findByText(/60s Replay \(2 events\)/);
    expect(screen.getByText(/click button#pay/)).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /Hand off to AI Fix/i }));
    fireEvent.change(screen.getByLabelText("AI fix harness"), {
      target: { value: "codex" },
    });
    fireEvent.change(screen.getByLabelText("AI fix instructions"), {
      target: { value: "Add responsive flex-wrap fix" },
    });

    // First attempt surfaces honest 409 role="alert" error.
    fireEvent.click(screen.getByRole("button", { name: "Dispatch AI Fix" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("AI fix already running in another session");

    // Second attempt succeeds -> displays running state, branch, prompt summary, and Mark Ready for Retest.
    fireEvent.click(screen.getByRole("button", { name: "Dispatch AI Fix" }));
    await screen.findByText("AI Fix · running");
    expect(screen.getByText("fix/bug-42-pay-cta")).toBeTruthy();

    // Mark Ready for Retest with preview URL.
    fireEvent.change(screen.getByLabelText("Retest preview URL"), {
      target: { value: "https://fix-bug-42.preview.hymn.test" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: "Mark Ready for Retest" }),
    );
    await screen.findByText("AI Fix · ready_for_retest");
    expect(
      screen.getByRole("link", {
        name: "https://fix-bug-42.preview.hymn.test",
      }),
    ).toBeTruthy();

    // Open Workspace navigates to My Desk.
    fireEvent.click(screen.getByRole("button", { name: "Open Workspace" }));
    await waitFor(() => {
      expect(screen.queryByRole("dialog", { name: "Bug report detail" })).toBeNull();
    });
    expect(EMOJI_REGEX.test(container.textContent)).toBe(false);
  });

  it("resets BugDetailDrawer local state and remounts ReplayPlayer when switching bugId", async () => {
    const teamId = "10101010-1010-4000-8000-000000000303";
    const memberId = "20202020-2020-4000-8000-000000000303";
    const bug1Id = "50505050-5050-4000-8000-000000000311";
    const bug2Id = "50505050-5050-4000-8000-000000000312";

    const makeBug = (
      id: string,
      seq: number,
      title: string,
      clickTarget: string,
    ): BugReport => ({
      id,
      teamId,
      taskId: `40404040-4040-4000-8000-00000000031${String(seq)}`,
      reporterMemberId: memberId,
      reporterDisplayName: "Alice",
      previewUrl: "https://arena.preview.hymn.test/checkout",
      branchName: "arena/checkout",
      commitSha: "deadbeef1234",
      viewport: "390x844",
      userAgent: "HymnQA/1.0",
      reproSteps: "Tap CTA",
      screenshotDataUrl: "",
      annotationsJson: "[]",
      consoleErrorsJson: "[]",
      networkErrorsJson: "[]",
      replayEventsJson: JSON.stringify([
        { type: "snapshot", timestamp: 1000, url: `/bug-${String(seq)}` },
        { type: "click", timestamp: 3000, target: clickTarget, x: 100, y: 200 },
        {
          type: "network",
          timestamp: 5000,
          method: "POST",
          url: `/api/bug-${String(seq)}`,
          status: 500,
        },
      ]),
      replayDurationMs: 4000,
      replayEventCount: 3,
      replaySummary: "",
      aiFixStatus: "running",
      aiFixBranch: `fix/bug-${String(seq)}`,
      aiFixHarness: "claude_code",
      aiFixPromptSummary: "",
      aiFixPreviewUrl: "",
      taskSeqNumber: seq,
      taskTitle: title,
      taskDescription: "",
      taskStatus: "in_progress",
      taskPriority: "high",
      createdAt: "2026-12-06T00:00:00Z",
    });

    const bug1 = makeBug(bug1Id, 1, "First bug", "button#first");
    const bug2 = makeBug(bug2Id, 2, "Second bug", "button#second");

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);
        if (url.endsWith(`/api/v1/teams/${teamId}/bugs/${bug1Id}`) && method === "GET") {
          return Promise.resolve(jsonResponse(bug1));
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/bugs/${bug2Id}`) && method === "GET") {
          return Promise.resolve(jsonResponse(bug2));
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/bugs/${bug1Id}/ai-fix`) && method === "POST") {
          return Promise.resolve(
            jsonResponse({ code: "CONFLICT", message: "Bug 1 conflict error" }, 409),
          );
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { rerender } = render(
      <QueryClientProvider client={qc}>
        <BugDetailDrawer
          open
          teamId={teamId}
          bugId={bug1Id}
          taskId={null}
          rrwebReplayEnabled
          bugToAiFixEnabled
          onClose={() => {}}
        />
      </QueryClientProvider>,
    );

    await screen.findByText("First bug");

    // Mutate ReplayPlayer local state (filter & scrubber) and BugDetailDrawer local state.
    fireEvent.change(screen.getByLabelText("Replay timeline scrubber"), {
      target: { value: "2500" },
    });
    expect(screen.getByText("2.5s / 4.0s")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Network" }));
    expect(
      screen.getByRole("button", { name: "Network" }).getAttribute("aria-pressed"),
    ).toBe("true");

    fireEvent.change(screen.getByLabelText("Retest preview URL"), {
      target: { value: "https://stale-bug-1.preview.hymn.test" },
    });
    fireEvent.click(screen.getByRole("button", { name: /Hand off to AI Fix/i }));
    fireEvent.change(screen.getByLabelText("AI fix instructions"), {
      target: { value: "Stale instructions for bug 1" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Dispatch AI Fix" }));
    await screen.findByText(/Bug 1 conflict error/);

    // Switch bugId without unmounting BugDetailDrawer.
    rerender(
      <QueryClientProvider client={qc}>
        <BugDetailDrawer
          open
          teamId={teamId}
          bugId={bug2Id}
          taskId={null}
          rrwebReplayEnabled
          bugToAiFixEnabled
          onClose={() => {}}
        />
      </QueryClientProvider>,
    );

    await screen.findByText("Second bug");

    // Local drawer state and ReplayPlayer state must both be reset cleanly.
    expect(screen.queryByRole("button", { name: "Dispatch AI Fix" })).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(
      screen.getByLabelText<HTMLInputElement>("Retest preview URL").value,
    ).toBe("");
    expect(screen.getByText("0.0s / 4.0s")).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "All" }).getAttribute("aria-pressed"),
    ).toBe("true");
    expect(
      screen.getByRole("button", { name: "Network" }).getAttribute("aria-pressed"),
    ).toBe("false");
    expect(screen.getByText(/button#second/)).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /Hand off to AI Fix/i }));
    expect(
      screen.getByLabelText<HTMLTextAreaElement>("AI fix instructions").value,
    ).toBe("");
  });
});
