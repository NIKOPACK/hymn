import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type {
  ApprovalRequest,
  CapabilityKey,
  ManagedResource,
  Team,
  TriageInboxItem,
} from "../api/types.ts";
import { ResourceProxyDrawer } from "../features/access/ResourceProxyDrawer.tsx";
import { App } from "./App.tsx";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  window.localStorage.clear();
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

describe("Slice 9: High-Risk Approval & Unified Triage Inbox", () => {
  it("hides Triage Bell and makes zero /triage or /approvals calls on Day-0 teams", async () => {
    const teamId = "10101010-1010-4000-8000-000000000001";
    const memberId = "20202020-2020-4000-8000-000000000001";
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
      name: "Day0-Team",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      enabledCapabilities: day0Caps,
      currentMemberId: memberId,
      currentMemberIsOwner: true,
      createdAt: "2026-12-05T00:00:00Z",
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
                id: "90909090-9090-4000-8000-000000000001",
                email: "alice@hymn.dev",
                displayName: "Alice",
                createdAt: "2026-12-05T00:00:00Z",
              },
              teams: [team],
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

    expect(screen.queryByRole("button", { name: "Open triage inbox" })).toBeNull();
    expect(
      calledUrls.some((u) => u.includes("/triage") || u.includes("/approvals")),
    ).toBe(false);
  });

  it("renders HighRiskApprovalOverlay and TriageInboxDrawer, approves via overlay and keyboard, and preserves modal exclusivity with zero emojis", async () => {
    const teamId = "10101010-1010-4000-8000-000000000002";
    const managerMemberId = "20202020-2020-4000-8000-000000000002";
    const approvalId = "30303030-3030-4000-8000-000000000001";
    const snapshotId = "40404040-4040-4000-8000-000000000001";
    const bugId = "50505050-5050-4000-8000-000000000001";

    const enabledCaps: CapabilityKey[] = [
      "team_space_core",
      "my_desk_cli",
      "simple_task_board",
      "branch_arena_core",
      "high_risk_approval",
      "workspace_snapshot_handoff",
      "bug_floating_ball",
    ];

    const team: Team = {
      id: teamId,
      name: "Approval-Web",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "tree_acl",
      enabledCapabilities: enabledCaps,
      currentMemberId: managerMemberId,
      currentMemberIsOwner: false,
      createdAt: "2026-12-05T00:00:00Z",
    };

    const futureIso = new Date(Date.now() + 240_000).toISOString();
    let currentApproval: ApprovalRequest = {
      id: approvalId,
      teamId,
      resourceId: "60606060-6060-4000-8000-000000000001",
      resourceName: "Prod Orders DB",
      permissionNodePath: "/team/resources/prod/orders-db",
      kind: "sql",
      requesterMemberId: "20202020-2020-4000-8000-000000000099",
      requesterName: "Bob Dev",
      requesterHarness: "claude_code",
      actionSummary: "UPDATE orders SET status = ? WHERE id = ?",
      status: "pending",
      timeoutSeconds: 300,
      expiresAt: futureIso,
      decisionNote: "",
      executionStatus: "",
      executionResultJson: "{}",
      canDecide: true,
      canExecute: false,
      createdAt: "2026-12-05T12:00:00Z",
      updatedAt: "2026-12-05T12:00:00Z",
    };

    const decisions: Array<Record<string, unknown>> = [];

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);

        if (url.endsWith("/api/v1/auth/me")) {
          return jsonResponse({
            user: {
              id: "90909090-9090-4000-8000-000000000002",
              email: "carol@hymn.dev",
              displayName: "Carol Manager",
              createdAt: "2026-12-05T00:00:00Z",
            },
            teams: [team],
          });
        }
        if (url.endsWith("/api/v1/capabilities")) {
          return jsonResponse({
            items: enabledCaps.map((key) => ({
              key,
              featureId: "F2.6",
              release: "v0.3",
              defaultEnabled: false,
              shipped: true,
            })),
          });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/approvals/${approvalId}/decide`) && method === "POST") {
          const body = await readRequestJson(input, init);
          decisions.push(body);
          currentApproval = {
            ...currentApproval,
            status: body.decision === "approve" ? "approved" : "rejected",
            canDecide: false,
            canExecute: body.decision === "approve",
          };
          return jsonResponse(currentApproval);
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/approvals/${approvalId}/execute`) && method === "POST") {
          currentApproval = {
            ...currentApproval,
            status: "executed",
            executionStatus: "succeeded",
            canExecute: false,
          };
          return jsonResponse({
            approval: currentApproval,
          });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/approvals`) && method === "GET") {
          return jsonResponse({ items: [currentApproval] });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/triage`) && method === "GET") {
          const items: TriageInboxItem[] = [];
          if (currentApproval.status === "pending" || currentApproval.status === "approved") {
            items.push({
              id: `approval:${approvalId}`,
              kind: "approval",
              title: "Prod Orders DB · sql",
              subtitle: "Bob Dev (claude_code) · UPDATE orders SET status = ? WHERE id = ?",
              status: currentApproval.status,
              actionHint:
                currentApproval.status === "pending"
                  ? "Approve or reject"
                  : "Run approved",
              resourcePath: "/team/resources/prod/orders-db",
              targetId: approvalId,
              expiresAt: futureIso,
              createdAt: "2026-12-05T12:00:00Z",
              canApprove: currentApproval.canDecide,
            });
          }
          items.push(
            {
              id: `snapshot:${snapshotId}`,
              kind: "snapshot",
              title: "Snapshot · feat/deadlock",
              subtitle: "Investigate lock contention",
              status: "ready",
              actionHint: "Clone to My Desk",
              resourcePath: "/team/workspaces",
              targetId: snapshotId,
              createdAt: "2026-12-05T11:55:00Z",
              canApprove: false,
            },
            {
              id: `bug:${bugId}`,
              kind: "bug",
              title: "#12 Checkout button spins",
              subtitle: "feat/checkout · QA",
              status: "todo",
              actionHint: "Inspect bug",
              resourcePath: "/team/qa",
              targetId: bugId,
              createdAt: "2026-12-05T11:50:00Z",
              canApprove: false,
            },
          );
          return jsonResponse({
            pendingApprovalsCount: currentApproval.status === "pending" ? 1 : 0,
            items,
          });
        }
        if (url.includes(`/api/v1/teams/${teamId}/bugs/${bugId}`)) {
          return jsonResponse({
            id: bugId,
            teamId,
            taskId: "70707070-7070-4000-8000-000000000001",
            reporterMemberId: managerMemberId,
            reporterDisplayName: "QA",
            previewUrl: "https://preview.local",
            branchName: "feat/checkout",
            commitSha: "abc123",
            viewport: "1280x800",
            userAgent: "Test",
            reproSteps: "Click checkout",
            screenshotDataUrl: "",
            annotationsJson: "[]",
            consoleErrorsJson: "[]",
            networkErrorsJson: "[]",
            taskSeqNumber: 12,
            taskTitle: "Checkout button spins",
            taskDescription: "Spins indefinitely",
            taskStatus: "todo",
            taskPriority: "high",
            createdAt: "2026-12-05T11:50:00Z",
          });
        }
        return jsonResponse({ items: [] });
      }),
    );

    const { container } = render(<App />);

    // Real-time HighRiskApprovalOverlay appears with countdown & sanitized command.
    const overlay = await screen.findByRole("region", {
      name: "High-risk approval request",
    });
    expect(overlay.textContent).toContain("Prod Orders DB");
    expect(overlay.textContent).toContain("UPDATE orders SET status = ? WHERE id = ?");
    expect(screen.getByTestId("overlay-countdown").textContent).toMatch(/\d{2}:\d{2}/);
    expect(EMOJI_REGEX.test(container.textContent)).toBe(false);

    // Dismissing overlay collapses back into the Triage Bell badge.
    fireEvent.click(screen.getByRole("button", { name: "Dismiss approval overlay" }));
    await waitFor(() => {
      expect(
        screen.queryByRole("region", { name: "High-risk approval request" }),
      ).toBeNull();
    });

    // Open Triage Inbox via Bell button.
    const bellBtn = screen.getByRole("button", { name: "Open triage inbox" });
    expect(bellBtn.textContent).toContain("1");
    fireEvent.click(bellBtn);

    const drawer = await screen.findByRole("dialog", { name: "Triage inbox" });
    expect(drawer.textContent).toContain("Prod Orders DB · sql");
    expect(drawer.textContent).toContain("Snapshot · feat/deadlock");
    expect(drawer.textContent).toContain("#12 Checkout button spins");
    expect(document.querySelectorAll('[role="dialog"][aria-modal="true"]').length).toBe(1);
    expect(EMOJI_REGEX.test(drawer.textContent)).toBe(false);

    // Keyboard shortcut '3' approves the selected pending approval item.
    fireEvent.keyDown(window, { key: "g" });
    fireEvent.keyDown(window, { key: "3" });
    // A navigation chord consumed inside the dialog must never submit a decision.
    expect(await screen.findByRole("button", { name: "Close triage inbox" })).toBeTruthy();
    expect(decisions).toHaveLength(0);
    fireEvent.keyDown(window, { key: "3" });
    await waitFor(() => {
      expect(decisions.length).toBe(1);
      expect(decisions[0]?.decision).toBe("approve");
    });

    // Now the item becomes approved with Run Approved button.
    const runApprovedBtn = await screen.findByRole("button", {
      name: "Run Approved",
    });
    fireEvent.click(runApprovedBtn);
    await waitFor(() => {
      expect(drawer.textContent).toContain("Executed sql");
    });

    // Esc closes Triage Inbox cleanly.
    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => {
      expect(screen.queryByRole("dialog", { name: "Triage inbox" })).toBeNull();
    });
  });

  it("handles 202 ApprovalPendingResponse in ResourceProxyDrawer and executes once approved", async () => {
    const teamId = "10101010-1010-4000-8000-000000000003";
    const resourceId = "60606060-6060-4000-8000-000000000003";
    const approvalId = "30303030-3030-4000-8000-000000000003";

    const team: Team = {
      id: teamId,
      name: "Proxy-Approval-Team",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "tree_acl",
      enabledCapabilities: [
        "team_space_core",
        "sql_secret_proxy",
        "high_risk_approval",
      ],
      currentMemberId: "20202020-2020-4000-8000-000000000003",
      currentMemberIsOwner: false,
      createdAt: "2026-12-05T00:00:00Z",
    };

    const resource: ManagedResource = {
      id: resourceId,
      teamId,
      permissionNodePath: "/team/resources/prod/orders-db",
      name: "Prod Orders DB",
      kind: "sql",
      targetHost: "pg-prod.internal",
      targetPort: 5432,
      targetUser: "rw",
      targetDatabase: "orders",
      baseUrl: "",
      hasSecret: true,
      hostKeyFingerprint: "",
      policy: { maxRows: 200, readOnly: false, maskedColumns: ["email"] },
      createdAt: "2026-12-05T00:00:00Z",
      updatedAt: "2026-12-05T00:00:00Z",
    };

    const futureIso = new Date(Date.now() + 250_000).toISOString();
    let ticketStatus: ApprovalRequest["status"] = "pending";
    let canExec = false;

    const baseApproval = (): ApprovalRequest => ({
      id: approvalId,
      teamId,
      resourceId,
      resourceName: "Prod Orders DB",
      permissionNodePath: "/team/resources/prod/orders-db",
      kind: "sql",
      requesterMemberId: team.currentMemberId,
      requesterName: "Bob",
      requesterHarness: "manual",
      actionSummary: "UPDATE orders SET status = ? WHERE id = ?",
      status: ticketStatus,
      timeoutSeconds: 300,
      expiresAt: futureIso,
      decisionNote: "",
      executionStatus: ticketStatus === "executed" ? "succeeded" : "",
      executionResultJson: "{}",
      canDecide: false,
      canExecute: canExec,
      createdAt: "2026-12-05T12:00:00Z",
      updatedAt: "2026-12-05T12:00:00Z",
    });

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);
        if (url.includes("/proxy-audit")) {
          return Promise.resolve(jsonResponse({ items: [] }));
        }
        if (url.endsWith(`/resources/${resourceId}/sql/query`) && method === "POST") {
          return Promise.resolve(
            jsonResponse(
              {
                code: "APPROVAL_REQUIRED",
                message: "high-risk operation queued for manager approval",
                approvalRequest: baseApproval(),
              },
              202,
            ),
          );
        }
        if (url.endsWith(`/approvals/${approvalId}`) && method === "GET") {
          return Promise.resolve(jsonResponse(baseApproval()));
        }
        if (url.endsWith(`/approvals/${approvalId}/execute`) && method === "POST") {
          ticketStatus = "executed";
          canExec = false;
          return Promise.resolve(
            jsonResponse({
              approval: baseApproval(),
              sqlResult: {
                resourceId,
                statementKind: "UPDATE",
                isReadOnly: false,
                originalSql: "UPDATE orders SET status = 'REFUNDED' WHERE id = 10492",
                rewrittenSql: "UPDATE orders SET status = 'REFUNDED' WHERE id = 10492",
                columns: ["id", "email", "status"],
                maskedColumns: ["email"],
                rows: [[10492, "***", "REFUNDED"]],
                rowCount: 1,
                durationMs: 12,
              },
            }),
          );
        }
        return Promise.resolve(jsonResponse({}));
      }),
    );

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const { container } = render(
      <QueryClientProvider client={qc}>
        <ResourceProxyDrawer
          open
          team={team}
          resource={resource}
          canManage={false}
          onClose={() => {}}
        />
      </QueryClientProvider>,
    );

    const sqlInput = await screen.findByLabelText(/SQL query/i);
    fireEvent.change(sqlInput, {
      target: { value: "UPDATE orders SET status = 'REFUNDED' WHERE id = 10492" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Run SQL" }));

    const statusBanner = await screen.findByRole("status");
    expect(statusBanner.textContent).toContain("Approval ticket: pending");
    expect(EMOJI_REGEX.test(container.textContent)).toBe(false);

    // Simulate manager approving remotely -> click Refresh status -> Execute Approved appears!
    ticketStatus = "approved";
    canExec = true;
    fireEvent.click(screen.getByRole("button", { name: "Refresh status" }));

    const execBtn = await screen.findByRole("button", {
      name: "Execute Approved",
    });
    fireEvent.click(execBtn);

    await screen.findByText("REFUNDED");
    expect(screen.getByText("***")).toBeTruthy();
  });

  it("surfaces 503 SOURCE_UNAVAILABLE honestly in TriageInboxDrawer instead of rendering fake Queue clear", async () => {
    const teamId = "10101010-1010-4000-8000-000000000004";
    const enabledCaps: CapabilityKey[] = [
      "team_space_core",
      "my_desk_cli",
      "high_risk_approval",
    ];
    const team: Team = {
      id: teamId,
      name: "Error-Honest-Team",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "tree_acl",
      enabledCapabilities: enabledCaps,
      currentMemberId: "20202020-2020-4000-8000-000000000004",
      currentMemberIsOwner: true,
      createdAt: "2026-12-05T00:00:00Z",
    };

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = requestUrl(input);
        if (url.endsWith("/api/v1/auth/me")) {
          return Promise.resolve(
            jsonResponse({
              user: {
                id: "90909090-9090-4000-8000-000000000004",
                email: "alice4@hymn.dev",
                displayName: "Alice",
                createdAt: "2026-12-05T00:00:00Z",
              },
              teams: [team],
            }),
          );
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/triage`)) {
          return Promise.resolve(
            jsonResponse(
              { code: "SOURCE_UNAVAILABLE", message: "database unavailable" },
              503,
            ),
          );
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/approvals`)) {
          return Promise.resolve(jsonResponse({ items: [] }));
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    render(<App />);
    const bellBtn = await screen.findByRole("button", {
      name: "Open triage inbox",
    });
    fireEvent.click(bellBtn);

    const drawer = await screen.findByRole("dialog", { name: "Triage inbox" });
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("database unavailable");
    expect(drawer.textContent).not.toContain("Queue clear");
  });
});
