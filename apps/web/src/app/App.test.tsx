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
                },
                {
                  key: "model_auth_core",
                  featureId: "F2.5",
                  release: "v0.1",
                  defaultEnabled: true,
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
