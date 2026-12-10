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
  ApprovalRequest,
  CapabilityKey,
  DocCheckResult,
  ManagedResource,
  PipelineRun,
  Team,
  TriageInboxItem,
} from "../api/types.ts";
import { AccessResourceMapView } from "../features/access/AccessResourceMapView.tsx";
import { ResourceProxyDrawer } from "../features/access/ResourceProxyDrawer.tsx";
import { TriageInboxDrawer } from "../features/approvals/TriageInboxDrawer.tsx";
import { ArenaShareLinksModal } from "../features/arena/ArenaShareLinksModal.tsx";
import { ReplayPlayer } from "../features/bugs/ReplayPlayer.tsx";
import { MyDeskView } from "../features/desk/MyDeskView.tsx";
import { DocCheckPanel } from "../features/pipelines/DocCheckPanel.tsx";
import { ReleaseGatePanel } from "../features/pipelines/ReleaseGatePanel.tsx";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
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

function makeClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });
}

function makeTeam(teamId: string, memberId: string, caps: CapabilityKey[]): Team {
  return {
    id: teamId,
    name: "Regression Team",
    gitProvider: "github",
    modelAuthMode: "byos",
    byosAccountSharing: "strict_personal",
    aclMode: "tree_acl",
    enabledCapabilities: caps,
    currentMemberId: memberId,
    currentMemberIsOwner: true,
    createdAt: "2026-12-08T00:00:00Z",
  };
}

describe("v0.3 Codex review regression fixes", () => {
  it("TriageInboxDrawer preserves selection by key across reorders, gates shortcuts on error/loading, and renders unknown executionStatus", async () => {
    const teamId = "10101010-1010-4000-8000-000000000601";
    const app1Id = "20202020-2020-4000-8000-000000000601";
    const app2Id = "20202020-2020-4000-8000-000000000602";
    const futureExpiry = new Date(Date.now() + 600_000).toISOString();

    const makeApproval = (id: string, summary: string, canExecute = false): ApprovalRequest => ({
      id,
      teamId,
      resourceId: "30303030-3030-4000-8000-000000000601",
      resourceName: "Prod SSH",
      permissionNodePath: "/team/resources/prod",
      kind: "ssh",
      requesterMemberId: "40404040-4040-4000-8000-000000000601",
      requesterName: "Bob",
      requesterHarness: "claude_code",
      actionSummary: summary,
      status: canExecute ? "approved" : "pending",
      timeoutSeconds: 600,
      expiresAt: futureExpiry,
      decisionNote: "",
      executionStatus: "",
      executionResultJson: "",
      canDecide: !canExecute,
      canExecute,
      createdAt: "2026-12-08T00:00:00Z",
      updatedAt: "2026-12-08T00:00:00Z",
    });

    const item1: TriageInboxItem = {
      id: "triage-1",
      kind: "approval",
      targetId: app1Id,
      title: "First item",
      subtitle: "pending ssh",
      status: "pending",
      actionHint: "Approve or reject",
      canApprove: true,
      createdAt: "2026-12-08T00:00:00Z",
    };
    const item2: TriageInboxItem = {
      id: "triage-2",
      kind: "approval",
      targetId: app2Id,
      title: "Second item",
      subtitle: "pending ssh",
      status: "pending",
      actionHint: "Approve or reject",
      canApprove: true,
      createdAt: "2026-12-08T00:00:00Z",
    };

    const decidedIDs: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);
        if (url.includes(`/approvals/${app2Id}/decide`) && method === "POST") {
          decidedIDs.push(app2Id);
          return Promise.resolve(jsonResponse(makeApproval(app2Id, "second", true)));
        }
        if (url.includes(`/approvals/${app1Id}/execute`) && method === "POST") {
          return Promise.resolve(
            jsonResponse({
              approval: {
                ...makeApproval(app1Id, "first", false),
                status: "executed",
                executionStatus: "",
              },
            }),
          );
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    const qc = makeClient();
    const baseProps = {
      open: true,
      teamId,
      teamName: "Regression Team",
      approvals: [
        makeApproval(app1Id, "cmd-one", true),
        makeApproval(app2Id, "cmd-two", false),
      ],
      onRefresh: vi.fn(),
      onNavigateDesk: vi.fn(),
      onOpenBugDetail: vi.fn(),
      onClose: vi.fn(),
    };

    const view = render(
      <QueryClientProvider client={qc}>
        <TriageInboxDrawer
          {...baseProps}
          items={[item1, item2]}
          isLoading={false}
          errorMessage={null}
        />
      </QueryClientProvider>,
    );

    // Move selection down to item2 (`approval:${app2Id}`).
    fireEvent.keyDown(window, { key: "ArrowDown" });

    // Reorder items (item2 moves to index 0, item1 moves to index 1) and also simulate transient error:
    // shortcut "3" MUST be suppressed while errorMessage !== null!
    view.rerender(
      <QueryClientProvider client={qc}>
        <TriageInboxDrawer
          {...baseProps}
          items={[item2, item1]}
          isLoading={false}
          errorMessage="Temporary failure"
        />
      </QueryClientProvider>,
    );
    fireEvent.keyDown(window, { key: "3" });
    expect(decidedIDs).toHaveLength(0);

    // Clear error and press "ArrowDown" then "ArrowUp" or press "3" directly — must target selected item2!
    view.rerender(
      <QueryClientProvider client={qc}>
        <TriageInboxDrawer
          {...baseProps}
          items={[item1, item2]}
          isLoading={false}
          errorMessage={null}
        />
      </QueryClientProvider>,
    );
    fireEvent.keyDown(window, { key: "3" });
    await waitFor(() => {
      expect(decidedIDs).toEqual([app2Id]);
    });

    // Execute app1Id where backend returns empty executionStatus -> renders "unknown" (never "succeeded").
    fireEvent.click(screen.getByRole("button", { name: "Run Approved" }));
    await waitFor(() => {
      expect(screen.getByText(/Executed ssh · unknown/)).toBeTruthy();
    });
  });

  it("MyDeskView filters untrackedContents by edited untracked list and recomputes sizeBytes", async () => {
    const teamId = "10101010-1010-4000-8000-000000000602";
    const memberId = "20202020-2020-4000-8000-000000000603";
    const wsId = "30303030-3030-4000-8000-000000000603";
    const team = makeTeam(teamId, memberId, [
      "team_space_core",
      "my_desk_cli",
      "workspace_snapshot_handoff",
    ]);

    let capturedBody: Record<string, unknown> | null = null;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);
        if (url.endsWith(`/api/v1/teams/${teamId}/workspaces`) && method === "GET") {
          return jsonResponse({
            items: [
              {
                id: wsId,
                teamId,
                memberId,
                memberDisplayName: "Alice",
                branchName: "feat/snap",
                status: "running",
                credentialMountPolicy: "per_member_volume",
                lastActivityAt: "2026-12-08T00:00:00Z",
                createdAt: "2026-12-08T00:00:00Z",
              },
            ],
          });
        }
        if (url.endsWith(`/api/v1/teams/${teamId}/snapshots`) && method === "POST") {
          capturedBody = await readRequestJson(input, init);
          return jsonResponse(
            {
              id: "snap-1",
              teamId,
              authorMemberId: memberId,
              authorDisplayName: "Alice",
              workspaceId: wsId,
              branchName: "feat/snap",
              status: "frozen",
              dirtyDiffSummary: "",
              untrackedFiles: capturedBody["untrackedFiles"],
              sizeBytes: capturedBody["sizeBytes"],
              strippedSecretPaths: [],
              createdAt: "2026-12-08T00:00:00Z",
            },
            201,
          );
        }
        return jsonResponse({ items: [] });
      }),
    );

    render(
      <QueryClientProvider client={makeClient()}>
        <MyDeskView
          team={team}
          selectedWorkspaceId={wsId}
          onSelectWorkspace={vi.fn()}
          onOpenTasks={vi.fn()}
        />
      </QueryClientProvider>,
    );

    const openSnapBtn = await screen.findByRole("button", {
      name: /Snapshot \/ Handoff/i,
    });
    fireEvent.click(openSnapBtn);

    fireEvent.change(
      screen.getByLabelText("Paste hymn-snapshot-capture JSON (optional)"),
      {
        target: {
          value: JSON.stringify({
            untrackedFiles: ["keep.txt", "drop.txt"],
            untrackedFileContents: {
              "keep.txt": "abc",
              "drop.txt": "must-not-be-sent",
            },
          }),
        },
      },
    );
    fireEvent.click(screen.getByRole("button", { name: "Load Capture JSON" }));

    // User removes "drop.txt" from the untracked files field before freezing.
    fireEvent.change(screen.getByLabelText("Untracked files (comma-separated)"), {
      target: { value: "keep.txt" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Freeze Snapshot" }));

    await waitFor(() => {
      expect(capturedBody).not.toBeNull();
    });
    expect(capturedBody?.["untrackedFiles"]).toEqual(["keep.txt"]);
    expect(capturedBody?.["untrackedFileContents"]).toEqual({ "keep.txt": "abc" });
    expect(capturedBody?.["sizeBytes"]).toBe(3);
  });

  it("DocCheckPanel updates without sticky override and passes standalone repoId/baseBranch; ReleaseGatePanel follows activeRun", async () => {
    const teamId = "10101010-1010-4000-8000-000000000604";
    const repoId = "50505050-5050-4000-8000-000000000604";
    let resultsList: DocCheckResult[] = [
      {
        id: "dc-old",
        teamId,
        branchName: "feat/old",
        commitSha: "old111",
        enforcement: "warn",
        status: "warning",
        freshnessStatus: "stale",
        brokenLinks: [],
        lintIssues: [],
        missingDocUpdates: [],
        summary: "Old warning",
        checkedAt: "2026-12-08T01:00:00Z",
      },
    ];
    let runDocBody: Record<string, unknown> | null = null;

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);
        if (url.endsWith(`/pipelines/doc-check/results`) && method === "GET") {
          return jsonResponse({ items: resultsList });
        }
        if (url.endsWith(`/pipelines/doc-check/rules`) && method === "GET") {
          return jsonResponse({ items: [] });
        }
        if (url.endsWith(`/pipelines/doc-check/run`) && method === "POST") {
          runDocBody = await readRequestJson(input, init);
          const created: DocCheckResult = {
            id: "dc-new",
            teamId,
            repoId,
            branchName: "feat/standalone",
            commitSha: "new222",
            enforcement: "warn",
            status: "passed",
            freshnessStatus: "fresh",
            brokenLinks: [],
            lintIssues: [],
            missingDocUpdates: [],
            summary: "All docs up to date",
            checkedAt: "2026-12-08T02:00:00Z",
          };
          resultsList = [created];
          return jsonResponse(created);
        }
        if (url.endsWith(`/releases`) && method === "GET") {
          return jsonResponse({ items: [] });
        }
        return jsonResponse({ items: [] });
      }),
    );

    const qc = makeClient();
    render(
      <QueryClientProvider client={qc}>
        <DocCheckPanel
          teamId={teamId}
          activeRun={undefined}
          repos={[
            {
              id: repoId,
              teamId,
              provider: "github",
              name: "acme/hymn",
              owner: "acme",
              repoName: "hymn",
              remoteUrl: "https://github.com/acme/hymn",
              defaultBranch: "main",
              hasAccessToken: false,
              hasCiWebhookSecret: false,
              lastSyncedEventCursor: "",
              lastCommitSha: "",
              createdAt: "2026-12-08T00:00:00Z",
            },
          ]}
          defaultBranchName="feat/standalone"
        />
      </QueryClientProvider>,
    );

    await waitFor(() => {
      expect(screen.getByText(/feat\/old/)).toBeTruthy();
    });

    fireEvent.change(screen.getByLabelText("Run doc check repository"), {
      target: { value: repoId },
    });
    fireEvent.change(screen.getByLabelText("Doc check base branch"), {
      target: { value: "release/0.3" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Run Doc Check" }));

    await waitFor(() => {
      expect(screen.getAllByText("DOC PASS").length).toBeGreaterThan(0);
    });
    expect(runDocBody?.["repoId"]).toBe(repoId);
    expect(runDocBody?.["baseBranch"]).toBe("release/0.3");

    // External cache invalidation to newer result replaces previous card because there is no sticky latestOverride!
    resultsList = [
      {
        id: "dc-newer",
        teamId,
        repoId,
        branchName: "feat/external-sync",
        commitSha: "ext333",
        enforcement: "block",
        status: "failed",
        freshnessStatus: "stale",
        brokenLinks: [],
        lintIssues: [],
        missingDocUpdates: [],
        summary: "Missing external sync docs",
        checkedAt: "2026-12-08T03:00:00Z",
      },
    ];
    await qc.invalidateQueries({ queryKey: ["doc-check-results", teamId] });
    await waitFor(() => {
      expect(screen.getAllByText("DOC FAIL").length).toBeGreaterThan(0);
      expect(screen.getByText(/feat\/external-sync/)).toBeTruthy();
    });

    const runA: PipelineRun = {
      id: "run-a",
      teamId,
      branchName: "feat/run-a",
      baseBranch: "main",
      commitSha: "aaa1111",
      triggerSource: "manual",
      status: "running",
      rawConfigYaml: "",
      stages: [],
      createdAt: "2026-12-08T00:00:00Z",
      updatedAt: "2026-12-08T00:00:00Z",
    };
    const runB: PipelineRun = {
      ...runA,
      id: "run-b",
      branchName: "feat/run-b",
      commitSha: "bbb2222",
    };

    const releaseView = render(
      <QueryClientProvider client={qc}>
        <ReleaseGatePanel teamId={teamId} activeRun={runA} />
      </QueryClientProvider>,
    );
    expect(
      screen.getByLabelText<HTMLInputElement>("Release branch").value,
    ).toBe("feat/run-a");
    expect(
      screen.getByLabelText<HTMLInputElement>("Release commit SHA").value,
    ).toBe("aaa1111");

    releaseView.rerender(
      <QueryClientProvider client={qc}>
        <ReleaseGatePanel teamId={teamId} activeRun={runB} />
      </QueryClientProvider>,
    );
    expect(
      screen.getByLabelText<HTMLInputElement>("Release branch").value,
    ).toBe("feat/run-b");
    expect(
      screen.getByLabelText<HTMLInputElement>("Release commit SHA").value,
    ).toBe("bbb2222");
  });

  it("ArenaShareLinksModal clears createdSecret on revoke and resets state when remounted per topic", async () => {
    const teamId = "10101010-1010-4000-8000-000000000605";
    const topic1 = "60606060-6060-4000-8000-000000000601";
    const topic2 = "60606060-6060-4000-8000-000000000602";
    const linkId = "70707070-7070-4000-8000-000000000601";
    let issuedLinks: Array<Record<string, unknown>> = [];

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);
        if (url.endsWith(`/share-links`) && method === "GET") {
          return Promise.resolve(jsonResponse({ items: issuedLinks }));
        }
        if (url.endsWith(`/share-links`) && method === "POST") {
          const link = {
            id: linkId,
            teamId,
            topicId: topic1,
            label: "Design Share",
            allowPins: true,
            allowVotes: true,
            revoked: false,
            guestPinCount: 0,
            guestVoteCount: 0,
            expiresAt: "2026-12-09T00:00:00Z",
            createdAt: "2026-12-08T00:00:00Z",
          };
          issuedLinks = [link];
          return Promise.resolve(
            jsonResponse(
              {
                link,
                sharePath: "/review/tok-once",
                accessCode: "4321",
              },
              201,
            ),
          );
        }
        if (url.endsWith(`/share-links/${linkId}`) && method === "DELETE") {
          issuedLinks = issuedLinks.map((l) => ({ ...l, revoked: true }));
          return Promise.resolve(new Response(null, { status: 204 }));
        }
        return Promise.resolve(jsonResponse({}));
      }),
    );

    const qc = makeClient();
    const view = render(
      <QueryClientProvider client={qc}>
        <ArenaShareLinksModal
          key={`${teamId}:${topic1}`}
          open
          teamId={teamId}
          topicId={topic1}
          topicTitle="Topic 1"
          onClose={vi.fn()}
        />
      </QueryClientProvider>,
    );

    fireEvent.click(screen.getByRole("button", { name: "Create Share Link" }));
    await waitFor(() => {
      expect(screen.getByText("/review/tok-once")).toBeTruthy();
    });

    fireEvent.click(screen.getByRole("button", { name: "Revoke link Design Share" }));
    await waitFor(() => {
      expect(screen.queryByText("/review/tok-once")).toBeNull();
    });

    // Switch topic key -> transient input state resets.
    fireEvent.change(screen.getByLabelText("Label (optional)"), {
      target: { value: "Dirty Label" },
    });
    expect(
      screen.getByLabelText<HTMLInputElement>("Label (optional)").value,
    ).toBe("Dirty Label");

    view.rerender(
      <QueryClientProvider client={qc}>
        <ArenaShareLinksModal
          key={`${teamId}:${topic2}`}
          open
          teamId={teamId}
          topicId={topic2}
          topicTitle="Topic 2"
          onClose={vi.fn()}
        />
      </QueryClientProvider>,
    );
    expect(
      screen.getByLabelText<HTMLInputElement>("Label (optional)").value,
    ).toBe("");
  });

  it("ResourceProxyDrawer surfaces approval status errors honestly and updates status cache on execute", async () => {
    const teamId = "10101010-1010-4000-8000-000000000606";
    const memberId = "20202020-2020-4000-8000-000000000606";
    const resourceId = "30303030-3030-4000-8000-000000000606";
    const approvalId = "40404040-4040-4000-8000-000000000606";
    const team = makeTeam(teamId, memberId, [
      "team_space_core",
      "access_resource_map",
      "ssh_secret_proxy",
      "high_risk_approval",
    ]);
    const resource: ManagedResource = {
      id: resourceId,
      teamId,
      name: "Prod SSH",
      kind: "ssh",
      permissionNodePath: "/team/resources/prod",
      targetHost: "prod.internal",
      targetPort: 22,
      targetUser: "deploy",
      targetDatabase: "",
      baseUrl: "",
      hostKeyFingerprint: "SHA256:test",
      hasSecret: true,
      policy: {},
      createdAt: "2026-12-08T00:00:00Z",
      updatedAt: "2026-12-08T00:00:00Z",
    };

    const futureExpiry = new Date(Date.now() + 600_000).toISOString();
    let statusShouldFail = true;

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);
        if (url.endsWith(`/ssh/exec`) && method === "POST") {
          return Promise.resolve(
            jsonResponse(
              {
                code: "APPROVAL_REQUIRED",
                message: "High-risk command queued for approval",
                approvalRequest: {
                  id: approvalId,
                  teamId,
                  resourceId,
                  requesterMemberId: memberId,
                  requesterDisplayName: "Alice",
                  kind: "ssh",
                  permissionNodePath: "/team/resources/prod",
                  actionSummary: "systemctl restart web",
                  status: "approved",
                  canDecide: false,
                  canExecute: true,
                  executionStatus: "pending",
                  expiresAt: futureExpiry,
                  createdAt: "2026-12-08T00:00:00Z",
                },
              },
              202,
            ),
          );
        }
        if (url.endsWith(`/approvals/${approvalId}`) && method === "GET") {
          if (statusShouldFail) {
            return Promise.resolve(
              jsonResponse(
                { code: "SOURCE_UNAVAILABLE", message: "Approval store offline" },
                503,
              ),
            );
          }
          return Promise.resolve(
            jsonResponse({
              id: approvalId,
              teamId,
              resourceId,
              requesterMemberId: memberId,
              requesterDisplayName: "Alice",
              kind: "ssh",
              permissionNodePath: "/team/resources/prod",
              actionSummary: "systemctl restart web",
              status: "approved",
              canDecide: false,
              canExecute: true,
              executionStatus: "pending",
              expiresAt: futureExpiry,
              createdAt: "2026-12-08T00:00:00Z",
            }),
          );
        }
        if (url.endsWith(`/approvals/${approvalId}/execute`) && method === "POST") {
          return Promise.resolve(
            jsonResponse({
              approval: {
                id: approvalId,
                teamId,
                resourceId,
                requesterMemberId: memberId,
                requesterDisplayName: "Alice",
                kind: "ssh",
                permissionNodePath: "/team/resources/prod",
                actionSummary: "systemctl restart web",
                status: "executed",
                canDecide: false,
                canExecute: false,
                executionStatus: "succeeded",
                expiresAt: futureExpiry,
                createdAt: "2026-12-08T00:00:00Z",
              },
              sshResult: {
                resourceId,
                command: "systemctl restart web",
                actionClass: "write",
                exitCode: 0,
                stdout: "ok",
                stderr: "",
                durationMs: 12,
              },
            }),
          );
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    const qc = makeClient();
    render(
      <QueryClientProvider client={qc}>
        <ResourceProxyDrawer
          open
          team={team}
          resource={resource}
          canManage
          onClose={vi.fn()}
        />
      </QueryClientProvider>,
    );

    fireEvent.click(screen.getByRole("button", { name: "Run SSH" }));
    await waitFor(() => {
      expect(screen.getByText(/Approval store offline/)).toBeTruthy();
    });
    expect(
      screen.getByRole<HTMLButtonElement>("button", {
        name: "Execute Approved",
      }).disabled,
    ).toBe(true);

    statusShouldFail = false;
    fireEvent.click(screen.getByRole("button", { name: "Refresh status" }));
    await waitFor(() => {
      expect(
        screen.getByRole<HTMLButtonElement>("button", {
          name: "Execute Approved",
        }).disabled,
      ).toBe(false);
    });

    fireEvent.click(screen.getByRole("button", { name: "Execute Approved" }));
    await waitFor(() => {
      expect(screen.getByText("Approval ticket: executed")).toBeTruthy();
    });
    const cached = qc.getQueryData<ApprovalRequest>([
      "proxy-approval-status",
      teamId,
      approvalId,
    ]);
    expect(cached?.status).toBe("executed");
  });

  it("AccessResourceMapView does not leak callerEffective when inspecting another member", async () => {
    const teamId = "10101010-1010-4000-8000-000000000607";
    const aliceId = "20202020-2020-4000-8000-000000000607";
    const bobId = "20202020-2020-4000-8000-000000000608";
    const prodNodeId = "80808080-8080-4000-8000-000000000601";
    const team = makeTeam(teamId, aliceId, [
      "team_space_core",
      "tree_acl",
      "access_resource_map",
    ]);

    const overview: AclOverviewResponse = {
      aclMode: "tree_acl",
      canManage: true,
      nodes: [
        {
          id: prodNodeId,
          teamId,
          path: "/team/resources/prod",
          name: "Prod",
          nodeKind: "folder",
          isSystem: true,
          createdAt: "2026-12-08T00:00:00Z",
        },
      ],
      roles: [],
      members: [
        {
          id: aliceId,
          teamId,
          displayName: "Alice",
          email: "alice@hymn.test",
          memberType: "human",
          isOwner: true,
          roleIds: [],
          overrideCount: 0,
          createdAt: "2026-12-08T00:00:00Z",
        },
        {
          id: bobId,
          teamId,
          displayName: "Bob Dev",
          email: "bob@hymn.test",
          memberType: "human",
          isOwner: false,
          roleIds: [],
          overrideCount: 0,
          createdAt: "2026-12-08T00:00:00Z",
        },
      ],
      entries: [],
      callerEffective: [
        {
          nodeId: prodNodeId,
          nodePath: "/team/resources/prod",
          permission: "manage",
          sourceType: "owner",
          sourceNodePath: "/team",
          sourceRoleNames: [],
          inherited: false,
        },
      ],
    };

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = requestUrl(input);
        if (url.endsWith(`/acl/overview`)) {
          return Promise.resolve(jsonResponse(overview));
        }
        if (url.includes(`/acl/effective`) && url.includes(`memberId=${bobId}`)) {
          return Promise.resolve(
            jsonResponse(
              { code: "SOURCE_UNAVAILABLE", message: "Explain failed for Bob" },
              503,
            ),
          );
        }
        if (url.includes(`/acl/effective`)) {
          return Promise.resolve(
            jsonResponse({
              memberId: aliceId,
              isOwner: true,
              items: overview.callerEffective,
            }),
          );
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    render(
      <QueryClientProvider client={makeClient()}>
        <AccessResourceMapView team={team} />
      </QueryClientProvider>,
    );

    const membersTab = await screen.findByRole("tab", { name: /Members \(2\)/ });
    fireEvent.click(membersTab);

    const bobBtn = await screen.findByRole("button", { name: /Bob Dev/ });
    fireEvent.click(bobBtn);

    await waitFor(() => {
      expect(screen.getByText(/Explain failed for Bob/)).toBeTruthy();
    });
    expect(
      screen.queryByRole("button", { name: /Set Prod permission manage/ }),
    ).toBeNull();
  });

  it("ReplayPlayer keeps page route intact when network events carry external URLs", () => {
    const eventsJson = JSON.stringify([
      {
        type: "snapshot",
        timestamp: 1000,
        data: { url: "/checkout", viewport: "1280x720" },
      },
      {
        type: "network",
        timestamp: 2500,
        data: {
          method: "POST",
          status: 500,
          url: "https://payments.internal.example/v1/charge",
        },
      },
    ]);

    render(
      <ReplayPlayer
        replayEventsJson={eventsJson}
        replayDurationMs={3000}
        replayEventCount={2}
        replaySummary=""
      />,
    );

    fireEvent.change(
      screen.getByRole("slider", { name: "Replay timeline scrubber" }),
      {
        target: { value: "3000" },
      },
    );

    expect(screen.getByText("/checkout")).toBeTruthy();
    expect(
      screen.queryByText("https://payments.internal.example/v1/charge"),
    ).toBeNull();
  });
});
