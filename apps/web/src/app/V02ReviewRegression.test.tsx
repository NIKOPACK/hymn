import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { App } from "./App.tsx";
import type { CapabilityKey, ManagedResource, Team } from "../api/types.ts";
import { ResourceProxyDrawer } from "../features/access/ResourceProxyDrawer.tsx";
import { BranchArenaView } from "../features/arena/BranchArenaView.tsx";
import { BugCaptureModal } from "../features/bugs/BugModals.tsx";
import { MyDeskView } from "../features/desk/MyDeskView.tsx";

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

function readStringField(
  obj: Record<string, unknown>,
  key: string,
): string {
  const val = obj[key];
  return typeof val === "string" ? val : "";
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

describe("v0.2 Review Hardening regressions", () => {
  it("enforces fail-closed Tree ACL clipping when denied nodes are omitted, isolates DCO runs, scopes QA Desk by repoId, and keeps Bug screenshot on Clear", async () => {
    const teamId = "10101010-1010-1010-1010-101010101010";
    const memberId = "20202020-2020-2020-2020-202020202020";
    const repoAId = "30303030-3030-3030-3030-303030303031";
    const repoBId = "30303030-3030-3030-3030-303030303032";
    const runAId = "40404040-4040-4040-4040-404040404041";
    const runBId = "40404040-4040-4040-4040-404040404042";

    const enabledCapabilities: CapabilityKey[] = [
      "team_space_core",
      "simple_task_board",
      "my_desk_cli",
      "branch_arena_core",
      "tree_acl",
      "access_resource_map",
      "qa_desk_view",
      "bug_floating_ball",
      "pipeline_track",
      "dco_gate",
    ];

    const team: Team = {
      id: teamId,
      name: "V02 Hardening Team",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "tree_acl",
      currentMemberId: memberId,
      currentMemberIsOwner: false,
      enabledCapabilities,
      createdAt: "2026-12-04T00:00:00Z",
    };

    const createdWorkspaces: Array<Record<string, unknown>> = [];
    const provisionedWorkspaces: Array<Record<string, unknown>> = [];
    const dcoRequests: Array<Record<string, unknown>> = [];
    const existingWsRepoA = {
      id: "50505050-5050-5050-5050-505050505051",
      teamId,
      memberId,
      repoId: repoAId,
      name: "qa-repo-a",
      branchName: "fix/shared-branch",
      status: "running",
      cpuMillicores: 2000,
      memoryMb: 2048,
      idleTimeoutMinutes: 30,
      createdAt: "2026-12-04T00:00:00Z",
      updatedAt: "2026-12-04T00:00:00Z",
    };

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = (
          init?.method ??
          (typeof input !== "string" && !(input instanceof URL)
            ? input.method
            : "GET")
        ).toUpperCase();

        if (url.endsWith("/api/v1/auth/me")) {
          return Promise.resolve(jsonResponse({
            user: {
              id: "99999999-9999-9999-9999-999999999999",
              email: "dev@hymn.dev",
              displayName: "Dev",
              createdAt: "2026-12-04T00:00:00Z",
            },
            teams: [team],
          }));
        }
        if (url.endsWith("/api/v1/capabilities")) {
          return Promise.resolve(jsonResponse({
            items: enabledCapabilities.map((key) => ({
              key,
              featureId: "F0.0",
              release: "v0.2",
              defaultEnabled: true,
              shipped: true,
            })),
          }));
        }
        if (url.endsWith(`/teams/${teamId}/acl/overview`)) {
          return Promise.resolve(jsonResponse({
            aclMode: "tree_acl",
            canManage: false,
            nodes: [
              {
                id: "n-root",
                teamId,
                path: "/team",
                name: "Team Root",
                nodeKind: "root",
                isSystem: true,
                createdAt: "2026-12-04T00:00:00Z",
              },
              {
                id: "n-res",
                teamId,
                path: "/team/resources",
                name: "Resources",
                nodeKind: "folder",
                isSystem: true,
                createdAt: "2026-12-04T00:00:00Z",
              },
            ],
            roles: [],
            members: [],
            entries: [],
          }));
        }
        // Hardened GetACLEffective returns /team:read and omits denied /team/workspaces & /team/code.
        if (url.includes(`/teams/${teamId}/acl/effective`)) {
          return Promise.resolve(jsonResponse({
            aclMode: "tree_acl",
            memberId,
            items: [
              {
                nodeId: "n-root",
                nodePath: "/team",
                permission: "read",
                sourceType: "role_union",
                sourceNodePath: "/team",
                sourceRoleNames: ["Developer"],
                inherited: false,
              },
              {
                nodeId: "n-res",
                nodePath: "/team/resources",
                permission: "read",
                sourceType: "role_union",
                sourceNodePath: "/team/resources",
                sourceRoleNames: ["Developer"],
                inherited: true,
              },
              {
                nodeId: "n-deliv",
                nodePath: "/team/delivery",
                permission: "write",
                sourceType: "role_union",
                sourceNodePath: "/team/delivery",
                sourceRoleNames: ["Developer"],
                inherited: true,
              },
            ],
          }));
        }
        if (url.endsWith(`/teams/${teamId}/pipelines`) && method === "GET") {
          return Promise.resolve(jsonResponse({
            items: [
              {
                id: runAId,
                teamId,
                repoId: repoAId,
                branchName: "feat/alpha-run",
                baseBranch: "main",
                commitSha: "aaa1111",
                status: "failed",
                triggerSource: "manual",
                rawConfigYaml: "",
                stages: [
                  {
                    id: "st-a",
                    runId: runAId,
                    stageKey: "dco_check",
                    label: "DCO Check",
                    position: 0,
                    status: "failed",
                    summary: "Alpha missing signoff",
                    rawLog: "alpha",
                    metadataJson: "{}",
                  },
                ],
                createdAt: "2026-12-04T00:00:00Z",
                updatedAt: "2026-12-04T00:00:00Z",
              },
              {
                id: runBId,
                teamId,
                repoId: repoBId,
                branchName: "feat/beta-run",
                baseBranch: "develop",
                commitSha: "bbb2222",
                status: "passed",
                triggerSource: "manual",
                rawConfigYaml: "",
                stages: [
                  {
                    id: "st-b",
                    runId: runBId,
                    stageKey: "dco_check",
                    label: "DCO Check",
                    position: 0,
                    status: "passed",
                    summary: "Beta OK",
                    rawLog: "beta",
                    metadataJson: "{}",
                  },
                ],
                createdAt: "2026-12-04T00:01:00Z",
                updatedAt: "2026-12-04T00:01:00Z",
              },
            ],
          }));
        }
        if (url.endsWith(`/teams/${teamId}/pipelines/dco/checks`)) {
          return Promise.resolve(jsonResponse({
            items: [
              {
                id: "dco-a",
                teamId,
                runId: runAId,
                repoId: repoAId,
                branchName: "feat/alpha-run",
                baseBranch: "main",
                passed: false,
                totalCommits: 1,
                signedCount: 0,
                unsignedCommits: [
                  {
                    sha: "aaa1111",
                    authorName: "Dev",
                    authorEmail: "dev@hymn.dev",
                    subject: "feat: alpha unsigned",
                  },
                ],
                remediationCommand: "git rebase --signoff main",
                checkedAt: "2026-12-04T00:00:00Z",
              },
            ],
          }));
        }
        if (
          url.endsWith(`/teams/${teamId}/pipelines/dco/check`) &&
          method === "POST"
        ) {
          const payload = await readRequestJson(input, init);
          dcoRequests.push(payload);
          return jsonResponse({
            id: "dco-new",
            teamId,
            runId: payload["runId"],
            repoId: payload["repoId"],
            branchName: payload["headBranch"],
            baseBranch: payload["baseBranch"],
            passed: false,
            totalCommits: 1,
            signedCount: 0,
            unsignedCommits: [
              {
                sha: "aaa1111",
                authorName: "Dev",
                authorEmail: "dev@hymn.dev",
                subject: "feat: alpha unsigned",
              },
            ],
            remediationCommand: "git rebase --signoff main",
            checkedAt: "2026-12-04T00:02:00Z",
          });
        }
        if (url.endsWith(`/teams/${teamId}/workspaces`) && method === "GET") {
          return jsonResponse({
            items: [existingWsRepoA, ...provisionedWorkspaces],
          });
        }
        if (url.endsWith(`/teams/${teamId}/workspaces`) && method === "POST") {
          const payload = await readRequestJson(input, init);
          createdWorkspaces.push(payload);
          const createdWs = {
            id: `50505050-5050-5050-5050-50505050509${String(provisionedWorkspaces.length)}`,
            teamId,
            memberId,
            repoId: payload["repoId"],
            name: payload["name"],
            branchName: payload["branchName"],
            status: "running",
            cpuMillicores: 2000,
            memoryMb: 2048,
            idleTimeoutMinutes: 30,
            createdAt: "2026-12-04T00:00:00Z",
            updatedAt: "2026-12-04T00:00:00Z",
          };
          provisionedWorkspaces.push(createdWs);
          return jsonResponse(
            {
              workspace: createdWs,
              sleptWorkspaceIds: [],
            },
            201,
          );
        }
        if (url.endsWith(`/teams/${teamId}/qa/previews`)) {
          return Promise.resolve(jsonResponse({
            items: [
              {
                candidateId: "60606060-6060-6060-6060-606060606061",
                topicId: "70707070-7070-7070-7070-707070707071",
                topicTitle: "Repo B Candidate",
                repoId: repoBId,
                label: "Repo B Fix",
                branchName: "fix/shared-branch",
                status: "active",
                previewUrl: "https://repob.preview.hymn.test",
                previewRouteSlug: "repob-fix",
                screenshotUrl: "data:image/png;base64,iVBORw0KGgo=",
                commitSha: "bbb9999",
                openBugCount: 0,
              },
            ],
          }));
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    render(<App />);

    // 1. Fail-closed Tree ACL clipping hides Desk & Arena when omitted even though /team is read.
    await screen.findByRole("button", { name: "Access & Resource Map" });
    await waitFor(() => {
      expect(screen.queryByRole("button", { name: "My Desk" })).toBeNull();
      expect(screen.queryByRole("button", { name: "Branch Arena" })).toBeNull();
    });

    // 2. Pipelines DCO check binds authoritatively to runA (feat/alpha-run + repoAId) and isolates remediation when switching to runB.
    fireEvent.click(screen.getByRole("button", { name: "Pipelines & Checks" }));
    await screen.findByText("Alpha missing signoff");
    const runDcoBtn = await screen.findByRole("button", {
      name: "Run DCO Check",
    });
    fireEvent.click(runDcoBtn);
    await waitFor(() => {
      expect(dcoRequests.length).toBe(1);
    });
    expect(dcoRequests[0]).toMatchObject({
      runId: runAId,
      headBranch: "feat/alpha-run",
      baseBranch: "main",
      repoId: repoAId,
    });
    expect(screen.queryByLabelText("DCO sign-off remediation")).not.toBeNull();

    fireEvent.change(screen.getByLabelText("Select pipeline run"), {
      target: { value: runBId },
    });
    await waitFor(() => {
      expect(screen.queryByLabelText("DCO sign-off remediation")).toBeNull();
    });

    cleanup();

    // 3. MyDeskView QA dual desk scopes workspace reuse by (branch, repoId) and sends repoId on create.
    const qc = new QueryClient({
      defaultOptions: {
        queries: { retry: false },
        mutations: { retry: false },
      },
    });
    render(
      <QueryClientProvider client={qc}>
        <MyDeskView
          team={team}
          selectedWorkspaceId={existingWsRepoA.id}
          onSelectWorkspace={() => {}}
          onOpenTasks={() => {}}
          onOpenReportBug={() => {}}
        />
      </QueryClientProvider>,
    );
    fireEvent.click(await screen.findByRole("tab", { name: /QA Previews/i }));
    const launchQaBtn = await screen.findByRole("button", {
      name: "Launch QA Desk",
    });
    fireEvent.click(launchQaBtn);
    await waitFor(() => {
      expect(createdWorkspaces.length).toBe(1);
    });
    expect(createdWorkspaces[0]).toMatchObject({
      branchName: "fix/shared-branch",
      repoId: repoBId,
    });

    cleanup();

    // 4. BugCaptureModal renders 640x360 canvas, Upload/Capture controls, and clears annotations without dropping background.
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockImplementation(
      () =>
        ({
          fillStyle: "",
          strokeStyle: "",
          lineWidth: 1,
          font: "",
          fillRect: vi.fn(),
          strokeRect: vi.fn(),
          fillText: vi.fn(),
          beginPath: vi.fn(),
          moveTo: vi.fn(),
          lineTo: vi.fn(),
          stroke: vi.fn(),
          drawImage: vi.fn(),
        }) as unknown as CanvasRenderingContext2D,
    );
    render(
      <QueryClientProvider client={qc}>
        <BugCaptureModal
          open={true}
          teamId={teamId}
          initialContext={{
            previewUrl: "https://repob.preview.hymn.test",
            screenshotUrl: "data:image/png;base64,iVBORw0KGgo=",
            branchName: "fix/shared-branch",
          }}
          onClose={() => {}}
        />
      </QueryClientProvider>,
    );
    const canvas = screen.getByLabelText("Bug annotation canvas");
    expect(canvas.getAttribute("width")).toBe("640");
    expect(canvas.getAttribute("height")).toBe("360");
    expect(screen.getByRole("button", { name: "Upload Image" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Capture Screen" })).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "text" }));
    fireEvent.mouseDown(canvas, { clientX: 40, clientY: 50 });
    expect(screen.getByText("1 annotation(s)")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Clear" }));
    expect(screen.getByText("0 annotation(s)")).toBeTruthy();
  });

  it("submits imageTag for container rolling_update in ResourceProxyDrawer", async () => {
    const teamId = "11111111-1111-1111-1111-111111111111";
    const resId = "22222222-2222-2222-2222-222222222222";
    const containerRequests: Array<Record<string, unknown>> = [];

    const team: Team = {
      id: teamId,
      name: "Container Ops",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      currentMemberId: "33333333-3333-3333-3333-333333333333",
      currentMemberIsOwner: true,
      enabledCapabilities: ["team_space_core", "container_action_proxy"],
      createdAt: "2026-12-04T00:00:00Z",
    };

    const resource: ManagedResource = {
      id: resId,
      teamId,
      permissionNodeId: "44444444-4444-4444-4444-444444444444",
      permissionNodePath: "/team/resources/staging",
      kind: "container",
      name: "Staging Docker",
      targetHost: "http://docker-proxy:2375",
      targetPort: 2375,
      targetDatabase: "",
      targetUser: "",
      baseUrl: "",
      hostKeyFingerprint: "",
      hasSecret: false,
      policy: { allowedContainers: ["web-staging"] },
      createdAt: "2026-12-04T00:00:00Z",
      updatedAt: "2026-12-04T00:00:00Z",
    };

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = (
          init?.method ??
          (typeof input !== "string" && !(input instanceof URL)
            ? input.method
            : "GET")
        ).toUpperCase();
        if (url.endsWith(`/resources/${resId}/container/action`) && method === "POST") {
          const payload = await readRequestJson(input, init);
          containerRequests.push(payload);
          return jsonResponse({
            resourceId: resId,
            containerName: readStringField(payload, "containerName"),
            action: "rolling_update",
            status: "ok",
            output: "updated",
            durationMs: 12,
          });
        }
        return jsonResponse({ items: [] });
      }),
    );

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    render(
      <QueryClientProvider client={qc}>
        <ResourceProxyDrawer
          open={true}
          team={team}
          resource={resource}
          canManage={true}
          onClose={() => {}}
        />
      </QueryClientProvider>,
    );

    fireEvent.change(screen.getByLabelText("Action"), {
      target: { value: "rolling_update" },
    });
    const imageTagInput = screen.getByLabelText("Image Tag");
    const runBtn = screen.getByRole("button", { name: "Run action" });
    expect((runBtn as HTMLButtonElement).disabled).toBe(true);

    fireEvent.change(imageTagInput, {
      target: { value: "ghcr.io/hymn/app:v0.2.1" },
    });
    expect((runBtn as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(runBtn);

    await waitFor(() => {
      expect(containerRequests.length).toBe(1);
    });
    expect(containerRequests[0]).toEqual({
      containerName: "web-staging",
      action: "rolling_update",
      imageTag: "ghcr.io/hymn/app:v0.2.1",
    });
  });

  it("hides Create task in CommandPalette when /team/code is denied, resets SettingsDrawer on team switch, and invalidates team-model-budget on save", async () => {
    const teamAId = "a1111111-1111-1111-1111-111111111111";
    const teamBId = "b2222222-2222-2222-2222-222222222222";
    const teamCId = "c2222222-2222-2222-2222-222222222223";
    const memberAId = "a3333333-3333-3333-3333-333333333333";
    const memberBId = "b4444444-4444-4444-4444-444444444444";
    const memberCId = "c4444444-4444-4444-4444-444444444445";

    const caps: CapabilityKey[] = [
      "team_space_core",
      "simple_task_board",
      "my_desk_cli",
      "branch_arena_core",
      "model_auth_core",
      "local_llm",
      "tree_acl",
      "access_resource_map",
    ];

    const teamA: Team = {
      id: teamAId,
      name: "Team Alpha",
      gitProvider: "github",
      modelAuthMode: "litellm_gateway",
      byosAccountSharing: "strict_personal",
      aclMode: "tree_acl",
      currentMemberId: memberAId,
      currentMemberIsOwner: false,
      enabledCapabilities: caps,
      createdAt: "2026-12-04T00:00:00Z",
    };

    const teamB: Team = {
      id: teamBId,
      name: "Team Beta",
      gitProvider: "github",
      modelAuthMode: "litellm_gateway",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      currentMemberId: memberBId,
      currentMemberIsOwner: true,
      enabledCapabilities: caps,
      createdAt: "2026-12-04T00:00:00Z",
    };

    const teamC: Team = {
      id: teamCId,
      name: "Team Gamma",
      gitProvider: "github",
      modelAuthMode: "litellm_gateway",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      currentMemberId: memberCId,
      currentMemberIsOwner: true,
      enabledCapabilities: caps,
      createdAt: "2026-12-04T00:00:00Z",
    };

    let teamBBudgetFetches = 0;

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = (
          init?.method ??
          (typeof input !== "string" && !(input instanceof URL)
            ? input.method
            : "GET")
        ).toUpperCase();

        if (url.endsWith("/api/v1/auth/me")) {
          return jsonResponse({
            user: {
              id: "99999999-9999-9999-9999-999999999991",
              email: "dev@hymn.dev",
              displayName: "Dev",
              createdAt: "2026-12-04T00:00:00Z",
            },
            teams: [teamA, teamB, teamC],
          });
        }
        if (url.endsWith("/api/v1/capabilities")) {
          return jsonResponse({
            items: caps.map((key) => ({
              key,
              featureId: "F0.0",
              release: "v0.2",
              defaultEnabled: true,
              shipped: true,
            })),
          });
        }
        if (url.includes(`/teams/${teamAId}/acl/effective`)) {
          return jsonResponse({
            aclMode: "tree_acl",
            memberId: memberAId,
            items: [
              {
                nodeId: "n-root",
                nodePath: "/team",
                permission: "read",
                sourceType: "role_union",
                sourceNodePath: "/team",
                sourceRoleNames: ["Viewer"],
                inherited: false,
              },
              {
                nodeId: "n-ws",
                nodePath: "/team/workspaces",
                permission: "write",
                sourceType: "role_union",
                sourceNodePath: "/team/workspaces",
                sourceRoleNames: ["Viewer"],
                inherited: false,
              },
            ],
          });
        }
        if (url.endsWith("/model-auth") && method === "GET") {
          return jsonResponse({
            modelAuthMode: "litellm_gateway",
            byosAccountSharing: "strict_personal",
            gatewayBaseUrl: "http://litellm:4000",
            defaultModel: "claude-sonnet",
            rpmLimit: 60,
            monthlyBudgetCents: 10000,
            workspacePolicy: {
              credentialMountPolicy: "gateway_virtual_key_only",
              upstreamSecretsInWorkspace: false,
            },
          });
        }
        if (url.endsWith(`/teams/${teamBId}/model-auth`) && method === "PATCH") {
          const payload = await readRequestJson(input, init);
          return jsonResponse({
            modelAuthMode: "litellm_gateway",
            byosAccountSharing: "strict_personal",
            gatewayBaseUrl: readStringField(payload, "gatewayBaseUrl"),
            defaultModel: readStringField(payload, "defaultModel"),
            rpmLimit: Number(payload["rpmLimit"] ?? 0),
            monthlyBudgetCents: Number(payload["monthlyBudgetCents"] ?? 0),
            workspacePolicy: {
              credentialMountPolicy: "gateway_virtual_key_only",
              upstreamSecretsInWorkspace: false,
            },
          });
        }
        if (url.endsWith(`/teams/${teamBId}/model-auth/budget`)) {
          teamBBudgetFetches += 1;
          return jsonResponse({
            usedCents: 5000,
            limitCents: 25000,
            percentUsed: 20,
            currentRpm: 2,
            rpmLimit: 120,
            status: "ok",
          });
        }
        if (url.endsWith("/model-auth/budget")) {
          return jsonResponse({
            usedCents: 1000,
            limitCents: 10000,
            percentUsed: 10,
            currentRpm: 1,
            rpmLimit: 60,
            status: "ok",
          });
        }
        return jsonResponse({ items: [] });
      }),
    );

    render(<App />);

    // Wait for Team Alpha ACL to resolve (My Desk visible, Branch Arena hidden).
    await screen.findByRole("button", { name: "My Desk" });
    await waitFor(() => {
      expect(screen.queryByRole("button", { name: "Branch Arena" })).toBeNull();
    });

    // Open Command Palette -> "Create task" must be hidden because /team/code is denied.
    fireEvent.keyDown(window, { key: "k", ctrlKey: true });
    await screen.findByRole("dialog", { name: "Command palette" });
    expect(screen.queryByRole("button", { name: /Create task/i })).toBeNull();

    // Switch to Team Beta via Command Palette.
    fireEvent.click(screen.getByRole("button", { name: /Switch team: Team Beta/i }));
    await screen.findByRole("button", { name: "Branch Arena" });

    // Open Settings -> Model Gateway on Team Beta, type a Local LLM API key draft.
    fireEvent.click(
      screen.getByRole("button", { name: "Capability Blocks Settings" }),
    );
    fireEvent.click(await screen.findByRole("button", { name: "Model Gateway" }));

    const llmApiKeyInput = await screen.findByLabelText("Local LLM API key");
    fireEvent.change(llmApiKeyInput, {
      target: { value: "team-b-secret-draft" },
    });
    expect((llmApiKeyInput as HTMLInputElement).value).toBe("team-b-secret-draft");

    // Save Model Gateway policy -> must invalidate ["team-model-budget", teamBId].
    const fetchesBeforeSave = teamBBudgetFetches;
    fireEvent.click(screen.getByRole("button", { name: "Save policy" }));
    await waitFor(() => {
      expect(teamBBudgetFetches).toBeGreaterThan(fetchesBeforeSave);
    });

    // Close Settings, switch to Team Gamma via Command Palette, reopen Settings -> Local LLM API key draft must be reset.
    fireEvent.click(
      screen.getByRole("button", { name: "Close settings drawer" }),
    );
    fireEvent.keyDown(window, { key: "k", ctrlKey: true });
    fireEvent.click(
      await screen.findByRole("button", { name: /Switch team: Team Gamma/i }),
    );
    fireEvent.click(
      screen.getByRole("button", { name: "Capability Blocks Settings" }),
    );
    fireEvent.click(await screen.findByRole("button", { name: "Model Gateway" }));
    const gammaApiKeyInput = await screen.findByLabelText("Local LLM API key");
    expect((gammaApiKeyInput as HTMLInputElement).value).toBe("");
  });

  it("clears visible IDE bridge token on revoke and submits parsed capture JSON on snapshot freeze in MyDeskView", async () => {
    const teamId = "c1111111-1111-1111-1111-111111111111";
    const memberId = "c2222222-2222-2222-2222-222222222222";
    const wsId = "c3333333-3333-3333-3333-333333333333";
    const sessionId = "c4444444-4444-4444-4444-444444444444";

    const team: Team = {
      id: teamId,
      name: "Desk Hardening",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      currentMemberId: memberId,
      currentMemberIsOwner: true,
      enabledCapabilities: [
        "team_space_core",
        "my_desk_cli",
        "workspace_snapshot_handoff",
        "local_ide_bridge",
      ],
      createdAt: "2026-12-04T00:00:00Z",
    };

    const snapshotPayloads: Array<Record<string, unknown>> = [];
    const ideCreatePayloads: Array<Record<string, unknown>> = [];
    let sessionRevoked = false;

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = (
          init?.method ??
          (typeof input !== "string" && !(input instanceof URL)
            ? input.method
            : "GET")
        ).toUpperCase();

        if (url.endsWith(`/teams/${teamId}/workspaces`) && method === "GET") {
          return jsonResponse({
            items: [
              {
                id: wsId,
                teamId,
                memberId,
                name: "dev-desk",
                branchName: "feat/handoff",
                status: "running",
                cpuMillicores: 2000,
                memoryMb: 2048,
                idleTimeoutMinutes: 30,
                createdAt: "2026-12-04T00:00:00Z",
                updatedAt: "2026-12-04T00:00:00Z",
              },
            ],
          });
        }
        if (url.endsWith(`/workspaces/${wsId}/ide-bridge`) && method === "GET") {
          return jsonResponse({
            items: [
              {
                id: sessionId,
                teamId,
                workspaceId: wsId,
                memberId,
                clientKind: "vscode",
                expiresAt: "2026-12-05T02:00:00Z",
                revoked: sessionRevoked,
                createdAt: "2026-12-05T00:00:00Z",
              },
            ],
          });
        }
        if (url.endsWith(`/workspaces/${wsId}/ide-bridge`) && method === "POST") {
          const payload = await readRequestJson(input, init);
          ideCreatePayloads.push(payload);
          return jsonResponse(
            {
              session: {
                id: sessionId,
                teamId,
                workspaceId: wsId,
                memberId,
                clientKind: "vscode",
                expiresAt: "2026-12-05T02:00:00Z",
                revoked: false,
                createdAt: "2026-12-05T00:00:00Z",
              },
              sshCommand: "ssh -o ProxyCommand='hymn-tunnel SECRET_BRIDGE_TOKEN' coder@hymn-ws",
              vscodeUri: "vscode://vscode-remote/ssh-remote+hymn-ws/home/coder/workspace",
              cursorUri: "cursor://vscode-remote/ssh-remote+hymn-ws/home/coder/workspace",
              jetbrainsUri: "jetbrains-gateway://connect#type=ssh&host=hymn-ws",
              expiresAt: "2026-12-05T02:00:00Z",
              zeroSecretVerified: true,
              mountedSecretPaths: [],
            },
            201,
          );
        }
        if (
          url.endsWith(`/workspaces/${wsId}/ide-bridge/${sessionId}`) &&
          method === "DELETE"
        ) {
          sessionRevoked = true;
          return jsonResponse({
            id: sessionId,
            teamId,
            workspaceId: wsId,
            memberId,
            clientKind: "vscode",
            expiresAt: "2026-12-05T02:00:00Z",
            revoked: true,
            createdAt: "2026-12-05T00:00:00Z",
          });
        }
        if (url.endsWith(`/teams/${teamId}/snapshots`) && method === "POST") {
          const payload = await readRequestJson(input, init);
          snapshotPayloads.push(payload);
          return jsonResponse(
            {
              id: "c5555555-5555-5555-5555-555555555555",
              teamId,
              creatorMemberId: memberId,
              branchName: "feat/handoff",
              commitSha: readStringField(payload, "commitSha"),
              handoffNote: readStringField(payload, "handoffNote"),
              dirtyDiffSummary: readStringField(payload, "dirtyDiffSummary"),
              untrackedFiles: [],
              cachePaths: [],
              strippedSecretPaths: [],
              sizeBytes: Number(payload["sizeBytes"] ?? 0),
              status: "ready",
              createdAt: "2026-12-05T00:00:00Z",
            },
            201,
          );
        }
        return jsonResponse({ items: [] });
      }),
    );

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    render(
      <QueryClientProvider client={qc}>
        <MyDeskView
          team={team}
          selectedWorkspaceId={wsId}
          onSelectWorkspace={() => {}}
          onOpenTasks={() => {}}
        />
      </QueryClientProvider>,
    );

    // 1. Generate IDE bridge session with SSH publicKey, verify POST payload & SSH command shown, revoke -> verify SSH command disappears.
    const testPubKey =
      "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAITestPublicKeyMaterial0000000000000000000 dev@laptop";
    fireEvent.click(await screen.findByRole("button", { name: /IDE \/ SSH/i }));
    const pubKeyInput = await screen.findByLabelText(/SSH Public Key/i);
    fireEvent.change(pubKeyInput, { target: { value: testPubKey } });
    fireEvent.click(
      await screen.findByRole("button", { name: "Generate Bridge Session" }),
    );
    await screen.findByText(/SECRET_BRIDGE_TOKEN/);
    expect(ideCreatePayloads.length).toBe(1);
    expect(ideCreatePayloads[0]).toMatchObject({
      clientKind: "vscode",
      ttlMinutes: 120,
      publicKey: testPubKey,
    });

    fireEvent.click(await screen.findByRole("button", { name: "Revoke" }));
    await waitFor(() => {
      expect(screen.queryByText(/SECRET_BRIDGE_TOKEN/)).toBeNull();
    });
    fireEvent.click(screen.getByRole("button", { name: "Close IDE bridge modal" }));

    // 2. Open Freeze Snapshot modal, paste hymn-snapshot-capture JSON with multi-byte UTF-8 text, load, and submit.
    fireEvent.click(screen.getByRole("button", { name: /Snapshot \/ Handoff/i }));
    const captureInput = await screen.findByLabelText(
      /Paste hymn-snapshot-capture JSON/i,
    );
    const diffText = "diff --git a/app.go b/app.go";
    const fileText = "handoff 中文";
    fireEvent.change(captureInput, {
      target: {
        value: JSON.stringify({
          commitSha: "deadbeef1234",
          dirtyDiffSummary: diffText,
          untrackedFiles: ["notes.md"],
          untrackedFileContents: { "notes.md": fileText },
          t3State: { lastPrompt: "continue" },
        }),
      },
    });
    fireEvent.click(screen.getByRole("button", { name: "Load Capture JSON" }));
    expect(screen.getByText(/Loaded capture \(1 file content\(s\)\)/)).toBeTruthy();

    fireEvent.submit(captureInput.closest("form") as HTMLFormElement);
    await waitFor(() => {
      expect(snapshotPayloads.length).toBe(1);
    });
    const expectedUtf8Bytes =
      new TextEncoder().encode(diffText).length +
      new TextEncoder().encode(fileText).length;
    expect(snapshotPayloads[0]).toMatchObject({
      commitSha: "deadbeef1234",
      dirtyDiffSummary: diffText,
      untrackedFiles: ["notes.md"],
      untrackedFileContents: { "notes.md": fileText },
      t3State: { lastPrompt: "continue" },
      sizeBytes: expectedUtf8Bytes,
    });
  });

  it("toggles between Desktop Recording and Screenshots slider in BranchArenaView and does not reload Image on BugCaptureModal annotations", async () => {
    const teamId = "d1111111-1111-1111-1111-111111111111";
    const topicId = "d2222222-2222-2222-2222-222222222222";
    const candId = "d3333333-3333-3333-3333-333333333333";

    const team: Team = {
      id: teamId,
      name: "Desktop Arena",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      currentMemberId: "d4444444-4444-4444-4444-444444444444",
      currentMemberIsOwner: true,
      enabledCapabilities: [
        "team_space_core",
        "branch_arena_core",
        "preview_artifacts",
      ],
      createdAt: "2026-12-04T00:00:00Z",
    };

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = requestUrl(input);
        if (url.endsWith(`/teams/${teamId}/arena/topics`)) {
          return Promise.resolve(jsonResponse({
            items: [
              {
                id: topicId,
                teamId,
                repoId: "d5555555-5555-5555-5555-555555555555",
                title: "Desktop Shell",
                description: "",
                baseBranch: "main",
                baseCommitSha: "abc1234",
                status: "open",
                candidateCount: 1,
                createdAt: "2026-12-04T00:00:00Z",
                updatedAt: "2026-12-04T00:00:00Z",
              },
            ],
          }));
        }
        if (url.endsWith(`/teams/${teamId}/arena/topics/${topicId}`)) {
          return Promise.resolve(jsonResponse({
            topic: {
              id: topicId,
              teamId,
              repoId: "d5555555-5555-5555-5555-555555555555",
              title: "Desktop Shell",
              description: "",
              baseBranch: "main",
              baseCommitSha: "abc1234",
              status: "open",
              candidateCount: 1,
              createdAt: "2026-12-04T00:00:00Z",
              updatedAt: "2026-12-04T00:00:00Z",
            },
            candidates: [
              {
                id: candId,
                teamId,
                topicId,
                memberId: "d4444444-4444-4444-4444-444444444444",
                memberDisplayName: "Dev",
                branchName: "feat/desktop",
                label: "Desktop App",
                previewContainerId: "",
                previewRouteSlug: "desktop-app",
                canonicalPreviewHost: "desktop-app.preview.hymn.test",
                status: "active",
                cleanupStatus: "none",
                cleanupError: "",
                voteCount: 0,
                callerVoted: false,
                artifacts: [
                  {
                    id: "d6666666-6666-6666-6666-666666666666",
                    candidateId: candId,
                    artifactType: "desktop",
                    status: "ready",
                    platform: "macos-arm64",
                    commitSha: "abc1234",
                    previewUrl: "",
                    screenshotUrl: "",
                    screenshots: [
                      "https://cdn.hymn.test/shot-1.png",
                      "https://cdn.hymn.test/shot-2.png",
                    ],
                    pixelDiffHeatmapUrl: "",
                    recordingUrl: "https://cdn.hymn.test/demo.mp4",
                    installBinaryUrl: "",
                    openapiDiffJson: "{}",
                    perfMetricsJson: "{}",
                    sampleResponseJson: "{}",
                    createdAt: "2026-12-04T00:00:00Z",
                  },
                ],
                createdAt: "2026-12-04T00:00:00Z",
                updatedAt: "2026-12-04T00:00:00Z",
              },
            ],
            pins: [],
          }));
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    render(
      <QueryClientProvider client={qc}>
        <BranchArenaView team={team} onOpenDeskForWorkspace={() => {}} />
      </QueryClientProvider>,
    );

    // Defaults to Recording; screenshot slider is hidden until Screenshots mode is selected.
    await screen.findByText("Desktop Recording");
    expect(
      screen.queryByLabelText("Desktop screenshot slider for Desktop App"),
    ).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Screenshots" }));
    const img1 = await screen.findByAltText("Desktop App desktop screenshot 1");
    expect(img1.getAttribute("src")).toBe("https://cdn.hymn.test/shot-1.png");
    const slider = screen.getByLabelText(
      "Desktop screenshot slider for Desktop App",
    );
    fireEvent.change(slider, { target: { value: "1" } });
    const img2 = await screen.findByAltText("Desktop App desktop screenshot 2");
    expect(img2.getAttribute("src")).toBe("https://cdn.hymn.test/shot-2.png");

    cleanup();

    // Verify BugCaptureModal loads Image only once across multiple annotations.
    let imageConstructCount = 0;
    class TrackingImage {
      crossOrigin = "";
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      private _src = "";
      constructor() {
        imageConstructCount += 1;
      }
      set src(value: string) {
        this._src = value;
        if (this.onload !== null) {
          this.onload();
        }
      }
      get src(): string {
        return this._src;
      }
    }
    vi.stubGlobal("Image", TrackingImage);
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockImplementation(
      () =>
        ({
          fillStyle: "",
          strokeStyle: "",
          lineWidth: 1,
          font: "",
          fillRect: vi.fn(),
          strokeRect: vi.fn(),
          fillText: vi.fn(),
          beginPath: vi.fn(),
          moveTo: vi.fn(),
          lineTo: vi.fn(),
          stroke: vi.fn(),
          drawImage: vi.fn(),
        }) as unknown as CanvasRenderingContext2D,
    );

    render(
      <QueryClientProvider client={qc}>
        <BugCaptureModal
          open={true}
          teamId={teamId}
          initialContext={{
            previewUrl: "https://desktop-app.preview.hymn.test",
            screenshotUrl: "data:image/png;base64,iVBORw0KGgo=",
            branchName: "feat/desktop",
          }}
          onClose={() => {}}
        />
      </QueryClientProvider>,
    );

    expect(imageConstructCount).toBe(1);
    const canvas = screen.getByLabelText("Bug annotation canvas");
    fireEvent.click(screen.getByRole("button", { name: "text" }));
    fireEvent.mouseDown(canvas, { clientX: 20, clientY: 20 });
    fireEvent.mouseDown(canvas, { clientX: 60, clientY: 80 });
    expect(screen.getByText("2 annotation(s)")).toBeTruthy();
    expect(imageConstructCount).toBe(1);
  });

  it("never locks Team Owner out of tree_acl views when /acl/effective returns 503", async () => {
    const ownerTeamId = "e1111111-1111-1111-1111-111111111111";
    const ownerMemberId = "e2222222-2222-2222-2222-222222222222";

    const ownerTeam: Team = {
      id: ownerTeamId,
      name: "Owner Resilient Team",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "tree_acl",
      currentMemberId: ownerMemberId,
      currentMemberIsOwner: true,
      enabledCapabilities: [
        "team_space_core",
        "my_desk_cli",
        "branch_arena_core",
        "simple_task_board",
        "tree_acl",
        "access_resource_map",
        "pipeline_track",
      ],
      createdAt: "2026-12-04T00:00:00Z",
    };

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = requestUrl(input);
        if (url.endsWith("/api/v1/healthz")) {
          return Promise.resolve(
            jsonResponse({ status: "ok", db: "ok", version: "0.2.0" }),
          );
        }
        if (url.endsWith("/api/v1/auth/config")) {
          return Promise.resolve(
            jsonResponse({
              registrationMode: "open",
              bootstrapRequired: false,
              dbAvailable: true,
            }),
          );
        }
        if (url.endsWith("/api/v1/capabilities")) {
          return Promise.resolve(jsonResponse({ items: [] }));
        }
        if (url.endsWith("/api/v1/auth/me")) {
          return Promise.resolve(
            jsonResponse({
              user: {
                id: "e0000000-0000-0000-0000-000000000001",
                email: "owner@hymn.dev",
                displayName: "Owner",
                createdAt: "2026-12-04T00:00:00Z",
              },
              teams: [ownerTeam],
            }),
          );
        }
        if (url.includes("/acl/effective")) {
          return Promise.resolve(
            jsonResponse(
              { code: "SOURCE_UNAVAILABLE", message: "acl backend timeout" },
              503,
            ),
          );
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    render(<App />);

    await screen.findByRole("button", { name: "My Desk" });
    expect(screen.getByRole("button", { name: "Branch Arena" })).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "Access & Resource Map" }),
    ).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "Pipelines & Checks" }),
    ).toBeTruthy();
  });

  it("enforces modal exclusivity across feature-local modals (C, Esc, Ctrl+K) and catches rejected clipboard writes", async () => {
    const teamId = "f1111111-1111-1111-1111-111111111111";
    const memberId = "f2222222-2222-2222-2222-222222222222";
    const wsId = "f3333333-3333-3333-3333-333333333333";
    const sessionId = "f4444444-4444-4444-4444-444444444444";

    const team: Team = {
      id: teamId,
      name: "Bombadil Hardened Team",
      gitProvider: "github",
      modelAuthMode: "byos",
      byosAccountSharing: "strict_personal",
      aclMode: "egalitarian",
      currentMemberId: memberId,
      currentMemberIsOwner: true,
      enabledCapabilities: [
        "team_space_core",
        "my_desk_cli",
        "simple_task_board",
        "branch_arena_core",
        "workspace_snapshot_handoff",
        "local_ide_bridge",
      ],
      createdAt: "2026-12-05T00:00:00Z",
    };

    const writeTextMock = vi
      .fn()
      .mockRejectedValue(new DOMException("Write permission denied.", "NotAllowedError"));
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText: writeTextMock },
    });

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method =
          init?.method !== undefined
            ? init.method.toUpperCase()
            : input instanceof Request
              ? input.method.toUpperCase()
              : "GET";
        if (url.endsWith("/api/v1/healthz")) {
          return Promise.resolve(
            jsonResponse({ status: "ok", db: "ok", version: "0.2.0" }),
          );
        }
        if (url.endsWith("/api/v1/auth/config")) {
          return Promise.resolve(
            jsonResponse({
              registrationMode: "open",
              bootstrapRequired: false,
              dbAvailable: true,
            }),
          );
        }
        if (url.endsWith("/api/v1/auth/me")) {
          return Promise.resolve(
            jsonResponse({
              user: {
                id: "f0000000-0000-0000-0000-000000000001",
                email: "owner@hymn.dev",
                displayName: "Owner",
                createdAt: "2026-12-05T00:00:00Z",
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
                  id: wsId,
                  teamId,
                  memberId,
                  memberDisplayName: "Owner",
                  name: "desk-main",
                  branchName: "feat/main",
                  status: "running",
                  harnessType: "t3_code",
                  harnessUrl: "",
                  credentialMountPolicy: "per_member_volume",
                  cpuMillicores: 2000,
                  memoryMb: 2048,
                  idleTimeoutMinutes: 30,
                  lastActiveAt: "2026-12-05T00:00:00Z",
                  createdAt: "2026-12-05T00:00:00Z",
                  updatedAt: "2026-12-05T00:00:00Z",
                },
              ],
            }),
          );
        }
        if (
          url.endsWith(
            `/api/v1/teams/${teamId}/workspaces/${wsId}/ide-bridge`,
          ) &&
          method === "POST"
        ) {
          return Promise.resolve(
            jsonResponse(
              {
                session: {
                  id: sessionId,
                  teamId,
                  workspaceId: wsId,
                  memberId,
                  clientKind: "vscode",
                  expiresAt: "2026-12-05T02:00:00Z",
                  revokedAt: null,
                  createdAt: "2026-12-05T00:00:00Z",
                },
                sessionToken: "hymn_ide_testtoken123456",
                sshCommand: "HYMN_IDE_TOKEN=hymn_ide_testtoken123456 ssh coder@hymn-f3333333",
                vscodeUri: "vscode://vscode-remote/ssh-remote+hymn-f3333333/home/coder/workspace",
                cursorUri: "cursor://vscode-remote/ssh-remote+hymn-f3333333/home/coder/workspace",
                jetbrainsUri: "jetbrains-gateway://connect#type=ssh&host=hymn-f3333333",
                expiresAt: "2026-12-05T02:00:00Z",
                zeroSecretVerified: true,
                mountedSecretPaths: [],
              },
              201,
            ),
          );
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    render(<App />);

    // Open My Desk Snapshot / Handoff local modal.
    fireEvent.click(await screen.findByRole("button", { name: "Snapshot / Handoff" }));
    await screen.findByRole("dialog", { name: "Freeze workspace snapshot" });

    // Pressing C must NOT stack Create Task modal on top of feature-local modal.
    fireEvent.keyDown(window, { key: "c" });
    expect(
      document.querySelectorAll('[role="dialog"][aria-modal="true"]').length,
    ).toBe(1);
    expect(screen.queryByRole("dialog", { name: "Create task" })).toBeNull();

    // Opening Command Palette (Ctrl+K) closes feature-local modal cleanly (still <= 1 dialog).
    fireEvent.keyDown(window, { key: "k", ctrlKey: true });
    await screen.findByRole("dialog", { name: "Command palette" });
    expect(
      document.querySelectorAll('[role="dialog"][aria-modal="true"]').length,
    ).toBe(1);
    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => {
      expect(
        document.querySelectorAll('[role="dialog"][aria-modal="true"]').length,
      ).toBe(0);
    });

    // Open IDE / SSH modal, generate session, and click Copy SSH command when clipboard rejects.
    fireEvent.click(screen.getByRole("button", { name: "IDE / SSH" }));
    await screen.findByRole("dialog", { name: "Local IDE Bridge" });
    fireEvent.click(
      screen.getByRole("button", { name: "Generate Bridge Session" }),
    );
    const copyBtn = await screen.findByRole("button", {
      name: "Copy SSH command",
    });
    fireEvent.click(copyBtn);

    await waitFor(() => {
      expect(writeTextMock).toHaveBeenCalledTimes(1);
    });
    // Closing IDE modal with Escape works cleanly too.
    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => {
      expect(
        document.querySelectorAll('[role="dialog"][aria-modal="true"]').length,
      ).toBe(0);
    });
  });
});
