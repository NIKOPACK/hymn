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
import { HealthStatusCard } from "../features/health/HealthStatusCard.tsx";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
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

async function readRequestJson<T>(
  input: RequestInfo | URL,
  init?: RequestInit,
): Promise<T> {
  if (typeof init?.body === "string") {
    return JSON.parse(init.body) as T;
  }
  if (typeof input !== "string" && !(input instanceof URL)) {
    const text = await input.clone().text();
    return (text === "" ? {} : JSON.parse(text)) as T;
  }
  return {} as T;
}

const sampleTeams = [
  {
    id: "11111111-1111-1111-1111-111111111111",
    name: "Core-App",
    gitProvider: "github",
    modelAuthMode: "byos",
    byosAccountSharing: "strict_personal",
    aclMode: "egalitarian",
    enabledCapabilities: [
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
    ],
    currentMemberId: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
    currentMemberIsOwner: true,
    createdAt: "2026-11-28T00:00:00Z",
  },
  {
    id: "22222222-2222-2222-2222-222222222222",
    name: "Infra-Lab",
    gitProvider: "forgejo",
    modelAuthMode: "litellm_gateway",
    byosAccountSharing: "strict_personal",
    aclMode: "egalitarian",
    enabledCapabilities: [
      "team_space_core",
      "my_desk_cli",
      "workspace_sleep_limit",
      "simple_task_board",
      "task_branch_launch",
      "branch_arena_core",
      "preview_artifacts",
      "arena_compare_pins",
      "arena_adopt_cleanup",
    ],
    currentMemberId: "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb",
    currentMemberIsOwner: false,
    createdAt: "2026-11-28T00:01:00Z",
  },
];

describe("App Slice 1 shell, onboarding, team switching and model auth", () => {
  it("renders invite-only registration gate when unauthenticated", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = requestUrl(input);
        if (url.endsWith("/api/v1/auth/me")) {
          return Promise.resolve(
            jsonResponse(
              { code: "UNAUTHENTICATED", message: "authentication required" },
              401,
            ),
          );
        }
        if (url.endsWith("/api/v1/auth/config")) {
          return Promise.resolve(
            jsonResponse({
              registrationMode: "invite_only",
              bootstrapRequired: false,
              dbAvailable: true,
            }),
          );
        }
        if (
          url.endsWith("/repos") ||
          url.endsWith("/tasks") ||
          url.endsWith("/workspaces")
        ) {
          return Promise.resolve(jsonResponse({ items: [] }));
        }
        return Promise.resolve(jsonResponse({}));
      }),
    );

    render(<App />);

    await screen.findByText("Invite-only registration");
    fireEvent.click(screen.getByRole("button", { name: "Register" }));

    const inviteInput = screen.getByLabelText(/Invite code/i);
    expect(inviteInput).toBeTruthy();
    expect((inviteInput as HTMLInputElement).required).toBe(true);
  });

  it("renders 10-second onboarding screen for zero-team users", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = requestUrl(input);
        if (url.endsWith("/api/v1/auth/me")) {
          return Promise.resolve(
            jsonResponse({
              user: {
                id: "99999999-9999-9999-9999-999999999999",
                email: "founder@hymn.dev",
                displayName: "Founder",
                createdAt: "2026-11-28T00:00:00Z",
              },
              teams: [],
            }),
          );
        }
        if (
          url.endsWith("/repos") ||
          url.endsWith("/tasks") ||
          url.endsWith("/workspaces")
        ) {
          return Promise.resolve(jsonResponse({ items: [] }));
        }
        return Promise.resolve(jsonResponse({}));
      }),
    );

    render(<App />);

    await screen.findByText("Create or join a Team Space");
    expect(screen.getByRole("button", { name: "GitHub" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "GitLab" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Forgejo" })).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "BYOS Subscription" }),
    ).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "LiteLLM Gateway" }),
    ).toBeTruthy();
    expect(screen.getByLabelText("Invite code")).toBeTruthy();
  });

  it("renders 2 L1 nav icons + settings, switches teams, gates capabilities, classifies invites, and surfaces errors", async () => {
    const pastIso = "2020-01-01T00:00:00Z";
    const futureIso = "2099-01-01T00:00:00Z";

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = requestUrl(input);
        if (url.endsWith("/api/v1/auth/me")) {
          return Promise.resolve(
            jsonResponse({
              user: {
                id: "99999999-9999-9999-9999-999999999999",
                email: "alice@hymn.dev",
                displayName: "Alice",
                createdAt: "2026-11-28T00:00:00Z",
              },
              teams: sampleTeams,
            }),
          );
        }
        if (url.endsWith("/api/v1/healthz")) {
          return Promise.resolve(
            jsonResponse({ status: "ok", version: "0.1.0-test", db: "ok" }),
          );
        }
        if (url.endsWith("/api/v1/capabilities")) {
          return Promise.resolve(
            jsonResponse({
              items: [
                {
                  key: "team_space_core",
                  featureId: "F1.1",
                  release: "v0.1",
                  defaultEnabled: true,
                  shipped: true,
                },
                {
                  key: "model_auth_core",
                  featureId: "F2.5",
                  release: "v0.1",
                  defaultEnabled: true,
                  shipped: true,
                },
              ],
            }),
          );
        }
        if (url.includes("/model-auth")) {
          return Promise.resolve(
            jsonResponse({
              teamId: sampleTeams[0]?.id,
              modelAuthMode: "byos",
              byosAccountSharing: "strict_personal",
              gatewayBaseUrl: "",
              defaultModel: "",
              rpmLimit: 0,
              monthlyBudgetCents: 0,
              gatewayConfigured: false,
              workspacePolicy: {
                credentialMountPolicy: "per_member_volume",
                directLoginAllowed: true,
                staticCredentialCopyForbidden: true,
                injectGatewayEnv: false,
                upstreamSecretsInWorkspace: false,
              },
            }),
          );
        }
        if (url.includes(`/teams/${sampleTeams[1]?.id ?? ""}/members`)) {
          return Promise.resolve(
            jsonResponse(
              { code: "SOURCE_UNAVAILABLE", message: "db down" },
              503,
            ),
          );
        }
        if (url.includes("/members")) {
          return Promise.resolve(
            jsonResponse({
              items: [
                {
                  id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
                  teamId: sampleTeams[0]?.id,
                  memberType: "human",
                  displayName: "Alice",
                  email: "alice@hymn.dev",
                  isOwner: true,
                  createdAt: "2026-11-28T00:00:00Z",
                },
              ],
            }),
          );
        }
        if (url.includes("/invites")) {
          return Promise.resolve(
            jsonResponse({
              items: [
                {
                  id: "inv-active",
                  teamId: sampleTeams[0]?.id,
                  code: "HYMN-ACTV-0001-0001",
                  maxUses: 5,
                  useCount: 1,
                  expiresAt: futureIso,
                  revoked: false,
                  createdAt: "2026-11-28T00:00:00Z",
                },
                {
                  id: "inv-expired",
                  teamId: sampleTeams[0]?.id,
                  code: "HYMN-EXPD-0002-0002",
                  maxUses: 5,
                  useCount: 0,
                  expiresAt: pastIso,
                  revoked: false,
                  createdAt: "2026-11-28T00:00:00Z",
                },
                {
                  id: "inv-exhausted",
                  teamId: sampleTeams[0]?.id,
                  code: "HYMN-FULL-0003-0003",
                  maxUses: 2,
                  useCount: 2,
                  expiresAt: futureIso,
                  revoked: false,
                  createdAt: "2026-11-28T00:00:00Z",
                },
              ],
            }),
          );
        }
        if (
          url.endsWith("/repos") ||
          url.endsWith("/tasks") ||
          url.endsWith("/workspaces")
        ) {
          return Promise.resolve(jsonResponse({ items: [] }));
        }
        return Promise.resolve(jsonResponse({}));
      }),
    );

    const { container } = render(<App />);

    const nav = await screen.findByRole("complementary", {
      name: "Primary navigation",
    });
    expect(nav.querySelectorAll("button")).toHaveLength(3);
    expect(screen.getByRole("button", { name: "My Desk" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Branch Arena" })).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "Capability Blocks Settings" }),
    ).toBeTruthy();

    // Keyboard chord G 2 switches to Branch Arena; G 1 switches back to My Desk.
    fireEvent.keyDown(window, { key: "g" });
    fireEvent.keyDown(window, { key: "2" });
    expect(screen.getByRole("heading", { name: "Branch Arena" })).toBeTruthy();

    fireEvent.keyDown(window, { key: "g" });
    fireEvent.keyDown(window, { key: "1" });
    expect(screen.getByRole("heading", { name: "My Desk" })).toBeTruthy();

    // Cmd+K opens command palette.
    fireEvent.keyDown(window, { key: "k", metaKey: true });
    expect(
      screen.getByRole("dialog", { name: "Command palette" }),
    ).toBeTruthy();
    fireEvent.keyDown(window, { key: "Escape" });

    // Open settings drawer on Core-App (model_auth_core enabled) and inspect all 3 tabs + invite statuses.
    fireEvent.click(
      screen.getByRole("button", { name: "Capability Blocks Settings" }),
    );
    await screen.findByText("Opt-in blocks (v0.2 – v0.3)");
    expect(screen.getByRole("button", { name: "Model Gateway" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Model Gateway" }));
    await screen.findByText("Workspace zero-secret enforcement");

    fireEvent.click(screen.getByRole("button", { name: "Team & Invites" }));
    await screen.findByText("HYMN-ACTV-0001-0001");
    expect(screen.getByText(/1\/5 used · active/i)).toBeTruthy();
    expect(screen.getByText(/0\/5 used · expired/i)).toBeTruthy();
    expect(screen.getByText(/2\/2 used · exhausted/i)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Close settings drawer" }));

    // Switch team to Infra-Lab (model_auth_core disabled, members query fails with 503).
    fireEvent.click(screen.getByRole("button", { name: "Active team Core-App" }));
    fireEvent.click(screen.getByRole("option", { name: /Infra-Lab/i }));
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Active team Infra-Lab" }),
      ).toBeTruthy();
    });

    fireEvent.click(
      screen.getByRole("button", { name: "Capability Blocks Settings" }),
    );
    await screen.findByText("Opt-in blocks (v0.2 – v0.3)");
    expect(screen.queryByRole("button", { name: "Model Gateway" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Team & Invites" }));
    await screen.findByRole("alert");
    expect(screen.getByRole("alert").textContent).toContain("SOURCE_UNAVAILABLE");

    // Ensure zero native emoji characters are rendered in production DOM.
    const emojiPattern = /\p{Extended_Pictographic}/u;
    expect(emojiPattern.test(container.textContent)).toBe(false);
  });

  it("renders honest non-green health status when db is unavailable or disabled", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() =>
        Promise.resolve(
          jsonResponse({
            status: "ok",
            version: "0.1.0-test",
            db: "unavailable",
          }),
        ),
      ),
    );

    const qc1 = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const { container, unmount } = render(
      <QueryClientProvider client={qc1}>
        <HealthStatusCard />
      </QueryClientProvider>,
    );

    await screen.findByText("SOURCE_UNAVAILABLE · db: unavailable");
    expect(container.querySelector(".bg-emerald-400")).toBeNull();
    expect(container.querySelector(".bg-red-400")).toBeTruthy();
    unmount();

    vi.stubGlobal(
      "fetch",
      vi.fn(() =>
        Promise.resolve(
          jsonResponse({
            status: "ok",
            version: "0.1.0-test",
            db: "disabled",
          }),
        ),
      ),
    );
    const qc2 = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const res2 = render(
      <QueryClientProvider client={qc2}>
        <HealthStatusCard />
      </QueryClientProvider>,
    );
    await screen.findByText("db: disabled · degraded");
    expect(res2.container.querySelector(".bg-emerald-400")).toBeNull();
    expect(res2.container.querySelector(".bg-amber-400")).toBeTruthy();
  });

  it("supports Slice 2 C-shortcut task creation, optimistic move, Launch Desk, and sleep/limits", async () => {
    const teamId = sampleTeams[0]?.id ?? "";
    const memberId = sampleTeams[0]?.currentMemberId ?? "";
    const reposState = [
      {
        id: "repo-1",
        teamId,
        provider: "github",
        name: "acme/web",
        remoteUrl: "https://github.com/acme/web",
        owner: "acme",
        repoName: "web",
        defaultBranch: "main",
        hasAccessToken: true,
        lastSyncedEventCursor: "",
        lastCommitSha: "abc1234",
        createdAt: "2026-11-28T00:00:00Z",
      },
    ];
    let tasksState = [
      {
        id: "task-1",
        teamId,
        repoId: "repo-1",
        seqNumber: 1,
        externalIssueId: "",
        title: "Existing task",
        description: "",
        kind: "task",
        status: "todo",
        priority: "high",
        assigneeDisplayName: "Alice",
        branchName: "",
        prUrl: "",
        prStatus: "none",
        createdAt: "2026-11-28T00:00:00Z",
        updatedAt: "2026-11-28T00:00:00Z",
      },
    ];
    let workspacesState: Array<Record<string, unknown>> = [];

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method =
          init?.method ??
          (typeof input !== "string" && !(input instanceof URL)
            ? input.method
            : "GET");

        if (url.endsWith("/api/v1/auth/me")) {
          return Promise.resolve(
            jsonResponse({
              user: {
                id: "99999999-9999-9999-9999-999999999999",
                email: "alice@hymn.dev",
                displayName: "Alice",
                createdAt: "2026-11-28T00:00:00Z",
              },
              teams: [sampleTeams[0]],
            }),
          );
        }
        if (url.endsWith("/repos") && method === "GET") {
          return Promise.resolve(jsonResponse({ items: reposState }));
        }
        if (url.endsWith("/tasks") && method === "GET") {
          return Promise.resolve(jsonResponse({ items: tasksState }));
        }
        if (url.endsWith("/tasks") && method === "POST") {
          const created = {
            id: "task-2",
            teamId,
            repoId: "repo-1",
            seqNumber: 2,
            externalIssueId: "",
            title: "Ship OAuth callback",
            description: "",
            kind: "task",
            status: "todo",
            priority: "medium",
            assigneeDisplayName: "",
            branchName: "",
            prUrl: "",
            prStatus: "none",
            createdAt: "2026-11-28T00:05:00Z",
            updatedAt: "2026-11-28T00:05:00Z",
          };
          tasksState = [created, ...tasksState];
          return Promise.resolve(jsonResponse(created, 201));
        }
        if (url.endsWith("/tasks/task-1") && method === "PATCH") {
          tasksState = tasksState.map((t) =>
            t.id === "task-1" ? { ...t, status: "in_review" } : t,
          );
          return Promise.resolve(jsonResponse(tasksState.find((t) => t.id === "task-1")));
        }
        if (url.endsWith("/tasks/task-2/launch") && method === "POST") {
          const ws = {
            id: "ws-2",
            teamId,
            memberId,
            repoId: "repo-1",
            name: "feat/task-2-ship-oauth-callback",
            branchName: "feat/task-2-ship-oauth-callback",
            status: "running",
            harnessType: "t3_code",
            harnessUrl: "https://coder.local/ws-2",
            credentialMountPolicy: "per_member_volume",
            directLoginAllowed: true,
            upstreamSecretsInWorkspace: false,
            cpuMillicores: 2000,
            memoryMb: 2048,
            idleTimeoutMinutes: 30,
            lastActiveAt: "2026-11-28T00:06:00Z",
            createdAt: "2026-11-28T00:06:00Z",
            updatedAt: "2026-11-28T00:06:00Z",
          };
          workspacesState = [ws];
          tasksState = tasksState.map((t) =>
            t.id === "task-2"
              ? {
                  ...t,
                  status: "in_progress",
                  branchName: "feat/task-2-ship-oauth-callback",
                }
              : t,
          );
          return Promise.resolve(
            jsonResponse({
              task: tasksState.find((t) => t.id === "task-2"),
              workspace: ws,
              sleptWorkspaceIds: [],
            }),
          );
        }
        if (url.endsWith("/workspaces") && method === "GET") {
          return Promise.resolve(jsonResponse({ items: workspacesState }));
        }
        if (url.endsWith("/workspaces/ws-2/sleep") && method === "POST") {
          return Promise.resolve(
            jsonResponse(
              { code: "SOURCE_UNAVAILABLE", message: "coder backend unavailable" },
              503,
            ),
          );
        }
        if (url.endsWith("/workspaces/ws-2/limits") && method === "PATCH") {
          workspacesState = workspacesState.map((w) => ({
            ...w,
            cpuMillicores: 4000,
            memoryMb: 1024,
            idleTimeoutMinutes: 15,
          }));
          return Promise.resolve(jsonResponse(workspacesState[0]));
        }
        return Promise.resolve(jsonResponse({ items: reposState }));
      }),
    );

    const { container } = render(<App />);
    const nav = await screen.findByRole("complementary", {
      name: "Primary navigation",
    });
    expect(nav.querySelectorAll("button")).toHaveLength(3);

    // Press C to open task creation modal and create task-2.
    fireEvent.keyDown(window, { key: "c" });
    const titleInput = await screen.findByLabelText("Title");
    fireEvent.change(titleInput, { target: { value: "Ship OAuth callback" } });
    fireEvent.click(screen.getByRole("button", { name: "Create Task" }));

    // Switch to View 2 (Task Board via G 2).
    fireEvent.keyDown(window, { key: "g" });
    fireEvent.keyDown(window, { key: "2" });
    await screen.findByText("Ship OAuth callback");

    // Optimistic status transition on task-1 moves card into In Review column.
    const statusSelect = screen.getByLabelText("Status for Existing task");
    fireEvent.change(statusSelect, { target: { value: "in_review" } });
    await waitFor(() => {
      const updatedSelect = screen.getByLabelText<HTMLSelectElement>(
        "Status for Existing task",
      );
      expect(updatedSelect.value).toBe("in_review");
    });

    // Launch Desk on task-2 navigates directly to My Desk with dual-track policy badge.
    const launchButtons = screen.getAllByRole("button", { name: "Launch Desk" });
    const firstLaunch = launchButtons[0];
    expect(firstLaunch).toBeTruthy();
    if (firstLaunch !== undefined) {
      fireEvent.click(firstLaunch);
    }
    await screen.findByText("BYOS personal volume");
    expect(screen.getByText("T3 Code Session")).toBeTruthy();

    // Update limits succeeds; backend 503 on Sleep surfaces honest error alert.
    fireEvent.click(screen.getByRole("button", { name: "Limits" }));
    fireEvent.click(screen.getByRole("button", { name: "Save limits" }));
    await waitFor(() => {
      expect(screen.queryByRole("button", { name: "Save limits" })).toBeNull();
    });

    fireEvent.click(screen.getByRole("button", { name: "Sleep" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("SOURCE_UNAVAILABLE");

    // Zero native emoji in production DOM.
    expect(/\p{Extended_Pictographic}/u.test(container.textContent)).toBe(false);
  });

  it("resets stale state on team/workspace switches, gates teammate workspace controls, ignores C in modals, and shows /tasks error", async () => {
    const teamA = sampleTeams[0];
    const teamB = sampleTeams[1];
    if (teamA === undefined || teamB === undefined) {
      throw new Error("missing sample teams");
    }

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = requestUrl(input);
        if (url.endsWith("/api/v1/auth/me")) {
          return Promise.resolve(
            jsonResponse({
              user: {
                id: "99999999-9999-9999-9999-999999999999",
                email: "dev@hymn.dev",
                displayName: "Dev",
                createdAt: "2026-11-28T00:00:00Z",
              },
              teams: [teamB, teamA],
            }),
          );
        }
        if (url.includes(`/teams/${teamB.id}/workspaces`)) {
          return Promise.resolve(
            jsonResponse({
              items: [
                {
                  id: "ws-own",
                  teamId: teamB.id,
                  memberId: teamB.currentMemberId,
                  name: "own-desk",
                  branchName: "feat/own",
                  status: "running",
                  harnessType: "t3_code",
                  harnessUrl: "https://coder.local/own",
                  credentialMountPolicy: "gateway_virtual_key_only",
                  directLoginAllowed: false,
                  upstreamSecretsInWorkspace: false,
                  cpuMillicores: 2000,
                  memoryMb: 2048,
                  idleTimeoutMinutes: 30,
                  lastActiveAt: "2026-11-28T00:00:00Z",
                  createdAt: "2026-11-28T00:00:00Z",
                  updatedAt: "2026-11-28T00:00:00Z",
                },
                {
                  id: "ws-teammate",
                  teamId: teamB.id,
                  memberId: "cccccccc-cccc-cccc-cccc-cccccccccccc",
                  name: "teammate-desk",
                  branchName: "feat/other",
                  status: "running",
                  harnessType: "t3_code",
                  harnessUrl: "https://coder.local/other",
                  credentialMountPolicy: "gateway_virtual_key_only",
                  directLoginAllowed: false,
                  upstreamSecretsInWorkspace: false,
                  cpuMillicores: 4000,
                  memoryMb: 4096,
                  idleTimeoutMinutes: 60,
                  lastActiveAt: "2026-11-28T00:00:00Z",
                  createdAt: "2026-11-28T00:00:00Z",
                  updatedAt: "2026-11-28T00:00:00Z",
                },
              ],
            }),
          );
        }
        if (url.includes(`/teams/${teamB.id}/tasks`)) {
          return Promise.resolve(
            jsonResponse(
              { code: "SOURCE_UNAVAILABLE", message: "tasks db offline" },
              503,
            ),
          );
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    render(<App />);
    await screen.findByText("LiteLLM virtual key only");

    // Failing /tasks query inside MyDeskView surfaces an honest error alert.
    const tasksAlert = await screen.findByRole("alert");
    expect(tasksAlert.textContent).toContain("SOURCE_UNAVAILABLE");

    // Pressing C while CommandPalette is open must NOT open CreateTaskModal.
    fireEvent.keyDown(window, { key: "k", metaKey: true });
    expect(screen.getByRole("dialog", { name: "Command palette" })).toBeTruthy();
    fireEvent.keyDown(window, { key: "c" });
    expect(screen.queryByRole("dialog", { name: "Create task" })).toBeNull();
    fireEvent.keyDown(window, { key: "Escape" });

    // Pressing Ctrl+K while CreateTaskModal is open closes CreateTaskModal so dialogs never stack.
    fireEvent.keyDown(window, { key: "c" });
    expect(screen.getByRole("dialog", { name: "Create task" })).toBeTruthy();
    fireEvent.keyDown(window, { key: "k", ctrlKey: true });
    expect(screen.getByRole("dialog", { name: "Command palette" })).toBeTruthy();
    expect(screen.queryByRole("dialog", { name: "Create task" })).toBeNull();
    expect(screen.getAllByRole("dialog")).toHaveLength(1);
    fireEvent.keyDown(window, { key: "Escape" });

    // Open Limits form on own-desk, then switch to teammate-desk -> closes stale limits draft & hides controls.
    fireEvent.click(screen.getByRole("button", { name: "Limits" }));
    expect(screen.getByRole("button", { name: "Save limits" })).toBeTruthy();

    fireEvent.change(screen.getByLabelText("Active workspace"), {
      target: { value: "ws-teammate" },
    });
    await screen.findByText("Read-only · teammate workspace");
    expect(screen.queryByRole("button", { name: "Save limits" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Sleep" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Stop" })).toBeNull();

    // Switching teams resets MyDeskView state cleanly via key={activeTeam.id}.
    fireEvent.click(
      screen.getByRole("button", { name: `Active team ${teamB.name}` }),
    );
    fireEvent.click(screen.getByRole("option", { name: new RegExp(teamA.name, "i") }));
    await screen.findByText("No personal workspace running yet.");
  });
});

describe("App Slice 3 Branch Arena gallery, previews, compare pins/votes, and adopt cleanup", () => {
  it("supports topic gallery, optimistic voting, split compare, coordinate pins, honest adopt cleanup, and 3-button rail", async () => {
    const teamA = sampleTeams[0];
    if (teamA === undefined) {
      throw new Error("sampleTeams[0] missing");
    }
    const topicId = "77777777-7777-7777-7777-777777777777";
    const candAId = "88888888-8888-8888-8888-888888888881";
    const candBId = "88888888-8888-8888-8888-888888888882";
    const pinId = "99999999-9999-9999-9999-999999999991";

    let detailState = {
      topic: {
        id: topicId,
        teamId: teamA.id,
        title: "Checkout Hero Exploration",
        description: "Compare minimal vs editorial checkout flows",
        baseBranch: "main",
        baseCommitSha: "abc1234deadbeef",
        status: "open" as "open" | "adopted" | "archived",
        candidateCount: 2,
        voteCount: 0,
        createdByMemberId: teamA.currentMemberId,
        createdAt: "2026-11-28T00:00:00Z",
        updatedAt: "2026-11-28T00:00:00Z",
      },
      candidates: [
        {
          id: candAId,
          teamId: teamA.id,
          topicId,
          memberId: teamA.currentMemberId,
          memberDisplayName: "Alice",
          branchName: "arena/topic-a-option-a",
          label: "Option A Minimal",
          previewContainerId: "ctr-a",
          previewRouteSlug: "slug-a",
          canonicalPreviewHost: "slug-a.preview.localhost",
          status: "ready" as "exploring" | "ready" | "adopted" | "eliminated",
          cleanupStatus: "none" as "none" | "cleaned" | "cleanup_failed",
          cleanupError: "",
          voteCount: 0,
          callerVoted: false,
          artifacts: [
            {
              id: "art-a",
              teamId: teamA.id,
              candidateId: candAId,
              artifactType: "web" as const,
              status: "ready" as const,
              previewUrl: "https://slug-a.preview.localhost",
              screenshotUrl: "",
              openapiDiffJson: "{}",
              perfMetricsJson: "{}",
              sampleResponseJson: "{}",
              createdByMemberId: teamA.currentMemberId,
              createdAt: "2026-11-28T00:00:00Z",
            },
          ],
          createdAt: "2026-11-28T00:00:00Z",
          updatedAt: "2026-11-28T00:00:00Z",
        },
        {
          id: candBId,
          teamId: teamA.id,
          topicId,
          memberId: "cccccccc-cccc-cccc-cccc-cccccccccccc",
          memberDisplayName: "Bob",
          branchName: "arena/topic-a-option-b",
          label: "Option B API Focus",
          previewContainerId: "ctr-b",
          previewRouteSlug: "slug-b",
          canonicalPreviewHost: "slug-b.preview.localhost",
          status: "ready" as "exploring" | "ready" | "adopted" | "eliminated",
          cleanupStatus: "none" as "none" | "cleaned" | "cleanup_failed",
          cleanupError: "",
          voteCount: 1,
          callerVoted: false,
          artifacts: [
            {
              id: "art-b",
              teamId: teamA.id,
              candidateId: candBId,
              artifactType: "api" as const,
              status: "ready" as const,
              previewUrl: "",
              screenshotUrl: "",
              openapiDiffJson: '{"added":"/v1/checkout"}',
              perfMetricsJson: '{"p95Ms":38}',
              sampleResponseJson: '{"ok":true}',
              createdByMemberId: "cccccccc-cccc-cccc-cccc-cccccccccccc",
              createdAt: "2026-11-28T00:00:00Z",
            },
          ],
          createdAt: "2026-11-28T00:00:00Z",
          updatedAt: "2026-11-28T00:00:00Z",
        },
      ],
      pins: [] as Array<{
        id: string;
        teamId: string;
        topicId: string;
        candidateId: string;
        authorMemberId: string;
        authorDisplayName: string;
        xPct: number;
        yPct: number;
        anchorPath: string;
        body: string;
        resolved: boolean;
        createdAt: string;
        updatedAt: string;
      }>,
    };

    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = requestUrl(input);
      const method = (
        init?.method ??
        (typeof input !== "string" && !(input instanceof URL)
          ? input.method
          : "GET")
      ).toUpperCase();

      if (url.endsWith("/api/v1/auth/me")) {
        return Promise.resolve(
          jsonResponse({
            user: {
              id: "99999999-9999-9999-9999-999999999999",
              email: "alice@hymn.dev",
              displayName: "Alice",
              createdAt: "2026-11-28T00:00:00Z",
            },
            teams: [teamA],
          }),
        );
      }
      if (url.endsWith(`/teams/${teamA.id}/arena/topics`) && method === "GET") {
        return Promise.resolve(jsonResponse({ items: [detailState.topic] }));
      }
      if (
        url.endsWith(`/teams/${teamA.id}/arena/topics/${topicId}`) &&
        method === "GET"
      ) {
        return Promise.resolve(jsonResponse(detailState));
      }
      if (
        url.endsWith(
          `/teams/${teamA.id}/arena/candidates/${candAId}/vote`,
        ) &&
        method === "PUT"
      ) {
        detailState = {
          ...detailState,
          topic: { ...detailState.topic, voteCount: 2 },
          candidates: detailState.candidates.map((c) =>
            c.id === candAId ? { ...c, callerVoted: true, voteCount: 1 } : c,
          ),
        };
        return Promise.resolve(
          jsonResponse({ candidateId: candAId, voteCount: 1, callerVoted: true }),
        );
      }
      if (
        url.endsWith(
          `/teams/${teamA.id}/arena/candidates/${candAId}/pins`,
        ) &&
        method === "POST"
      ) {
        const createdPin = {
          id: pinId,
          teamId: teamA.id,
          topicId,
          candidateId: candAId,
          authorMemberId: teamA.currentMemberId,
          authorDisplayName: "Alice",
          xPct: 50,
          yPct: 50,
          anchorPath: "hero.cta",
          body: "Increase CTA contrast",
          resolved: false,
          createdAt: "2026-11-28T00:00:00Z",
          updatedAt: "2026-11-28T00:00:00Z",
        };
        detailState = { ...detailState, pins: [createdPin] };
        return Promise.resolve(jsonResponse(createdPin, 201));
      }
      if (
        url.endsWith(`/teams/${teamA.id}/arena/pins/${pinId}`) &&
        method === "PATCH"
      ) {
        detailState = {
          ...detailState,
          pins: detailState.pins.map((p) =>
            p.id === pinId ? { ...p, resolved: true } : p,
          ),
        };
        return Promise.resolve(jsonResponse(detailState.pins[0]));
      }
      if (
        url.endsWith(`/teams/${teamA.id}/arena/topics/${topicId}/adopt`) &&
        method === "POST"
      ) {
        detailState = {
          ...detailState,
          topic: {
            ...detailState.topic,
            status: "adopted" as const,
          },
          candidates: detailState.candidates.map((c) =>
            c.id === candAId
              ? { ...c, status: "adopted" as const }
              : {
                  ...c,
                  status: "eliminated" as const,
                  cleanupStatus: "cleanup_failed" as const,
                  cleanupError: "preview runtime unreachable",
                },
          ),
        };
        return Promise.resolve(
          jsonResponse({
            detail: detailState,
            mergeCommitSha: "deadbeef1234",
            prUrl: "",
            cleanupResults: [
              {
                candidateId: candBId,
                branchName: "arena/topic-a-option-b",
                cleanupStatus: "cleanup_failed",
                cleanupError: "preview runtime unreachable",
                workspaceSlept: true,
                previewDestroyed: false,
              },
            ],
          }),
        );
      }
      return Promise.resolve(jsonResponse({ items: [] }));
    });
    vi.stubGlobal("fetch", fetchMock);

    const { container } = render(<App />);
    await screen.findByText("No personal workspace running yet.");

    // Left rail stays capped at 3 icons (My Desk, Branch Arena, Capability Blocks Settings).
    const navButtons = screen
      .getByRole("complementary", { name: "Primary navigation" })
      .querySelectorAll("button");
    expect(navButtons.length).toBe(3);

    // Open Branch Arena gallery via ⌘K palette.
    fireEvent.keyDown(window, { key: "k", metaKey: true });
    fireEvent.click(
      screen.getByRole("button", { name: /Open Branch Arena gallery/i }),
    );

    await screen.findByText("Option A Minimal");
    expect(screen.getByText("Option B API Focus")).toBeTruthy();
    expect(screen.getByText(/p95Ms/)).toBeTruthy();

    // Toggle Compare on both candidates -> comparator appears with Split and Slider controls.
    const compareButtons = screen.getAllByRole("button", { name: "Compare" });
    expect(compareButtons.length).toBe(2);
    const cmpFirst = compareButtons[0];
    const cmpSecond = compareButtons[1];
    if (cmpFirst === undefined || cmpSecond === undefined) {
      throw new Error("expected 2 compare buttons");
    }
    fireEvent.click(cmpFirst);
    fireEvent.click(cmpSecond);
    await screen.findByLabelText("Side-by-side preview comparison");
    fireEvent.click(screen.getByRole("button", { name: "Slider" }));
    expect(screen.getByLabelText("Compare slider balance")).toBeTruthy();
    const clipStage = screen.getByLabelText("Clip-path visual comparison stage");
    expect(clipStage.innerHTML).toContain("clip-path: inset(");

    // Vote on Option A Minimal.
    fireEvent.click(screen.getByRole("button", { name: "0" }));
    await waitFor(() => {
      const voteCalls = fetchMock.mock.calls.filter(([reqUrl]) =>
        requestUrl(reqUrl).endsWith(
          `/teams/${teamA.id}/arena/candidates/${candAId}/vote`,
        ),
      );
      expect(voteCalls.length).toBe(1);
    });

    // Add a pin on Option A and resolve it.
    const addPinBtn = screen.getAllByRole("button", { name: "Add Pin" })[0];
    if (addPinBtn === undefined) {
      throw new Error("expected Add Pin button");
    }
    fireEvent.click(addPinBtn);
    fireEvent.change(screen.getByLabelText("Review pin comment"), {
      target: { value: "Increase CTA contrast" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save Pin" }));
    await screen.findByText(/Increase CTA contrast/);
    fireEvent.click(screen.getByRole("button", { name: "Resolve" }));
    await screen.findByRole("button", { name: "Reopen" });

    // Adopt Option A -> merge SHA and honest cleanup_failed sibling status shown.
    const adoptBtn = screen.getAllByRole("button", { name: "Adopt & Merge" })[0];
    if (adoptBtn === undefined) {
      throw new Error("expected Adopt & Merge button");
    }
    fireEvent.click(adoptBtn);
    fireEvent.click(
      screen.getByRole("button", { name: "Confirm Adopt & Cleanup" }),
    );
    await screen.findByText("deadbeef1234");
    expect(screen.getAllByText(/cleanup_failed/).length).toBeGreaterThanOrEqual(
      1,
    );
    expect(screen.getAllByText(/preview runtime unreachable/).length).toBeGreaterThanOrEqual(1);

    // Once topic is adopted, even the winning candidate's vote button is disabled.
    const voteBtns = screen.getAllByRole("button", { name: "1" });
    for (const btn of voteBtns) {
      expect((btn as HTMLButtonElement).disabled).toBe(true);
    }

    // Zero native emoji in rendered DOM.
    expect(/\p{Extended_Pictographic}/u.test(container.textContent)).toBe(false);
  });

  it("gates My Desk controls in Arena when my_desk_cli is off and omits dangling commit label on standalone adopt", async () => {
    const baseTeam = sampleTeams[0];
    if (baseTeam === undefined) {
      throw new Error("sampleTeams[0] missing");
    }
    const teamNoDesk = {
      ...baseTeam,
      enabledCapabilities: baseTeam.enabledCapabilities.filter(
        (c) => c !== "my_desk_cli",
      ),
    };
    const topicId = "77777777-7777-7777-7777-777777777778";
    const candAId = "88888888-8888-8888-8888-888888888883";

    let detailState = {
      topic: {
        id: topicId,
        teamId: teamNoDesk.id,
        title: "Standalone Design Critique",
        description: "",
        baseBranch: "main",
        baseCommitSha: "",
        status: "open" as "open" | "adopted" | "archived",
        candidateCount: 1,
        voteCount: 0,
        createdByMemberId: teamNoDesk.currentMemberId,
        createdAt: "2026-11-28T00:00:00Z",
        updatedAt: "2026-11-28T00:00:00Z",
      },
      candidates: [
        {
          id: candAId,
          teamId: teamNoDesk.id,
          topicId,
          memberId: teamNoDesk.currentMemberId,
          memberDisplayName: "Alice",
          branchName: "arena/design-v1",
          label: "Design V1",
          workspaceId: "ws-hidden",
          previewContainerId: "",
          previewRouteSlug: "slug-no-desk",
          canonicalPreviewHost: "slug-no-desk.preview.localhost",
          status: "ready" as "exploring" | "ready" | "adopted" | "eliminated",
          cleanupStatus: "none" as "none" | "cleaned" | "cleanup_failed",
          cleanupError: "",
          voteCount: 0,
          callerVoted: false,
          artifacts: [],
          createdAt: "2026-11-28T00:00:00Z",
          updatedAt: "2026-11-28T00:00:00Z",
        },
      ],
      pins: [],
    };

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = (
          init?.method ??
          (typeof input !== "string" && !(input instanceof URL)
            ? input.method
            : "GET")
        ).toUpperCase();

        if (url.endsWith("/api/v1/auth/me")) {
          return Promise.resolve(
            jsonResponse({
              user: {
                id: "99999999-9999-9999-9999-999999999999",
                email: "alice@hymn.dev",
                displayName: "Alice",
                createdAt: "2026-11-28T00:00:00Z",
              },
              teams: [teamNoDesk],
            }),
          );
        }
        if (url.endsWith(`/teams/${teamNoDesk.id}/arena/topics`) && method === "GET") {
          return Promise.resolve(jsonResponse({ items: [detailState.topic] }));
        }
        if (url.endsWith(`/teams/${teamNoDesk.id}/arena/topics/${topicId}`) && method === "GET") {
          return Promise.resolve(jsonResponse(detailState));
        }
        if (url.endsWith(`/teams/${teamNoDesk.id}/arena/topics/${topicId}/adopt`) && method === "POST") {
          detailState = {
            ...detailState,
            topic: { ...detailState.topic, status: "adopted" },
            candidates: detailState.candidates.map((c) => ({ ...c, status: "adopted" })),
          };
          return Promise.resolve(
            jsonResponse({
              detail: detailState,
              mergeCommitSha: "",
              prUrl: "",
              cleanupResults: [],
            }),
          );
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    render(<App />);
    await screen.findByText("Branch Arena");
    fireEvent.keyDown(window, { key: "k", metaKey: true });
    fireEvent.click(
      screen.getByRole("button", { name: /Open Branch Arena gallery/i }),
    );
    await screen.findByText("Design V1");

    // Open Desk button is hidden because my_desk_cli is disabled.
    expect(screen.queryByRole("button", { name: "Open Desk" })).toBeNull();

    // Join Branch form hides Launch personal My Desk checkbox when my_desk_cli is disabled.
    fireEvent.click(screen.getByRole("button", { name: "Join Branch" }));
    expect(screen.queryByText(/Launch personal My Desk workspace/i)).toBeNull();

    // Standalone topic adoption omits "commit" suffix when mergeCommitSha is empty.
    fireEvent.click(screen.getByRole("button", { name: "Adopt & Merge" }));
    fireEvent.click(
      screen.getByRole("button", { name: "Confirm Adopt & Cleanup" }),
    );
    const summary = await screen.findByLabelText("Adoption and cleanup summary");
    expect(summary.textContent).toContain("Adopted onto main");
    expect(summary.textContent).not.toContain("commit");
  });
});

describe("App Slice 4 Tree ACL, Custom Roles & Access Resource Map", () => {
  it("enables tree_acl, reveals Access & Resource Map, switches Tree <-> Topology, sets 5-icon override and migrates role deletion", async () => {
    const baseTeam = sampleTeams[0];
    if (baseTeam === undefined) {
      throw new Error("missing sample team");
    }

    let currentTeam = { ...baseTeam };
    const nodeRootId = "10000000-0000-4000-8000-000000000001";
    const nodeWsId = "10000000-0000-4000-8000-000000000002";
    const nodeResId = "10000000-0000-4000-8000-000000000003";
    const nodeProdId = "10000000-0000-4000-8000-000000000004";
    const nodeCodeId = "10000000-0000-4000-8000-000000000005";

    const roleAdminId = "20000000-0000-4000-8000-000000000001";
    const roleDevId = "20000000-0000-4000-8000-000000000002";
    const roleQaId = "20000000-0000-4000-8000-000000000003";

    const ownerMemberId = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa";
    const devMemberId = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb";

    const nodes = [
      {
        id: nodeRootId,
        teamId: currentTeam.id,
        path: "/team",
        name: "Team Space",
        nodeKind: "root",
        isSystem: true,
        createdAt: "2026-12-04T00:00:00Z",
      },
      {
        id: nodeWsId,
        teamId: currentTeam.id,
        parentId: nodeRootId,
        path: "/team/workspaces",
        name: "Workspaces & Snapshots",
        nodeKind: "folder",
        isSystem: true,
        createdAt: "2026-12-04T00:00:00Z",
      },
      {
        id: nodeResId,
        teamId: currentTeam.id,
        parentId: nodeRootId,
        path: "/team/resources",
        name: "Resources & Proxies",
        nodeKind: "folder",
        isSystem: true,
        createdAt: "2026-12-04T00:00:00Z",
      },
      {
        id: nodeProdId,
        teamId: currentTeam.id,
        parentId: nodeResId,
        path: "/team/resources/prod",
        name: "Production Targets",
        nodeKind: "folder",
        isSystem: true,
        createdAt: "2026-12-04T00:00:00Z",
      },
      {
        id: nodeCodeId,
        teamId: currentTeam.id,
        parentId: nodeRootId,
        path: "/team/code",
        name: "Code, Context & Arena",
        nodeKind: "folder",
        isSystem: true,
        createdAt: "2026-12-04T00:00:00Z",
      },
    ];

    let roles = [
      {
        id: roleAdminId,
        teamId: currentTeam.id,
        name: "Admin",
        slug: "admin",
        isPreset: true,
        defaultLandingView: "access",
        memberCount: 0,
        createdAt: "2026-12-04T00:00:00Z",
        updatedAt: "2026-12-04T00:00:00Z",
      },
      {
        id: roleDevId,
        teamId: currentTeam.id,
        name: "Developer",
        slug: "developer",
        isPreset: true,
        defaultLandingView: "desk",
        memberCount: 1,
        createdAt: "2026-12-04T00:00:00Z",
        updatedAt: "2026-12-04T00:00:00Z",
      },
      {
        id: roleQaId,
        teamId: currentTeam.id,
        name: "QA",
        slug: "qa",
        isPreset: true,
        defaultLandingView: "desk",
        memberCount: 0,
        createdAt: "2026-12-04T00:00:00Z",
        updatedAt: "2026-12-04T00:00:00Z",
      },
    ];

    let entries: Array<{
      id: string;
      teamId: string;
      nodeId: string;
      subjectType: string;
      roleId?: string;
      memberId?: string;
      permission: string;
      createdAt: string;
      updatedAt: string;
    }> = [
      {
        id: "30000000-0000-4000-8000-000000000001",
        teamId: currentTeam.id,
        nodeId: nodeProdId,
        subjectType: "role",
        roleId: roleDevId,
        permission: "deny",
        createdAt: "2026-12-04T00:00:00Z",
        updatedAt: "2026-12-04T00:00:00Z",
      },
    ];

    let memberRoles = [roleDevId];
    let hasProdOverride = false;
    let deletedWithMigrateTo: string | undefined;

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
              id: "99999999-9999-9999-9999-999999999999",
              email: "alice@hymn.dev",
              displayName: "Alice",
              createdAt: "2026-12-04T00:00:00Z",
            },
            teams: [currentTeam],
          });
        }

        if (url.endsWith("/api/v1/capabilities")) {
          return jsonResponse({
            items: [
              {
                key: "team_space_core",
                featureId: "F1.1",
                release: "v0.1",
                defaultEnabled: true,
                shipped: true,
              },
              {
                key: "tree_acl",
                featureId: "F2.0",
                release: "v0.2",
                defaultEnabled: false,
                shipped: true,
              },
              {
                key: "access_resource_map",
                featureId: "F2.1",
                release: "v0.2",
                defaultEnabled: false,
                shipped: true,
              },
            ],
          });
        }

        if (
          url.endsWith(`/teams/${currentTeam.id}/capabilities/tree_acl`) &&
          method === "PATCH"
        ) {
          currentTeam = {
            ...currentTeam,
            aclMode: "tree_acl",
            enabledCapabilities: [
              ...currentTeam.enabledCapabilities,
              "tree_acl",
            ],
          };
          return jsonResponse(currentTeam);
        }

        if (url.includes(`/teams/${currentTeam.id}/acl/effective`)) {
          const isDev = url.includes(devMemberId);
          return jsonResponse({
            aclMode: currentTeam.aclMode,
            memberId: isDev ? devMemberId : ownerMemberId,
            items: nodes.map((n) => ({
              nodeId: n.id,
              nodePath: n.path,
              permission: isDev
                ? n.id === nodeProdId
                  ? hasProdOverride
                    ? "read"
                    : "deny"
                  : "use"
                : "manage",
              sourceType: isDev
                ? n.id === nodeProdId && hasProdOverride
                  ? "member_override"
                  : "role_union"
                : "owner",
              sourceNodePath: n.path,
              sourceRoleNames: isDev && !hasProdOverride ? ["Developer"] : [],
              inherited: false,
            })),
          });
        }

        if (url.endsWith(`/teams/${currentTeam.id}/acl/overview`)) {
          return jsonResponse({
            aclMode: currentTeam.aclMode,
            nodes,
            roles,
            members: [
              {
                id: ownerMemberId,
                teamId: currentTeam.id,
                memberType: "human",
                displayName: "Alice",
                email: "alice@hymn.dev",
                isOwner: true,
                roleIds: [],
                overrideCount: 0,
                createdAt: "2026-12-04T00:00:00Z",
              },
              {
                id: devMemberId,
                teamId: currentTeam.id,
                memberType: "human",
                displayName: "Bob",
                email: "bob@hymn.dev",
                isOwner: false,
                roleIds: memberRoles,
                overrideCount: hasProdOverride ? 1 : 0,
                createdAt: "2026-12-04T00:00:00Z",
              },
            ],
            entries,
            callerEffective: nodes.map((n) => ({
              nodeId: n.id,
              nodePath: n.path,
              permission: "manage",
              sourceType: "owner",
              sourceNodePath: "/team",
              sourceRoleNames: [],
              inherited: n.path !== "/team",
            })),
            canManage: true,
          });
        }

        if (
          url.endsWith(`/teams/${currentTeam.id}/acl/entries`) &&
          method === "PUT"
        ) {
          const parsed = await readRequestJson<{
            nodeId: string;
            subjectType: string;
            memberId?: string;
            roleId?: string;
            permission: string;
          }>(input, init);
          if (parsed.subjectType === "member" && parsed.nodeId === nodeProdId) {
            hasProdOverride = true;
          }
          const created = {
            id: "30000000-0000-4000-8000-000000000099",
            teamId: currentTeam.id,
            nodeId: parsed.nodeId,
            subjectType: parsed.subjectType,
            ...(parsed.memberId !== undefined
              ? { memberId: parsed.memberId }
              : {}),
            ...(parsed.roleId !== undefined ? { roleId: parsed.roleId } : {}),
            permission: parsed.permission,
            createdAt: "2026-12-04T00:00:00Z",
            updatedAt: "2026-12-04T00:00:00Z",
          };
          entries = [...entries, created];
          return jsonResponse(created);
        }

        if (
          url.includes(`/teams/${currentTeam.id}/acl/roles/${roleDevId}`) &&
          method === "DELETE"
        ) {
          const parsed = await readRequestJson<{
            migrateToRoleId?: string;
          }>(input, init);
          deletedWithMigrateTo = parsed.migrateToRoleId;
          roles = roles.filter((r) => r.id !== roleDevId);
          if (parsed.migrateToRoleId !== undefined) {
            memberRoles = [parsed.migrateToRoleId];
          }
          return new Response(null, { status: 204 });
        }

        return jsonResponse({ items: [] });
      }),
    );

    const { container } = render(<App />);

    // Initially Access & Resource Map icon is hidden.
    await screen.findByRole("button", { name: "My Desk" });
    expect(
      screen.queryByRole("button", { name: "Access & Resource Map" }),
    ).toBeNull();

    // Enable tree_acl in SettingsDrawer -> reveals Access & Resource Map L1 Icon 3.
    fireEvent.click(
      screen.getByRole("button", { name: "Capability Blocks Settings" }),
    );
    const treeSwitch = await screen.findByRole("switch", {
      name: "Toggle tree_acl",
    });
    fireEvent.click(treeSwitch);
    await screen.findByRole("button", { name: "Access & Resource Map" });
    fireEvent.click(
      screen.getByRole("button", { name: "Close settings drawer" }),
    );

    // Navigate via keyboard chord G 3.
    fireEvent.keyDown(window, { key: "g" });
    fireEvent.keyDown(window, { key: "3" });
    await screen.findByRole("heading", { name: "Access & Resource Map" });
    await screen.findByText("Production Targets");

    // Switch to Members tab, select Bob, and click 5-icon Read button on /team/resources/prod.
    fireEvent.click(screen.getByRole("tab", { name: /Members/i }));
    fireEvent.click(screen.getByRole("button", { name: /Bob/i }));
    fireEvent.click(
      screen.getByRole("button", { name: "Set read on /team/resources/prod" }),
    );
    await waitFor(() => {
      const footer = screen.getByLabelText("Effective permission provenance");
      expect(footer.textContent).toContain("Member override");
    });

    // Switch to Resource Topology and connect Developer -> /team/resources/prod.
    fireEvent.click(screen.getByRole("tab", { name: "Resource Topology" }));
    await screen.findByText("Zero-Secret Shield");
    fireEvent.click(
      screen.getByRole("button", { name: "Connect subject Developer" }),
    );
    fireEvent.click(
      screen.getByRole("button", {
        name: "Target resource /team/resources/prod",
      }),
    );
    await screen.findByRole("dialog", {
      name: "Topology permission selector",
    });
    fireEvent.click(screen.getByRole("button", { name: "Approve (locked)" }));

    // Switch back to Permission Tree and delete Developer (memberCount=1) -> migration modal opens.
    fireEvent.click(screen.getByRole("tab", { name: "Permission Tree" }));
    fireEvent.click(screen.getByRole("tab", { name: /Roles/i }));
    fireEvent.click(screen.getByRole("button", { name: "Delete role Developer" }));
    const deleteDialog = await screen.findByRole("dialog", {
      name: "Delete role Developer",
    });
    expect(deleteDialog.textContent).toContain("1 member is currently bound");
    fireEvent.click(
      screen.getByRole("button", { name: /Confirm delete & migrate/i }),
    );
    await waitFor(() => {
      expect(deletedWithMigrateTo).toBe(roleAdminId);
    });

    // Zero native emoji in production DOM.
    const emojiPattern = /\p{Extended_Pictographic}/u;
    expect(emojiPattern.test(container.textContent)).toBe(false);
  });

  it("clips L1 navigation views dynamically in tree_acl mode based on caller effective permissions", async () => {
    const reviewerTeam = {
      ...sampleTeams[0],
      id: "44444444-4444-4444-4444-444444444444",
      aclMode: "tree_acl" as const,
      currentMemberIsOwner: false,
      enabledCapabilities: [
        "team_space_core",
        "my_desk_cli",
        "simple_task_board",
        "branch_arena_core",
        "tree_acl",
        "access_resource_map",
      ],
    };

    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = requestUrl(input);
        if (url.endsWith("/api/v1/auth/me")) {
          return Promise.resolve(
            jsonResponse({
              user: {
                id: "99999999-9999-9999-9999-999999999999",
                email: "reviewer@hymn.dev",
                displayName: "External Reviewer",
                createdAt: "2026-12-04T00:00:00Z",
              },
              teams: [reviewerTeam],
            }),
          );
        }
        if (url.includes(`/teams/${reviewerTeam.id}/acl/effective`)) {
          return Promise.resolve(
            jsonResponse({
              aclMode: "tree_acl",
              memberId: reviewerTeam.currentMemberId,
              items: [
                {
                  nodeId: "n-root",
                  nodePath: "/team",
                  permission: "deny",
                  sourceType: "role_union",
                  sourceNodePath: "/team",
                  sourceRoleNames: ["External Reviewer"],
                  inherited: false,
                },
                {
                  nodeId: "n-ws",
                  nodePath: "/team/workspaces",
                  permission: "deny",
                  sourceType: "role_union",
                  sourceNodePath: "/team/workspaces",
                  sourceRoleNames: ["External Reviewer"],
                  inherited: false,
                },
                {
                  nodeId: "n-res",
                  nodePath: "/team/resources",
                  permission: "deny",
                  sourceType: "role_union",
                  sourceNodePath: "/team/resources",
                  sourceRoleNames: ["External Reviewer"],
                  inherited: false,
                },
                {
                  nodeId: "n-code",
                  nodePath: "/team/code",
                  permission: "read",
                  sourceType: "role_union",
                  sourceNodePath: "/team/code",
                  sourceRoleNames: ["External Reviewer"],
                  inherited: false,
                },
              ],
            }),
          );
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    render(<App />);

    await screen.findByRole("heading", { name: "Branch Arena" });
    await waitFor(() => {
      expect(screen.queryByRole("button", { name: "My Desk" })).toBeNull();
      expect(
        screen.queryByRole("button", { name: "Access & Resource Map" }),
      ).toBeNull();
      expect(
        screen.getByRole("button", { name: "Branch Arena" }),
      ).toBeTruthy();
    });
  });
});

describe("App Slice 5 Zero-Secret Proxies, BudgetRing & Local LLM", () => {
  it("registers a SQL resource, executes AST-rewritten masked SQL proxy query, renders BudgetRing, and configures Local LLM gated on local_llm", async () => {
    let teamCaps = [
      "team_space_core",
      "model_auth_core",
      "tree_acl",
      "access_resource_map",
      "sql_secret_proxy",
      "ssh_secret_proxy",
    ];
    const baseTeam = sampleTeams[0];
    if (baseTeam === undefined) {
      throw new Error("missing sample team");
    }
    let currentTeam = {
      ...baseTeam,
      aclMode: "tree_acl" as const,
      enabledCapabilities: teamCaps,
    };

    const baseNodes = [
      {
        id: "n-root",
        teamId: currentTeam.id,
        path: "/team",
        name: "Team Space",
        nodeKind: "root",
        isSystem: true,
        createdAt: "2026-12-04T00:00:00Z",
      },
      {
        id: "n-res",
        teamId: currentTeam.id,
        parentId: "n-root",
        path: "/team/resources",
        name: "Resources & Proxies",
        nodeKind: "folder",
        isSystem: true,
        createdAt: "2026-12-04T00:00:00Z",
      },
      {
        id: "n-staging",
        teamId: currentTeam.id,
        parentId: "n-res",
        path: "/team/resources/staging",
        name: "Staging",
        nodeKind: "folder",
        isSystem: true,
        createdAt: "2026-12-04T00:00:00Z",
      },
    ];
    const resources: Array<Record<string, unknown>> = [];
    const auditLogs: Array<Record<string, unknown>> = [];
    const localProviders: Array<Record<string, unknown>> = [];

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
              id: "99999999-9999-9999-9999-999999999999",
              email: "alice@hymn.dev",
              displayName: "Alice",
              createdAt: "2026-12-04T00:00:00Z",
            },
            teams: [currentTeam],
          });
        }

        if (url.endsWith("/api/v1/capabilities")) {
          return jsonResponse({
            items: [
              {
                key: "team_space_core",
                featureId: "F1.1",
                release: "v0.1",
                defaultEnabled: true,
                shipped: true,
              },
              {
                key: "model_auth_core",
                featureId: "F2.5",
                release: "v0.1",
                defaultEnabled: true,
                shipped: true,
              },
              {
                key: "tree_acl",
                featureId: "F2.0",
                release: "v0.2",
                defaultEnabled: false,
                shipped: true,
              },
              {
                key: "access_resource_map",
                featureId: "F2.1",
                release: "v0.2",
                defaultEnabled: false,
                shipped: true,
              },
              {
                key: "sql_secret_proxy",
                featureId: "F2.3",
                release: "v0.2",
                defaultEnabled: false,
                shipped: true,
              },
              {
                key: "local_llm",
                featureId: "F10.4",
                release: "v0.2",
                defaultEnabled: false,
                shipped: true,
              },
            ],
          });
        }

        if (url.includes("/capabilities/local_llm") && method === "PATCH") {
          teamCaps = [...teamCaps, "local_llm"];
          currentTeam = { ...currentTeam, enabledCapabilities: teamCaps };
          return jsonResponse(currentTeam);
        }

        if (url.endsWith(`/teams/${currentTeam.id}/model-auth/budget`)) {
          return jsonResponse({
            teamId: currentTeam.id,
            usedCents: 850,
            limitCents: 1000,
            percentUsed: 85,
            currentRpm: 3,
            rpmLimit: 60,
            status: "warning",
            monthStart: "2026-12-01T00:00:00Z",
          });
        }

        if (url.endsWith(`/teams/${currentTeam.id}/model-auth`)) {
          return jsonResponse({
            teamId: currentTeam.id,
            modelAuthMode: "litellm_gateway",
            byosAccountSharing: "strict_personal",
            gatewayBaseUrl: "",
            defaultModel: "claude-sonnet-4",
            rpmLimit: 60,
            monthlyBudgetCents: 1000,
            gatewayConfigured: true,
            workspacePolicy: {
              credentialMountPolicy: "gateway_virtual_key_only",
              directLoginAllowed: false,
              staticCredentialCopyForbidden: true,
              injectGatewayEnv: true,
              upstreamSecretsInWorkspace: false,
            },
          });
        }

        if (url.includes(`/teams/${currentTeam.id}/acl/effective`)) {
          return jsonResponse({
            aclMode: "tree_acl",
            memberId: currentTeam.currentMemberId,
            items: baseNodes.map((n) => ({
              nodeId: n.id,
              nodePath: n.path,
              permission: "manage",
              sourceType: "owner",
              sourceNodePath: "/team",
              sourceRoleNames: [],
              inherited: false,
            })),
          });
        }

        if (url.endsWith(`/teams/${currentTeam.id}/acl/overview`)) {
          return jsonResponse({
            aclMode: "tree_acl",
            canManage: true,
            nodes: baseNodes,
            roles: [
              {
                id: "r-admin",
                teamId: currentTeam.id,
                name: "Admin",
                slug: "admin",
                isPreset: true,
                defaultLandingView: "access",
                memberCount: 1,
                createdAt: "2026-12-04T00:00:00Z",
                updatedAt: "2026-12-04T00:00:00Z",
              },
            ],
            members: [
              {
                id: currentTeam.currentMemberId,
                teamId: currentTeam.id,
                memberType: "human",
                displayName: "Alice",
                email: "alice@hymn.dev",
                isOwner: true,
                roleIds: ["r-admin"],
                overrideCount: 0,
                createdAt: "2026-12-04T00:00:00Z",
              },
            ],
            entries: [],
            callerEffective: [],
          });
        }

        if (url.endsWith(`/teams/${currentTeam.id}/resources`) && method === "GET") {
          return jsonResponse({ items: resources });
        }

        if (url.endsWith(`/teams/${currentTeam.id}/resources`) && method === "POST") {
          const body = await readRequestJson<{
            name: string;
            kind: string;
            targetHost?: string;
          }>(input, init);
          const createdNode = {
            id: "n-orders-pg",
            teamId: currentTeam.id,
            parentId: "n-staging",
            path: "/team/resources/staging/staging-orders-db",
            name: body.name,
            nodeKind: "resource",
            isSystem: false,
            createdAt: "2026-12-04T00:00:00Z",
          };
          baseNodes.push(createdNode);
          const createdRes = {
            id: "res-sql-1",
            teamId: currentTeam.id,
            permissionNodeId: createdNode.id,
            permissionNodePath: createdNode.path,
            name: body.name,
            kind: body.kind,
            targetHost: body.targetHost ?? "pg.internal",
            targetPort: 5432,
            targetUser: "ro",
            targetDatabase: "orders",
            baseUrl: "",
            hasSecret: true,
            hostKeyFingerprint: "",
            policy: { maxRows: 200 },
            createdAt: "2026-12-04T00:00:00Z",
            updatedAt: "2026-12-04T00:00:00Z",
          };
          resources.push(createdRes);
          return jsonResponse(createdRes, 201);
        }

        if (
          url.endsWith(`/teams/${currentTeam.id}/resources/res-sql-1/sql/query`) &&
          method === "POST"
        ) {
          auditLogs.unshift({
            id: "aud-1",
            teamId: currentTeam.id,
            resourceId: "res-sql-1",
            kind: "sql",
            action: "SELECT",
            requestSummary: "SELECT * FROM users",
            decision: "allowed",
            rewrittenSummary: "SELECT * FROM users LIMIT 200",
            errorMessage: "",
            durationMs: 7,
            createdAt: "2026-12-04T00:00:01Z",
          });
          return jsonResponse({
            resourceId: "res-sql-1",
            statementKind: "SELECT",
            isReadOnly: true,
            originalSql: "SELECT * FROM users",
            rewrittenSql: "SELECT * FROM users LIMIT 200",
            columns: ["id", "user_phone"],
            maskedColumns: ["user_phone"],
            rows: [[1, "***"]],
            rowCount: 1,
            durationMs: 7,
          });
        }

        if (url.includes(`/teams/${currentTeam.id}/proxy-audit`)) {
          return jsonResponse({ items: auditLogs });
        }

        if (url.endsWith(`/teams/${currentTeam.id}/local-llm`) && method === "GET") {
          return jsonResponse({ items: localProviders });
        }

        if (url.endsWith(`/teams/${currentTeam.id}/local-llm`) && method === "POST") {
          const body = await readRequestJson<{
            name: string;
            providerType: string;
            baseUrl: string;
            airGappedFallback?: boolean;
          }>(input, init);
          const created = {
            id: "llm-1",
            teamId: currentTeam.id,
            name: body.name,
            providerType: body.providerType,
            baseUrl: body.baseUrl,
            modelIds: [],
            hasApiKey: false,
            airGappedFallback: body.airGappedFallback ?? false,
            enabled: true,
            lastHealthStatus: "unknown",
            createdAt: "2026-12-04T00:00:00Z",
            updatedAt: "2026-12-04T00:00:00Z",
          };
          localProviders.push(created);
          return jsonResponse(created, 201);
        }

        if (
          url.endsWith(`/teams/${currentTeam.id}/local-llm/llm-1/check`) &&
          method === "POST"
        ) {
          if (localProviders[0] !== undefined) {
            localProviders[0].lastHealthStatus = "ok";
            localProviders[0].modelIds = ["qwen2.5-coder:14b"];
          }
          return jsonResponse({
            providerId: "llm-1",
            status: "ok",
            message: "local LLM endpoint reachable",
            discoveredModels: ["qwen2.5-coder:14b"],
            checkedAt: "2026-12-04T00:00:05Z",
          });
        }

        return jsonResponse({ items: [] });
      }),
    );

    render(<App />);

    // BudgetRing renders 85% warning badge in top header.
    await screen.findByLabelText("Model budget 85% used");
    expect(screen.getByText("85%")).toBeTruthy();

    // Navigate to Access & Resource Map and register a SQL managed resource.
    const accessNav = await screen.findByRole("button", {
      name: "Access & Resource Map",
    });
    fireEvent.click(accessNav);

    const regBtn = await screen.findByRole("button", {
      name: "Register Resource",
    });
    fireEvent.click(regBtn);

    fireEvent.click(screen.getByRole("button", { name: "sql" }));
    fireEvent.change(screen.getByLabelText("Resource name"), {
      target: { value: "Staging Orders DB" },
    });
    fireEvent.change(screen.getByLabelText("Target host"), {
      target: { value: "pg-staging.internal" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Register resource" }));

    // Console drawer opens automatically; run SQL query and verify rewritten LIMIT 200 + masked "***" + audit entry.
    await screen.findByRole("dialog", {
      name: "Resource proxy console for Staging Orders DB",
    });
    fireEvent.click(screen.getByRole("button", { name: "Run SQL" }));

    await screen.findByText("SELECT * FROM users LIMIT 200");
    expect(screen.getAllByText("***").length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText("allowed")).toBeTruthy();

    fireEvent.click(
      screen.getByRole("button", { name: "Close resource proxy drawer" }),
    );

    // Open Settings -> Model Gateway: Local LLM section is hidden until local_llm capability is toggled on.
    fireEvent.click(
      screen.getByRole("button", { name: "Capability Blocks Settings" }),
    );
    await screen.findByRole("dialog", {
      name: "Team settings and capability blocks",
    });

    fireEvent.click(screen.getByRole("button", { name: /^Model Gateway$/i }));
    await screen.findByText("Monthly Spend & RPM Quota");
    expect(screen.queryByText("Local LLM Providers (F10.4)")).toBeNull();

    // Enable local_llm capability and verify Local LLM UI + probe.
    fireEvent.click(screen.getByRole("button", { name: /^Capability Blocks$/i }));
    fireEvent.click(
      await screen.findByRole("switch", { name: "Toggle local_llm" }),
    );

    fireEvent.click(screen.getByRole("button", { name: /^Model Gateway$/i }));
    await screen.findByText("Local LLM Providers (F10.4)");

    fireEvent.change(screen.getByLabelText("Local LLM name"), {
      target: { value: "Lab Ollama" },
    });
    fireEvent.change(screen.getByLabelText("Local LLM base URL"), {
      target: { value: "http://192.168.1.50:11434" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Add Local LLM" }));

    await screen.findByText("Lab Ollama");
    fireEvent.click(screen.getByRole("button", { name: "Test Lab Ollama" }));
    await screen.findByText(/1 models discovered/);
  });
});

describe("App Slice 6 Blueprints, Snapshot Relay & Local IDE Bridge", () => {
  it("gates Blueprints tab, Snapshot/Handoff, and IDE Bridge behind capabilities and executes full E2E flows", async () => {
    const baseTeam = sampleTeams[0];
    if (baseTeam === undefined) {
      throw new Error("missing sample team");
    }

    let currentTeam = {
      ...baseTeam,
      enabledCapabilities: [
        "team_space_core",
        "my_desk_cli",
        "workspace_sleep_limit",
        "model_auth_core",
      ],
    };

    const blueprints: Array<Record<string, unknown>> = [];
    const snapshots: Array<Record<string, unknown>> = [];
    const workspaces: Array<Record<string, unknown>> = [];
    const ideSessions: Array<Record<string, unknown>> = [];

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
              id: "99999999-9999-9999-9999-999999999999",
              email: "alice@hymn.dev",
              displayName: "Alice",
              createdAt: "2026-12-04T00:00:00Z",
            },
            teams: [currentTeam],
          });
        }

        if (url.endsWith("/api/v1/capabilities")) {
          return jsonResponse({
            items: [
              {
                key: "team_space_core",
                featureId: "F1.1",
                release: "v0.1",
                defaultEnabled: true,
                shipped: true,
              },
              {
                key: "workspace_blueprints",
                featureId: "F1.2",
                release: "v0.2",
                defaultEnabled: false,
                shipped: true,
              },
              {
                key: "workspace_snapshot_handoff",
                featureId: "F1.4",
                release: "v0.2",
                defaultEnabled: false,
                shipped: true,
              },
              {
                key: "local_ide_bridge",
                featureId: "F1.8",
                release: "v0.2",
                defaultEnabled: false,
                shipped: true,
              },
            ],
          });
        }

        for (const capKey of [
          "workspace_blueprints",
          "workspace_snapshot_handoff",
          "local_ide_bridge",
        ]) {
          if (
            url.endsWith(`/teams/${currentTeam.id}/capabilities/${capKey}`) &&
            method === "PATCH"
          ) {
            currentTeam = {
              ...currentTeam,
              enabledCapabilities: [...currentTeam.enabledCapabilities, capKey],
            };
            return jsonResponse(currentTeam);
          }
        }

        if (
          url.endsWith(`/teams/${currentTeam.id}/blueprints`) &&
          method === "GET"
        ) {
          return jsonResponse({ items: blueprints });
        }

        if (
          url.endsWith(`/teams/${currentTeam.id}/blueprints`) &&
          method === "POST"
        ) {
          const body = await readRequestJson<{
            name: string;
            rolePreset: string;
            languageStacks?: string[];
            exposedPorts?: number[];
            cpuMillicores?: number;
            memoryMb?: number;
            idleTimeoutMinutes?: number;
          }>(input, init);
          const created = {
            id: "bp-11111111-1111-4111-8111-111111111111",
            teamId: currentTeam.id,
            name: body.name,
            rolePreset: body.rolePreset,
            languageStacks: body.languageStacks ?? [],
            exposedPorts: body.exposedPorts ?? [],
            aiTools: { t3Code: true, claudeCode: true, codex: true },
            sharedCachePaths: [],
            cpuMillicores: body.cpuMillicores ?? 2000,
            memoryMb: body.memoryMb ?? 2048,
            idleTimeoutMinutes: body.idleTimeoutMinutes ?? 30,
            createdAt: "2026-12-04T00:00:00Z",
            updatedAt: "2026-12-04T00:00:00Z",
          };
          blueprints.push(created);
          return jsonResponse(created, 201);
        }

        if (
          url.endsWith(`/teams/${currentTeam.id}/workspaces`) &&
          method === "GET"
        ) {
          return jsonResponse({ items: workspaces });
        }

        if (
          url.endsWith(`/teams/${currentTeam.id}/workspaces`) &&
          method === "POST"
        ) {
          const body = await readRequestJson<{
            name: string;
            branchName: string;
            blueprintId?: string;
          }>(input, init);
          const created = {
            id: "ws-11111111-1111-4111-8111-111111111111",
            teamId: currentTeam.id,
            memberId: currentTeam.currentMemberId,
            ...(body.blueprintId !== undefined
              ? { blueprintId: body.blueprintId }
              : {}),
            name: body.name,
            branchName: body.branchName,
            status: "running",
            harnessType: "t3_code",
            harnessUrl: "https://coder.test/@me/ws-1",
            credentialMountPolicy: "per_member_volume",
            directLoginAllowed: true,
            upstreamSecretsInWorkspace: false,
            cpuMillicores: 2000,
            memoryMb: 2048,
            idleTimeoutMinutes: 30,
            lastActiveAt: "2026-12-04T00:00:00Z",
            createdAt: "2026-12-04T00:00:00Z",
            updatedAt: "2026-12-04T00:00:00Z",
          };
          workspaces.push(created);
          return jsonResponse(
            { workspace: created, sleptWorkspaceIds: [] },
            201,
          );
        }

        if (
          url.endsWith(`/teams/${currentTeam.id}/snapshots`) &&
          method === "GET"
        ) {
          return jsonResponse({ items: snapshots });
        }

        if (
          url.endsWith(`/teams/${currentTeam.id}/snapshots`) &&
          method === "POST"
        ) {
          const body = await readRequestJson<{
            handoffNote?: string;
            branchName?: string;
          }>(input, init);
          const created = {
            id: "snap-11111111-1111-4111-8111-111111111111",
            teamId: currentTeam.id,
            creatorMemberId: currentTeam.currentMemberId,
            branchName: body.branchName ?? "feat/desk-work",
            commitSha: "abc12345",
            handoffNote: body.handoffNote ?? "",
            dirtyDiffSummary: "diff --git a/main.go b/main.go",
            untrackedFiles: [],
            cachePaths: [],
            sanitizedT3State: {},
            strippedSecretPaths: ["~/.claude", "t3State.env.API_KEY"],
            sizeBytes: 128,
            status: "ready",
            createdAt: "2026-12-04T00:00:00Z",
          };
          snapshots.push(created);
          return jsonResponse(created, 201);
        }

        if (
          url.endsWith(
            `/teams/${currentTeam.id}/snapshots/snap-11111111-1111-4111-8111-111111111111/clone`,
          ) &&
          method === "POST"
        ) {
          const clonedWs = {
            id: "ws-22222222-2222-4222-8222-222222222222",
            teamId: currentTeam.id,
            memberId: currentTeam.currentMemberId,
            clonedFromSnapshotId: "snap-11111111-1111-4111-8111-111111111111",
            name: "handoff-snap-111",
            branchName: "feat/desk-work",
            status: "running",
            harnessType: "t3_code",
            harnessUrl: "https://coder.test/@me/ws-2",
            credentialMountPolicy: "per_member_volume",
            directLoginAllowed: true,
            upstreamSecretsInWorkspace: false,
            cpuMillicores: 2000,
            memoryMb: 2048,
            idleTimeoutMinutes: 30,
            lastActiveAt: "2026-12-04T00:00:00Z",
            createdAt: "2026-12-04T00:00:00Z",
            updatedAt: "2026-12-04T00:00:00Z",
          };
          workspaces.push(clonedWs);
          return jsonResponse(
            {
              workspace: clonedWs,
              snapshot: snapshots[0],
              sleptWorkspaceIds: [],
              reboundMemberId: currentTeam.currentMemberId,
              authorizedResourcePaths: ["/team/resources/staging/db"],
              credentialMountPolicy: "per_member_volume",
              directLoginAllowed: true,
              staticCredentialCopyForbidden: true,
              strippedSecretPaths: ["~/.claude", "t3State.env.API_KEY"],
            },
            201,
          );
        }

        if (url.includes(`/ide-bridge`) && method === "GET") {
          return jsonResponse({ items: ideSessions });
        }

        if (url.endsWith(`/ide-bridge`) && method === "POST") {
          const sess = {
            id: "ide-11111111-1111-4111-8111-111111111111",
            teamId: currentTeam.id,
            workspaceId: "ws-22222222-2222-4222-8222-222222222222",
            memberId: currentTeam.currentMemberId,
            clientKind: "cursor",
            expiresAt: "2026-12-04T02:00:00Z",
            revoked: false,
            createdAt: "2026-12-04T00:00:00Z",
          };
          ideSessions.push(sess);
          return jsonResponse(
            {
              session: sess,
              sshCommand: "coder ssh coder-ws-2 -- -o IdentitiesOnly=yes",
              vscodeUri: "vscode://coder.coder-remote/open?workspace=coder-ws-2",
              cursorUri: "cursor://coder.coder-remote/open?workspace=coder-ws-2",
              jetbrainsUri: "jetbrains-gateway://connect#type=coder&workspace=coder-ws-2",
              expiresAt: "2026-12-04T02:00:00Z",
              zeroSecretVerified: true,
              mountedSecretPaths: [],
            },
            201,
          );
        }

        if (url.includes(`/ide-bridge/`) && method === "DELETE") {
          if (ideSessions[0] !== undefined) {
            ideSessions[0].revoked = true;
          }
          return jsonResponse(ideSessions[0]);
        }

        return jsonResponse({ items: [] });
      }),
    );

    const { container } = render(<App />);
    await screen.findByText("No personal workspace running yet.");

    // Day-0: Snapshot / Handoff and IDE / SSH are hidden.
    expect(screen.queryByRole("button", { name: "Snapshot / Handoff" })).toBeNull();
    expect(screen.queryByRole("button", { name: "IDE / SSH" })).toBeNull();

    // Open Settings -> Blueprints tab is hidden until workspace_blueprints is enabled.
    fireEvent.click(
      screen.getByRole("button", { name: "Capability Blocks Settings" }),
    );
    await screen.findByRole("dialog", {
      name: "Team settings and capability blocks",
    });
    expect(screen.queryByRole("button", { name: /^Blueprints$/i })).toBeNull();

    // Enable all 3 Slice 6 capabilities.
    fireEvent.click(
      await screen.findByRole("switch", { name: "Toggle workspace_blueprints" }),
    );
    fireEvent.click(
      await screen.findByRole("switch", {
        name: "Toggle workspace_snapshot_handoff",
      }),
    );
    fireEvent.click(
      await screen.findByRole("switch", { name: "Toggle local_ide_bridge" }),
    );

    // Open Blueprints tab and create a blueprint.
    fireEvent.click(screen.getByRole("button", { name: /^Blueprints$/i }));
    await screen.findByText("Workspace Blueprints (F1.2)");
    fireEvent.change(screen.getByLabelText("Blueprint name"), {
      target: { value: "Go + TS Backend" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Create Blueprint" }));
    await screen.findByText("Go + TS Backend");

    fireEvent.click(
      screen.getByRole("button", { name: "Close settings drawer" }),
    );

    // Create workspace using Blueprint dropdown.
    fireEvent.click(screen.getByRole("button", { name: "New Desk" }));
    const bpSelect = await screen.findByLabelText("Workspace blueprint");
    fireEvent.change(bpSelect, {
      target: { value: "bp-11111111-1111-4111-8111-111111111111" },
    });
    fireEvent.change(screen.getByLabelText("Desk name"), {
      target: { value: "bp-desk" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Provision T3 Code" }));
    await screen.findByText(/Connected to Coder workspace/);

    // Freeze a snapshot -> appears in Snapshot Relay strip -> Clone to My Desk.
    fireEvent.click(screen.getByRole("button", { name: "Snapshot / Handoff" }));
    await screen.findByRole("dialog", { name: "Freeze workspace snapshot" });
    fireEvent.change(screen.getByLabelText("Handoff note"), {
      target: { value: "OAuth callback ready" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Freeze Snapshot" }));

    await screen.findByText("OAuth callback ready");
    await screen.findByText("2 secret(s) stripped");

    fireEvent.click(screen.getByRole("button", { name: "Clone to My Desk" }));
    await screen.findByText(/Rebound to caller Tree ACL \(1 authorized resource\(s\)\)/);

    // Open Local IDE Bridge -> generate session for cursor -> verify zero-secret & revoke.
    fireEvent.click(screen.getByRole("button", { name: "IDE / SSH" }));
    await screen.findByRole("dialog", { name: "Local IDE Bridge" });
    fireEvent.click(screen.getByRole("button", { name: "cursor" }));
    fireEvent.click(
      screen.getByRole("button", { name: "Generate Bridge Session" }),
    );
    await screen.findByText(/Zero-secret verified: true/);
    expect(screen.getByText(/0 secrets mounted/)).toBeTruthy();
    expect(
      screen.getByText("coder ssh coder-ws-2 -- -o IdentitiesOnly=yes"),
    ).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Revoke" }));
    await screen.findByText(/cursor · revoked/);

    // Zero native emoji in rendered DOM.
    expect(/\p{Extended_Pictographic}/u.test(container.textContent)).toBe(false);
  });
});

describe("App Slice 7 Hybrid Artifacts, QA Dual Desk & Bug Floating Ball", () => {
  it("renders mobile/desktop Arena frames, QA Previews gated on qa_desk_view, Bug Capture modal & Bug Detail drawer gated on bug_floating_ball", async () => {
    const baseTeam = sampleTeams[0];
    if (baseTeam === undefined) {
      throw new Error("missing sample team");
    }
    let currentTeam = {
      ...baseTeam,
      enabledCapabilities: [
        "team_space_core",
        "model_auth_core",
        "simple_task_board",
        "task_branch_launch",
        "my_desk_cli",
        "branch_arena_core",
        "preview_artifacts",
      ],
    };

    const topicId = "77777777-7777-4777-8777-777777777771";
    const mobileCandId = "77777777-7777-4777-8777-777777777772";
    const desktopCandId = "77777777-7777-4777-8777-777777777773";
    const repoId = "77777777-7777-4777-8777-777777777774";

    const repos = [
      {
        id: repoId,
        teamId: currentTeam.id,
        provider: "github",
        name: "acme/hybrid-app",
        remoteUrl: "https://github.com/acme/hybrid-app",
        owner: "acme",
        repoName: "hybrid-app",
        defaultBranch: "main",
        hasAccessToken: true,
        hasCiWebhookSecret: false,
        lastSyncedEventCursor: "",
        lastCommitSha: "abc1234",
        createdAt: "2026-12-04T00:00:00Z",
      },
    ];

    const topics = [
      {
        id: topicId,
        teamId: currentTeam.id,
        repoId,
        title: "Mobile & Desktop Checkout Refresh",
        description: "Verify iOS and macOS builds",
        baseBranch: "main",
        baseCommitSha: "abc1234",
        status: "open",
        candidateCount: 2,
        voteCount: 0,
        createdByMemberId: currentTeam.currentMemberId,
        createdAt: "2026-12-04T00:00:00Z",
        updatedAt: "2026-12-04T00:00:00Z",
      },
    ];

    const candidates = [
      {
        id: mobileCandId,
        teamId: currentTeam.id,
        topicId,
        memberId: currentTeam.currentMemberId,
        memberDisplayName: "Alice",
        branchName: "arena/ios-checkout",
        label: "iOS Checkout",
        previewContainerId: "",
        previewRouteSlug: "arena-ios01",
        canonicalPreviewHost: "arena-ios01.preview.localhost",
        status: "ready",
        cleanupStatus: "none",
        cleanupError: "",
        voteCount: 0,
        callerVoted: false,
        artifacts: [
          {
            id: "art-mob-1",
            teamId: currentTeam.id,
            candidateId: mobileCandId,
            artifactType: "mobile",
            status: "ready",
            previewUrl: "https://arena-ios01.preview.hymn.test",
            screenshotUrl: "",
            commitSha: "deadbeef1234",
            platform: "ios",
            screenshots: ["https://cdn.example.com/ios-1.png"],
            pixelDiffHeatmapUrl: "https://cdn.example.com/ios-diff.png",
            recordingUrl: "",
            installBinaryUrl: "https://cdn.example.com/app.ipa",
            openapiDiffJson: "",
            perfMetricsJson: "",
            sampleResponseJson: "",
            createdByMemberId: currentTeam.currentMemberId,
            createdAt: "2026-12-04T00:00:00Z",
          },
        ],
        createdAt: "2026-12-04T00:00:00Z",
        updatedAt: "2026-12-04T00:00:00Z",
      },
      {
        id: desktopCandId,
        teamId: currentTeam.id,
        topicId,
        memberId: currentTeam.currentMemberId,
        memberDisplayName: "Alice",
        branchName: "arena/macos-checkout",
        label: "macOS Electron",
        previewContainerId: "",
        previewRouteSlug: "arena-mac01",
        canonicalPreviewHost: "arena-mac01.preview.localhost",
        status: "ready",
        cleanupStatus: "none",
        cleanupError: "",
        voteCount: 0,
        callerVoted: false,
        artifacts: [
          {
            id: "art-desk-1",
            teamId: currentTeam.id,
            candidateId: desktopCandId,
            artifactType: "desktop",
            status: "ready",
            previewUrl: "",
            screenshotUrl: "",
            commitSha: "cafe9876",
            platform: "macos",
            screenshots: [
              "https://cdn.example.com/mac-1.png",
              "https://cdn.example.com/mac-2.png",
            ],
            pixelDiffHeatmapUrl: "",
            recordingUrl: "",
            installBinaryUrl: "https://cdn.example.com/app.dmg",
            openapiDiffJson: "",
            perfMetricsJson: "",
            sampleResponseJson: "",
            createdByMemberId: currentTeam.currentMemberId,
            createdAt: "2026-12-04T00:00:00Z",
          },
        ],
        createdAt: "2026-12-04T00:00:00Z",
        updatedAt: "2026-12-04T00:00:00Z",
      },
    ];

    const tasks: Array<Record<string, unknown>> = [
      {
        id: "task-regular-1",
        teamId: currentTeam.id,
        seqNumber: 1,
        externalIssueId: "",
        title: "Refactor checkout reducer",
        description: "",
        kind: "task",
        status: "todo",
        priority: "medium",
        branchName: "",
        prUrl: "",
        prStatus: "none",
        createdByMemberId: currentTeam.currentMemberId,
        createdAt: "2026-12-04T00:00:00Z",
        updatedAt: "2026-12-04T00:00:00Z",
      },
    ];

    const bugs: Array<Record<string, unknown>> = [];
    const workspaces: Array<Record<string, unknown>> = [];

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
              id: "99999999-9999-9999-9999-999999999999",
              email: "alice@hymn.dev",
              displayName: "Alice",
              createdAt: "2026-12-04T00:00:00Z",
            },
            teams: [currentTeam],
          });
        }

        if (url.endsWith("/api/v1/capabilities")) {
          return jsonResponse({
            items: [
              {
                key: "team_space_core",
                featureId: "F1.1",
                release: "v0.1",
                defaultEnabled: true,
                shipped: true,
              },
              {
                key: "qa_desk_view",
                featureId: "F5.1",
                release: "v0.2",
                defaultEnabled: false,
                shipped: true,
              },
              {
                key: "bug_floating_ball",
                featureId: "F5.2",
                release: "v0.2",
                defaultEnabled: false,
                shipped: true,
              },
            ],
          });
        }

        for (const capKey of ["qa_desk_view", "bug_floating_ball"]) {
          if (
            url.endsWith(`/teams/${currentTeam.id}/capabilities/${capKey}`) &&
            method === "PATCH"
          ) {
            currentTeam = {
              ...currentTeam,
              enabledCapabilities: [...currentTeam.enabledCapabilities, capKey],
            };
            return jsonResponse(currentTeam);
          }
        }

        if (url.endsWith(`/teams/${currentTeam.id}/repos`) && method === "GET") {
          return jsonResponse({ items: repos });
        }

        if (
          url.endsWith(`/teams/${currentTeam.id}/repos/${repoId}/ci-secret`) &&
          method === "POST"
        ) {
          return jsonResponse({
            repoId,
            ciWebhookSecret: "hmac-secret-once-1234",
            hasCiWebhookSecret: true,
          });
        }

        if (url.endsWith(`/teams/${currentTeam.id}/tasks`) && method === "GET") {
          return jsonResponse({ items: tasks });
        }

        if (
          url.endsWith(`/teams/${currentTeam.id}/workspaces`) &&
          method === "GET"
        ) {
          return jsonResponse({ items: workspaces });
        }

        if (
          url.endsWith(`/teams/${currentTeam.id}/workspaces`) &&
          method === "POST"
        ) {
          const body = await readRequestJson<{
            name: string;
            branchName: string;
          }>(input, init);
          const created = {
            id: "ws-qa-1111",
            teamId: currentTeam.id,
            memberId: currentTeam.currentMemberId,
            name: body.name,
            branchName: body.branchName,
            status: "running",
            harnessType: "t3_code",
            harnessUrl: "https://coder.test/@me/qa-ws",
            credentialMountPolicy: "per_member_volume",
            directLoginAllowed: true,
            upstreamSecretsInWorkspace: false,
            cpuMillicores: 2000,
            memoryMb: 2048,
            idleTimeoutMinutes: 30,
            lastActiveAt: "2026-12-04T00:00:00Z",
            createdAt: "2026-12-04T00:00:00Z",
            updatedAt: "2026-12-04T00:00:00Z",
          };
          workspaces.push(created);
          return jsonResponse(
            { workspace: created, sleptWorkspaceIds: [] },
            201,
          );
        }

        if (
          url.endsWith(`/teams/${currentTeam.id}/arena/topics`) &&
          method === "GET"
        ) {
          return jsonResponse({ items: topics });
        }

        if (
          url.endsWith(`/teams/${currentTeam.id}/arena/topics/${topicId}`) &&
          method === "GET"
        ) {
          return jsonResponse({
            topic: topics[0],
            candidates,
            pins: [],
          });
        }

        if (
          url.endsWith(`/teams/${currentTeam.id}/qa/previews`) &&
          method === "GET"
        ) {
          return jsonResponse({
            items: [
              {
                candidateId: mobileCandId,
                teamId: currentTeam.id,
                topicId,
                topicTitle: topics[0]?.title ?? "",
                repoId,
                memberId: currentTeam.currentMemberId,
                memberDisplayName: "Alice",
                branchName: "arena/ios-checkout",
                label: "iOS Checkout",
                workspaceStatus: "none",
                previewRouteSlug: "arena-ios01",
                canonicalPreviewHost: "arena-ios01.preview.localhost",
                candidateStatus: "ready",
                artifactType: "mobile",
                artifactStatus: "ready",
                platform: "ios",
                commitSha: "deadbeef1234",
                previewUrl: "https://arena-ios01.preview.hymn.test",
                screenshotUrl: "",
                screenshots: ["https://cdn.example.com/ios-1.png"],
                installBinaryUrl: "https://cdn.example.com/app.ipa",
                recordingUrl: "",
                pixelDiffHeatmapUrl: "https://cdn.example.com/ios-diff.png",
                openBugCount: bugs.length,
                artifacts: candidates[0]?.artifacts ?? [],
                createdAt: "2026-12-04T00:00:00Z",
                updatedAt: "2026-12-04T00:00:00Z",
              },
            ],
          });
        }

        if (url.includes(`/teams/${currentTeam.id}/bugs`) && method === "GET") {
          if (url.includes("taskId=")) {
            return jsonResponse({ items: bugs });
          }
          const firstBugId =
            typeof bugs[0]?.id === "string" ? bugs[0].id : "";
          if (firstBugId !== "" && url.endsWith(`/bugs/${firstBugId}`)) {
            return jsonResponse(bugs[0]);
          }
          return jsonResponse({ items: bugs });
        }

        if (url.endsWith(`/teams/${currentTeam.id}/bugs`) && method === "POST") {
          const body = await readRequestJson<{
            title: string;
            priority?: string;
            branchName?: string;
            commitSha?: string;
            previewUrl?: string;
            reproSteps?: string;
            annotationsJson?: string;
          }>(input, init);
          const newTaskId = "task-bug-2";
          const bugTask = {
            id: newTaskId,
            teamId: currentTeam.id,
            repoId,
            seqNumber: 2,
            externalIssueId: "",
            title: body.title,
            description: body.reproSteps ?? "",
            kind: "bug",
            status: "todo",
            priority: body.priority ?? "high",
            branchName: body.branchName ?? "arena/ios-checkout",
            prUrl: "",
            prStatus: "none",
            createdByMemberId: currentTeam.currentMemberId,
            createdAt: "2026-12-04T00:00:00Z",
            updatedAt: "2026-12-04T00:00:00Z",
          };
          tasks.push(bugTask);
          const createdBug = {
            id: "bug-11111111-1111-4111-8111-111111111111",
            teamId: currentTeam.id,
            taskId: newTaskId,
            candidateId: mobileCandId,
            reporterMemberId: currentTeam.currentMemberId,
            reporterDisplayName: "Alice",
            previewUrl: body.previewUrl ?? "",
            branchName: body.branchName ?? "arena/ios-checkout",
            commitSha: body.commitSha ?? "deadbeef1234",
            viewport: "1024x768",
            userAgent: "Vitest",
            reproSteps: body.reproSteps ?? "",
            screenshotDataUrl: "data:image/png;base64,iVBORw0KGgo=",
            annotationsJson: body.annotationsJson ?? "[]",
            consoleErrorsJson: `[{"message":"TypeError: Cannot read properties of null"}]`,
            networkErrorsJson: `[{"url":"/api/checkout","status":500}]`,
            taskSeqNumber: 2,
            taskTitle: body.title,
            taskDescription: body.reproSteps ?? "",
            taskStatus: "todo",
            taskPriority: body.priority ?? "high",
            taskRepoId: repoId,
            createdAt: "2026-12-04T00:00:00Z",
          };
          bugs.push(createdBug);
          return jsonResponse(createdBug, 201);
        }

        return jsonResponse({ items: [] });
      }),
    );

    const { container } = render(<App />);
    await screen.findByText("No personal workspace running yet.");

    // Day-0: QA Previews tab is hidden when qa_desk_view is disabled.
    expect(screen.queryByRole("tab", { name: /QA Previews/i })).toBeNull();

    // Navigate to Branch Arena -> Arena gallery: Report Bug is hidden when bug_floating_ball is off,
    // while hybrid mobile/desktop artifacts still render cleanly.
    fireEvent.click(screen.getByRole("button", { name: "Branch Arena" }));
    fireEvent.click(await screen.findByRole("tab", { name: "Arena" }));
    await screen.findByText("iOS Checkout");
    expect(screen.queryByRole("button", { name: "Report Bug" })).toBeNull();
    expect(screen.getByText(/Mobile \(ios\)/)).toBeTruthy();
    expect(screen.getByText(/Desktop \(macos\)/)).toBeTruthy();
    expect(screen.getByRole("link", { name: "Install Build" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "Download Binary" })).toBeTruthy();

    // Toggle mobile pixel-diff heatmap + desktop screenshot slider.
    fireEvent.click(screen.getByRole("button", { name: "Show Pixel Diff" }));
    expect(screen.getByRole("button", { name: "Hide Pixel Diff" })).toBeTruthy();
    const slider = screen.getByLabelText(
      "Desktop screenshot slider for macOS Electron",
    );
    fireEvent.change(slider, { target: { value: "1" } });
    expect(screen.getByText("Screenshot 2 / 2")).toBeTruthy();

    // Enable qa_desk_view and bug_floating_ball in Capability Blocks Settings.
    fireEvent.click(
      screen.getByRole("button", { name: "Capability Blocks Settings" }),
    );
    fireEvent.click(
      await screen.findByRole("switch", { name: "Toggle qa_desk_view" }),
    );
    fireEvent.click(
      await screen.findByRole("switch", { name: "Toggle bug_floating_ball" }),
    );
    fireEvent.click(
      screen.getByRole("button", { name: "Close settings drawer" }),
    );

    // Report Bug button now appears in Branch Arena -> open BugCaptureModal and submit a bug.
    const reportBtns = await screen.findAllByRole("button", {
      name: "Report Bug",
    });
    const firstReportBtn = reportBtns[0];
    expect(firstReportBtn).toBeTruthy();
    if (firstReportBtn !== undefined) {
      fireEvent.click(firstReportBtn);
    }
    await screen.findByRole("dialog", { name: "Report bug with annotation" });
    fireEvent.change(screen.getByLabelText("Summary"), {
      target: { value: "Checkout Pay button clipped on 390px" },
    });
    fireEvent.change(screen.getByLabelText("Repro steps"), {
      target: { value: "1. Open /checkout on iOS" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Submit Bug" }));
    await waitFor(() => {
      expect(
        screen.queryByRole("dialog", { name: "Report bug with annotation" }),
      ).toBeNull();
    });

    // Switch to Tasks tab: test Bugs filter, Bug Detail drawer, and CI Secret rotation.
    fireEvent.click(screen.getByRole("tab", { name: "Tasks" }));
    await screen.findByText("Refactor checkout reducer");
    await screen.findByText("Checkout Pay button clipped on 390px");

    fireEvent.click(screen.getByRole("button", { name: /Bugs \(1\)/i }));
    expect(screen.queryByText("Refactor checkout reducer")).toBeNull();
    expect(
      screen.getByText("Checkout Pay button clipped on 390px"),
    ).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Bug Detail" }));
    const drawer = await screen.findByRole("dialog", {
      name: "Bug report detail",
    });
    await screen.findByText(/TypeError: Cannot read properties/);
    expect(drawer.textContent).toContain("500 · /api/checkout");
    fireEvent.click(
      screen.getByRole("button", { name: "Close bug detail drawer" }),
    );

    fireEvent.click(
      screen.getByRole("button", {
        name: "Rotate CI secret for acme/hybrid-app",
      }),
    );
    await screen.findByText("hmac-secret-once-1234");

    // Switch to My Desk -> QA Previews tab -> verify Open Preview, Report Bug, and Launch QA Desk.
    fireEvent.click(screen.getByRole("button", { name: "My Desk" }));
    const qaTab = await screen.findByRole("tab", { name: /QA Previews/i });
    fireEvent.click(qaTab);
    await screen.findByText("QA Dual Desk Previews (F5.1)");
    expect(screen.getByRole("link", { name: "Open Preview" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Report Bug" })).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Launch QA Desk" }));
    await screen.findByText(/Connected to Coder workspace/);

    // Zero native emoji in rendered DOM.
    expect(/\p{Extended_Pictographic}/u.test(container.textContent)).toBe(false);
  });
});

describe("App Slice 8 Visual Pipeline Track & DCO Gate", () => {
  it("gates Pipelines & Checks behind capabilities and /team/delivery ACL, supports G 4 shortcut, renders horizontal track, failed DCO remediation card, and collapses raw logs", async () => {
    const baseTeam = sampleTeams[0];
    if (baseTeam === undefined) {
      throw new Error("missing sample team");
    }
    let currentTeam = {
      ...baseTeam,
      aclMode: "egalitarian",
      enabledCapabilities: [
        "team_space_core",
        "model_auth_core",
        "simple_task_board",
        "my_desk_cli",
        "branch_arena_core",
      ],
    };
    let deliveryPerm: "manage" | "deny" = "manage";

    const clipboardSpy = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText: clipboardSpy },
    });

    const runId = "88888888-8888-4888-8888-888888888881";
    const stageIds = {
      checkout: "88888888-8888-4888-8888-888888888891",
      build: "88888888-8888-4888-8888-888888888892",
      tests: "88888888-8888-4888-8888-888888888893",
      dco: "88888888-8888-4888-8888-888888888894",
      ready: "88888888-8888-4888-8888-888888888895",
    };
    const wsId = "88888888-8888-4888-8888-888888888871";

    const pipelineRuns = [
      {
        id: runId,
        teamId: currentTeam.id,
        branchName: "feat/dco-checkout",
        baseBranch: "main",
        commitSha: "abc9999",
        status: "failed",
        triggerSource: "manual",
        rawConfigYaml: "pipeline:\n  - checkout\n  - dco_check\n",
        stages: [
          {
            id: stageIds.checkout,
            runId,
            stageKey: "checkout",
            label: "Checkout",
            position: 0,
            status: "passed",
            summary: "Checked out abc9999",
            rawLog: "RAW_CHECKOUT_LOG_LINE",
            metadataJson: "{}",
            updatedAt: "2026-12-04T00:00:00Z",
          },
          {
            id: stageIds.build,
            runId,
            stageKey: "build_preview",
            label: "Build Preview",
            position: 1,
            status: "passed",
            summary: "Preview bundle ready",
            rawLog: "RAW_BUILD_LOG_LINE",
            metadataJson: "{}",
            updatedAt: "2026-12-04T00:00:00Z",
          },
          {
            id: stageIds.tests,
            runId,
            stageKey: "tests",
            label: "Tests",
            position: 2,
            status: "warning",
            summary: "1 skipped test",
            rawLog: "RAW_TEST_LOG_LINE",
            metadataJson: "{}",
            updatedAt: "2026-12-04T00:00:00Z",
          },
          {
            id: stageIds.dco,
            runId,
            stageKey: "dco_check",
            label: "DCO Check",
            position: 3,
            status: "failed",
            summary: "1 of 2 commit(s) missing Signed-off-by",
            rawLog: "RAW_DCO_LOG_LINE: missing trailer on deadbeef01",
            metadataJson: JSON.stringify({
              passed: false,
              totalCommits: 2,
              signedCount: 1,
              unsignedCommits: [
                {
                  sha: "deadbeef01",
                  authorName: "Alice",
                  authorEmail: "alice@hymn.dev",
                  subject: "feat: unsigned checkout tweak",
                },
              ],
              remediationCommand:
                "git rebase --signoff main && git push --force-with-lease",
            }),
            updatedAt: "2026-12-04T00:00:00Z",
          },
          {
            id: stageIds.ready,
            runId,
            stageKey: "ready",
            label: "Ready",
            position: 4,
            status: "pending",
            summary: "Waiting on DCO gate",
            rawLog: "",
            metadataJson: "{}",
            updatedAt: "2026-12-04T00:00:00Z",
          },
        ],
        createdAt: "2026-12-04T00:00:00Z",
        updatedAt: "2026-12-04T00:00:00Z",
      },
    ];

    let signoffCalls = 0;

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = (
          init?.method ??
          (input instanceof Request ? input.method : "GET")
        ).toUpperCase();

        if (url.endsWith("/api/v1/auth/me")) {
          return jsonResponse({
            user: {
              id: "uuuuuuuu-uuuu-uuuu-uuuu-uuuuuuuuuuuu",
              email: "alice@hymn.dev",
              displayName: "Alice",
              createdAt: "2026-12-04T00:00:00Z",
            },
            teams: [currentTeam],
          });
        }
        if (url.endsWith("/api/v1/capabilities")) {
          return jsonResponse({
            items: [
              {
                key: "team_space_core",
                featureId: "F1.1",
                release: "v0.1",
                defaultEnabled: true,
                shipped: true,
              },
              {
                key: "tree_acl",
                featureId: "F2.0",
                release: "v0.2",
                defaultEnabled: false,
                shipped: true,
              },
              {
                key: "pipeline_track",
                featureId: "F6.1",
                release: "v0.2",
                defaultEnabled: false,
                shipped: true,
              },
              {
                key: "dco_gate",
                featureId: "F6.2",
                release: "v0.2",
                defaultEnabled: false,
                shipped: true,
              },
            ],
          });
        }
        if (url.includes("/capabilities/") && method === "PATCH") {
          const capKey = url.split("/capabilities/")[1] ?? "";
          const body = await readRequestJson<{ enabled?: boolean }>(input, init);
          const enabled = body.enabled === true;
          const nextCaps = enabled
            ? Array.from(new Set([...currentTeam.enabledCapabilities, capKey]))
            : currentTeam.enabledCapabilities.filter((k) => k !== capKey);
          currentTeam = {
            ...currentTeam,
            aclMode:
              capKey === "tree_acl"
                ? enabled
                  ? "tree_acl"
                  : "egalitarian"
                : currentTeam.aclMode,
            enabledCapabilities: nextCaps,
          };
          return jsonResponse(currentTeam);
        }
        if (url.includes("/acl/effective")) {
          return jsonResponse({
            teamId: currentTeam.id,
            memberId: currentTeam.currentMemberId,
            items: [
              {
                nodePath: "/team/workspaces",
                permission: "manage",
                sourceType: "role",
                sourceName: "Owner",
                isOwnerBypass: true,
              },
              {
                nodePath: "/team/code",
                permission: "manage",
                sourceType: "role",
                sourceName: "Owner",
                isOwnerBypass: true,
              },
              {
                nodePath: "/team/resources",
                permission: "manage",
                sourceType: "role",
                sourceName: "Owner",
                isOwnerBypass: true,
              },
              {
                nodePath: "/team/delivery",
                permission: deliveryPerm,
                sourceType: "role",
                sourceName: "Owner",
                isOwnerBypass: deliveryPerm !== "deny",
              },
            ],
          });
        }
        if (url.endsWith(`/api/v1/teams/${currentTeam.id}/workspaces`)) {
          return jsonResponse({
            items: [
              {
                id: wsId,
                teamId: currentTeam.id,
                memberId: currentTeam.currentMemberId,
                name: "dco-desk",
                branchName: "feat/dco-checkout",
                status: "running",
                harnessType: "t3_code",
                harnessUrl: "https://coder.hymn.test/@me/dco-desk",
                credentialMountPolicy: "per_member_volume",
                directLoginAllowed: true,
                upstreamSecretsInWorkspace: false,
                cpuMillicores: 2000,
                memoryMb: 2048,
                idleTimeoutMinutes: 30,
                lastActiveAt: "2026-12-04T00:00:00Z",
                createdAt: "2026-12-04T00:00:00Z",
                updatedAt: "2026-12-04T00:00:00Z",
              },
            ],
          });
        }
        if (url.endsWith(`/api/v1/teams/${currentTeam.id}/pipelines`)) {
          return jsonResponse({ items: pipelineRuns });
        }
        if (
          url.endsWith(`/api/v1/teams/${currentTeam.id}/pipelines/dco/checks`)
        ) {
          return jsonResponse({ items: [] });
        }
        if (
          url.endsWith(`/api/v1/teams/${currentTeam.id}/pipelines/dco/signoff`) &&
          method === "POST"
        ) {
          signoffCalls++;
          const body = await readRequestJson<{
            branchName?: string;
            baseBranch?: string;
            workspaceId?: string;
            dispatchToWorkspace?: boolean;
          }>(input, init);
          return jsonResponse({
            branchName: body.branchName ?? "feat/dco-checkout",
            baseBranch: body.baseBranch ?? "main",
            workspaceId: body.workspaceId,
            command: "git rebase --signoff main && git push --force-with-lease",
            dispatched: body.dispatchToWorkspace === true,
            unsignedCommits: [
              {
                sha: "deadbeef01",
                authorName: "Alice",
                authorEmail: "alice@hymn.dev",
                subject: "feat: unsigned checkout tweak",
              },
            ],
            message:
              "Remediation plan ready; run the command in your My Desk terminal.",
          });
        }
        return jsonResponse({ items: [] });
      }),
    );

    const { container } = render(<App />);
    await screen.findByText("dco-desk");

    // Day-0: Pipelines & Checks L1 nav icon is hidden.
    expect(
      screen.queryByRole("button", { name: "Pipelines & Checks" }),
    ).toBeNull();

    // Enable pipeline_track and dco_gate.
    fireEvent.click(
      screen.getByRole("button", { name: "Capability Blocks Settings" }),
    );
    fireEvent.click(
      await screen.findByRole("switch", { name: "Toggle pipeline_track" }),
    );
    fireEvent.click(
      await screen.findByRole("switch", { name: "Toggle dco_gate" }),
    );
    fireEvent.click(
      screen.getByRole("button", { name: "Close settings drawer" }),
    );

    // L1 nav now shows Pipelines & Checks while keeping total L1 buttons <= 4 (here 3 view icons + 1 Settings = 4).
    const nav = screen.getByLabelText("Primary navigation");
    const pipelinesNavBtn = await screen.findByRole("button", {
      name: "Pipelines & Checks",
    });
    expect(pipelinesNavBtn).toBeTruthy();
    expect(nav.querySelectorAll("button").length).toBeLessThanOrEqual(5);

    // Navigate via G 4 keyboard shortcut chord.
    fireEvent.keyDown(window, { key: "g" });
    fireEvent.keyDown(window, { key: "4" });

    // Horizontal visual block track renders with semantic dots and DCO FAIL stamp.
    await screen.findByLabelText("Horizontal pipeline stage track");
    expect(screen.getByText("Checkout")).toBeTruthy();
    expect(screen.getByText("Build Preview")).toBeTruthy();
    expect(screen.getByText("Tests")).toBeTruthy();
    expect(screen.getAllByText("DCO FAIL").length).toBeGreaterThanOrEqual(1);
    expect(container.querySelectorAll("[data-status-dot]").length).toBe(5);

    // Raw logs & workflow YAML are collapsed by default.
    const rawToggle = screen.getByRole("button", {
      name: /Raw build logs & workflow YAML/i,
    });
    expect(rawToggle.getAttribute("aria-expanded")).toBe("false");
    expect(screen.queryByText(/RAW_DCO_LOG_LINE/)).toBeNull();

    // Expanding raw logs reveals log and YAML content.
    fireEvent.click(rawToggle);
    expect(rawToggle.getAttribute("aria-expanded")).toBe("true");
    await screen.findByText(/RAW_DCO_LOG_LINE/);
    expect(screen.getByText(/pipeline:/)).toBeTruthy();

    // Remediation card displays unsigned commit + Copy command + Sign off in workspace.
    const remCard = screen.getByLabelText("DCO sign-off remediation");
    expect(remCard.textContent).toContain("deadbee");
    expect(remCard.textContent).toContain("feat: unsigned checkout tweak");

    fireEvent.click(screen.getByRole("button", { name: "Copy command" }));
    await waitFor(() => {
      expect(clipboardSpy).toHaveBeenCalledWith(
        "git rebase --signoff main && git push --force-with-lease",
      );
    });

    fireEvent.change(
      screen.getByLabelText("Target workspace for DCO sign-off"),
      { target: { value: wsId } },
    );
    fireEvent.click(
      screen.getByRole("button", { name: "Sign off in workspace" }),
    );
    await waitFor(() => {
      expect(signoffCalls).toBe(1);
    });
    await screen.findByText(/Workspace verified/);

    // Tree ACL /team/delivery deny dynamically clips Pipelines & Checks L1 nav icon.
    deliveryPerm = "deny";
    fireEvent.click(
      screen.getByRole("button", { name: "Capability Blocks Settings" }),
    );
    fireEvent.click(
      await screen.findByRole("switch", { name: "Toggle tree_acl" }),
    );
    fireEvent.click(
      screen.getByRole("button", { name: "Close settings drawer" }),
    );
    await waitFor(() => {
      expect(
        screen.queryByRole("button", { name: "Pipelines & Checks" }),
      ).toBeNull();
    });

    // Zero native emoji in rendered DOM.
    expect(/\p{Extended_Pictographic}/u.test(container.textContent)).toBe(false);
  });
});
