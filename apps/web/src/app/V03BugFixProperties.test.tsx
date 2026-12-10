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
  AclOverviewResponse,
  ApprovalRequest,
  ArenaCandidate,
  ArenaTopicDetail,
  ArenaTopicSummary,
  BugReport,
  BuilderEngine,
  CapabilityKey,
  ContextFreshnessOverview,
  DocCheckResult,
  ManagedResource,
  PipelineRun,
  PublicReviewTopicResponse,
  SkillshareConfig,
  Team,
  TeamBotProfile,
  TriageInboxItem,
  TrustProofCard,
} from "../api/types.ts";
import { AccessResourceMapView } from "../features/access/AccessResourceMapView.tsx";
import { ResourceProxyDrawer } from "../features/access/ResourceProxyDrawer.tsx";
import { TriageInboxDrawer } from "../features/approvals/TriageInboxDrawer.tsx";
import { ArenaShareLinksModal } from "../features/arena/ArenaShareLinksModal.tsx";
import { BranchArenaView } from "../features/arena/BranchArenaView.tsx";
import { PublicReviewView } from "../features/arena/PublicReviewView.tsx";
import { BugCaptureModal, BugDetailDrawer } from "../features/bugs/BugModals.tsx";
import { ReplayPlayer } from "../features/bugs/ReplayPlayer.tsx";
import { ContextFreshnessDocsPanel } from "../features/desk/ContextFreshnessDocsPanel.tsx";
import { FileLaneCollisionPill } from "../features/desk/FileLaneCollisionPill.tsx";
import { MyDeskView } from "../features/desk/MyDeskView.tsx";
import { SkillshareStatusPill } from "../features/desk/SkillshareStatusPill.tsx";
import { DocCheckPanel } from "../features/pipelines/DocCheckPanel.tsx";
import { PipelinesChecksView } from "../features/pipelines/PipelinesChecksView.tsx";
import { ProofCardPanel } from "../features/pipelines/ProofCardPanel.tsx";
import { ReleaseGatePanel } from "../features/pipelines/ReleaseGatePanel.tsx";
import { SkillshareSettingsTab } from "../features/settings/SkillshareSettingsTab.tsx";
import { TeamBotsSection } from "../features/settings/TeamBotsSection.tsx";
import { forAll, forAllAsync } from "../shared/test/property.ts";
import { QrCodeSvg } from "../shared/ui/QrCodeSvg.tsx";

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

function getRecordArray(
  obj: Record<string, unknown> | null,
  key: string,
): Array<Record<string, unknown>> {
  if (obj === null) {
    return [];
  }
  const val = obj[key];
  if (!Array.isArray(val)) {
    return [];
  }
  return val.filter(
    (item): item is Record<string, unknown> =>
      typeof item === "object" && item !== null && !Array.isArray(item),
  );
}

function makeClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });
}

function makeTeam(
  teamId: string,
  memberId: string,
  caps: CapabilityKey[],
  isOwner = true,
): Team {
  return {
    id: teamId,
    name: "Property Team",
    gitProvider: "github",
    modelAuthMode: "byos",
    byosAccountSharing: "strict_personal",
    aclMode: "tree_acl",
    enabledCapabilities: caps,
    currentMemberId: memberId,
    currentMemberIsOwner: isOwner,
    createdAt: "2026-12-10T00:00:00Z",
  };
}

describe("v0.3 bugfix frontend property tests", () => {
  it("P24: TriageInboxDrawer selection survives arbitrary reorders, gates shortcuts on error/loading, and defaults blank executionStatus to unknown", async () => {
    const teamId = "10101010-1010-4000-8000-000000000701";
    const futureExpiry = new Date(Date.now() + 600_000).toISOString();

    await forAllAsync(0x74720024, 10, async (rng, trial) => {
      cleanup();
      const targetIDs = [
        `20202020-2020-4000-8000-0000000007${String(trial)}0`,
        `20202020-2020-4000-8000-0000000007${String(trial)}1`,
        `20202020-2020-4000-8000-0000000007${String(trial)}2`,
      ];
      const makeApproval = (id: string, canExec: boolean): ApprovalRequest => ({
        id,
        teamId,
        resourceId: "30303030-3030-4000-8000-000000000701",
        resourceName: "Prod SSH",
        permissionNodePath: "/team/resources/prod",
        kind: "ssh",
        requesterMemberId: "40404040-4040-4000-8000-000000000701",
        requesterName: "Bob",
        requesterHarness: "claude_code",
        actionSummary: `cmd-${id.slice(-3)}`,
        status: canExec ? "approved" : "pending",
        timeoutSeconds: 600,
        expiresAt: futureExpiry,
        decisionNote: "",
        executionStatus: "",
        executionResultJson: "",
        canDecide: !canExec,
        canExecute: canExec,
        createdAt: "2026-12-10T00:00:00Z",
        updatedAt: "2026-12-10T00:00:00Z",
      });
      const makeItem = (id: string, label: string): TriageInboxItem => ({
        id: `triage-${id}`,
        kind: "approval",
        targetId: id,
        title: label,
        subtitle: "pending ssh",
        status: "pending",
        actionHint: "Approve",
        canApprove: true,
        createdAt: "2026-12-10T00:00:00Z",
      });

      const items = [
        makeItem(targetIDs[0] ?? "", "Item Zero"),
        makeItem(targetIDs[1] ?? "", "Item One"),
        makeItem(targetIDs[2] ?? "", "Item Two"),
      ];
      const decided: string[] = [];
      const execTargetId = targetIDs[0] ?? "";
      const selectedTargetId = targetIDs[1] ?? "";

      vi.stubGlobal(
        "fetch",
        vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
          const url = requestUrl(input);
          const method = requestMethod(input, init);
          if (method === "POST" && url.includes("/approvals/") && url.endsWith("/decide")) {
            const seg = url.split("/approvals/")[1]?.split("/decide")[0] ?? "";
            decided.push(seg);
            return Promise.resolve(jsonResponse(makeApproval(seg, true)));
          }
          if (method === "POST" && url.endsWith(`/approvals/${execTargetId}/execute`)) {
            return Promise.resolve(
              jsonResponse({
                approval: {
                  ...makeApproval(execTargetId, false),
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
        teamName: "Prop Team",
        approvals: [
          makeApproval(execTargetId, true),
          makeApproval(selectedTargetId, false),
          makeApproval(targetIDs[2] ?? "", false),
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
            items={items}
            isLoading={false}
            errorMessage={null}
          />
        </QueryClientProvider>,
      );

      // Select index 1 (selectedTargetId)
      fireEvent.keyDown(window, { key: "ArrowDown" });

      // Permute randomly while gating via error or loading
      const blocked = rng.shuffle(items);
      const useLoading = rng.bool();
      view.rerender(
        <QueryClientProvider client={qc}>
          <TriageInboxDrawer
            {...baseProps}
            items={blocked}
            isLoading={useLoading}
            errorMessage={useLoading ? null : "Transient backend error"}
          />
        </QueryClientProvider>,
      );
      fireEvent.keyDown(window, { key: "3" });
      expect(decided).toHaveLength(0);

      // Restore healthy state with a different random permutation keeping selectedTargetId
      const reordered = rng.shuffle(items);
      view.rerender(
        <QueryClientProvider client={qc}>
          <TriageInboxDrawer
            {...baseProps}
            items={reordered}
            isLoading={false}
            errorMessage={null}
          />
        </QueryClientProvider>,
      );
      fireEvent.keyDown(window, { key: "3" });
      await waitFor(() => {
        expect(decided).toEqual([selectedTargetId]);
      });

      // Blank executionStatus must display "unknown", never "succeeded".
      fireEvent.click(screen.getByRole("button", { name: "Run Approved" }));
      await waitFor(() => {
        expect(screen.getByText(/Executed ssh · unknown/)).toBeTruthy();
      });
      expect(screen.queryByText(/Executed ssh · succeeded/)).toBeNull();
    });
  });

  it("P25: MyDeskView freezes only kept untrackedFiles contents and exact UTF-8 sizeBytes", async () => {
    const teamId = "10101010-1010-4000-8000-000000000702";
    const memberId = "20202020-2020-4000-8000-000000000702";
    const wsId = "30303030-3030-4000-8000-000000000702";
    const team = makeTeam(teamId, memberId, [
      "team_space_core",
      "my_desk_cli",
      "workspace_snapshot_handoff",
    ]);

    await forAllAsync(0xde5c0025, 8, async (rng) => {
      cleanup();
      const files = [
        { name: `keep_${rng.alphaNum(4)}.txt`, body: `alpha-${rng.alphaNum(8)}` },
        { name: `opt_${rng.alphaNum(4)}.md`, body: `中文-${rng.alphaNum(5)}` },
        { name: `drop_${rng.alphaNum(4)}.env`, body: `secret-${rng.alphaNum(10)}` },
      ];
      const allMap: Record<string, string> = {};
      for (const f of files) {
        allMap[f.name] = f.body;
      }
      const keptPool = rng.subset(files.slice(0, 2));
      const keptFiles = keptPool.length > 0 ? keptPool : [files[0]];
      const keptNames = keptFiles
        .filter((f): f is { name: string; body: string } => f !== undefined)
        .map((f) => f.name);
      const expectedBytes = keptFiles
        .filter((f): f is { name: string; body: string } => f !== undefined)
        .reduce((acc, f) => acc + new TextEncoder().encode(f.body).length, 0);

      let captured: Record<string, unknown> | null = null;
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
                  branchName: "feat/snap-prop",
                  status: "running",
                  credentialMountPolicy: "per_member_volume",
                  lastActivityAt: "2026-12-10T00:00:00Z",
                  createdAt: "2026-12-10T00:00:00Z",
                },
              ],
            });
          }
          if (url.endsWith(`/api/v1/teams/${teamId}/snapshots`) && method === "POST") {
            captured = await readRequestJson(input, init);
            return jsonResponse(
              {
                id: "snap-prop",
                teamId,
                authorMemberId: memberId,
                authorDisplayName: "Alice",
                workspaceId: wsId,
                branchName: "feat/snap-prop",
                status: "frozen",
                dirtyDiffSummary: "",
                untrackedFiles: captured["untrackedFiles"],
                sizeBytes: captured["sizeBytes"],
                strippedSecretPaths: [],
                createdAt: "2026-12-10T00:00:00Z",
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

      fireEvent.click(
        await screen.findByRole("button", { name: /Snapshot \/ Handoff/i }),
      );
      fireEvent.change(
        screen.getByLabelText("Paste hymn-snapshot-capture JSON (optional)"),
        {
          target: {
            value: JSON.stringify({
              untrackedFiles: files.map((f) => f.name),
              untrackedFileContents: allMap,
            }),
          },
        },
      );
      fireEvent.click(screen.getByRole("button", { name: "Load Capture JSON" }));
      fireEvent.change(
        screen.getByLabelText("Untracked files (comma-separated)"),
        { target: { value: keptNames.join(", ") } },
      );
      fireEvent.click(screen.getByRole("button", { name: "Freeze Snapshot" }));

      await waitFor(() => {
        expect(captured).not.toBeNull();
      });
      const expectedContents: Record<string, string> = {};
      for (const name of keptNames) {
        const val = allMap[name];
        if (val !== undefined) {
          expectedContents[name] = val;
        }
      }
      expect(captured?.["untrackedFiles"]).toEqual(keptNames);
      expect(captured?.["untrackedFileContents"]).toEqual(expectedContents);
      expect(captured?.["sizeBytes"]).toBe(expectedBytes);
    });
  });

  it("P26: ProofCardPanel defaults criteria to unverified, PipelinesChecksView blocks empty custom stages, clears activeRun when pipeline_track=off, and refreshes standalone panels", async () => {
    const teamId = "10101010-1010-4000-8000-000000000703";
    const memberId = "20202020-2020-4000-8000-000000000703";

    await forAllAsync(0x900f0026, 6, async (rng) => {
      cleanup();
      let postedProof: Record<string, unknown> | null = null;
      let postedPipeline = false;
      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
          const url = requestUrl(input);
          const method = requestMethod(input, init);
          if (url.endsWith(`/proof-cards`) && method === "POST") {
            postedProof = await readRequestJson(input, init);
            return jsonResponse({ id: "pc-1" }, 201);
          }
          if (url.endsWith(`/pipelines`) && method === "POST") {
            postedPipeline = true;
            return jsonResponse({ id: "run-1", stages: [] }, 201);
          }
          if (url.endsWith(`/pipelines`) && method === "GET") {
            return jsonResponse({
              items: [
                {
                  id: "cached-run",
                  teamId,
                  branchName: "feat/stale-cached",
                  baseBranch: "main",
                  commitSha: "stale11",
                  triggerSource: "manual",
                  status: "running",
                  rawConfigYaml: "",
                  stages: [],
                  createdAt: "2026-12-10T00:00:00Z",
                  updatedAt: "2026-12-10T00:00:00Z",
                },
              ],
            });
          }
          return jsonResponse({ items: [] });
        }),
      );

      // Part A: ProofCardPanel default status is always "unverified"
      const qc = makeClient();
      const critName = `Check_${rng.alphaNum(5)}`;
      render(
        <QueryClientProvider client={qc}>
          <ProofCardPanel
            teamId={teamId}
            activeRun={undefined}
            defaultBranchName={`feat/${rng.alphaNum(4)}`}
          />
        </QueryClientProvider>,
      );
      expect(
        screen.getByLabelText<HTMLSelectElement>("Acceptance criterion status").value,
      ).toBe("unverified");
      fireEvent.change(screen.getByLabelText("Acceptance criterion"), {
        target: { value: critName },
      });
      fireEvent.click(screen.getByRole("button", { name: "Generate Proof Card" }));
      await waitFor(() => {
        expect(postedProof).not.toBeNull();
      });
      const criteria = getRecordArray(postedProof, "acceptanceCriteria");
      expect(criteria[0]?.["name"]).toBe(critName);
      expect(criteria[0]?.["status"]).toBe("unverified");
      expect(postedProof?.["rawDiffSummary"]).toBeUndefined();

      cleanup();

      // Part B: PipelinesChecksView custom composer with all stages toggled off refuses default fallback
      const fullTeam = makeTeam(teamId, memberId, [
        "team_space_core",
        "pipeline_track",
      ]);
      render(
        <QueryClientProvider client={makeClient()}>
          <PipelinesChecksView team={fullTeam} />
        </QueryClientProvider>,
      );
      fireEvent.click(
        screen.getByRole("button", { name: "Configure Pipeline Blocks" }),
      );
      const blockLabels = [
        "Checkout",
        "Build Preview",
        "Tests",
        "DCO Check",
        "Ready",
      ];
      for (const lbl of blockLabels) {
        const box = screen.getByLabelText<HTMLInputElement>(`Include ${lbl} block`);
        if (box.checked) {
          fireEvent.click(box);
        }
      }
      fireEvent.click(screen.getByRole("button", { name: "Create Pipeline Run" }));
      await waitFor(() => {
        expect(
          screen.getByText(
            "Select at least one pipeline stage when using custom stages",
          ),
        ).toBeTruthy();
      });
      expect(postedPipeline).toBe(false);
    });

    // Part C: pipeline_track disabled clears activeRun in standalone panels & Refresh refetches visible panels
    cleanup();
    const standaloneTeam = makeTeam(teamId, memberId, [
      "team_space_core",
      "doc_check",
      "release_gate_rollback",
      "trust_proof_card",
    ]);
    let docGets = 0;
    let releaseGets = 0;
    let proofGets = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = requestMethod(input, init);
        if (url.endsWith(`/pipelines/doc-check/results`) && method === "GET") {
          docGets += 1;
        }
        if (url.endsWith(`/releases`) && method === "GET") {
          releaseGets += 1;
        }
        if (url.endsWith(`/proof-cards`) && method === "GET") {
          proofGets += 1;
        }
        return Promise.resolve(jsonResponse({ items: [] }));
      }),
    );

    const qcStandalone = makeClient();
    qcStandalone.setQueryData(["team-pipelines", teamId], [
      {
        id: "stale-run-id",
        teamId,
        branchName: "feat/stale-pipeline-off",
        baseBranch: "main",
        commitSha: "000stale",
        triggerSource: "manual",
        status: "running",
        rawConfigYaml: "",
        stages: [],
        createdAt: "2026-12-10T00:00:00Z",
        updatedAt: "2026-12-10T00:00:00Z",
      },
    ]);

    render(
      <QueryClientProvider client={qcStandalone}>
        <PipelinesChecksView team={standaloneTeam} />
      </QueryClientProvider>,
    );

    // ProofCardPanel branch input stays editable (not locked to stale pipeline run)
    const branchInput = screen.getByLabelText<HTMLInputElement>("Proof card branch");
    expect(branchInput.disabled).toBe(false);
    expect(branchInput.value).not.toBe("feat/stale-pipeline-off");

    await waitFor(() => {
      expect(docGets).toBeGreaterThanOrEqual(1);
      expect(releaseGets).toBeGreaterThanOrEqual(1);
      expect(proofGets).toBeGreaterThanOrEqual(1);
    });
    const beforeDoc = docGets;
    const beforeRel = releaseGets;
    const beforeProof = proofGets;
    fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    await waitFor(() => {
      expect(docGets).toBeGreaterThan(beforeDoc);
      expect(releaseGets).toBeGreaterThan(beforeRel);
      expect(proofGets).toBeGreaterThan(beforeProof);
    });
  });

  it("P27: DocCheckPanel forwards standalone repoId/baseBranch and drops sticky override on cache sync; ReleaseGatePanel tracks activeRun", async () => {
    const teamId = "10101010-1010-4000-8000-000000000704";

    await forAllAsync(0xd0c00027, 8, async (rng, trial) => {
      cleanup();
      const repoId = `50505050-5050-4000-8000-0000000007${String(trial)}0`;
      const baseBranch = `release/v0.${String(1 + rng.int(0, 8))}`;
      const extBranch = `feat/ext-${rng.alphaNum(5)}`;
      let resultsList: DocCheckResult[] = [];
      let sentBody: Record<string, unknown> | null = null;

      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
          const url = requestUrl(input);
          const method = requestMethod(input, init);
          if (url.endsWith(`/pipelines/doc-check/results`) && method === "GET") {
            return jsonResponse({ items: resultsList });
          }
          if (url.endsWith(`/pipelines/doc-check/run`) && method === "POST") {
            sentBody = await readRequestJson(input, init);
            const passed: DocCheckResult = {
              id: `dc-pass-${String(trial)}`,
              teamId,
              repoId,
              branchName: "feat/standalone",
              commitSha: "aaa1111",
              enforcement: "block",
              status: "passed",
              freshnessStatus: "fresh",
              brokenLinks: [],
              lintIssues: [],
              missingDocUpdates: [],
              summary: "pass",
              checkedAt: "2026-12-10T01:00:00Z",
            };
            resultsList = [passed];
            return jsonResponse(passed);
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
                name: "acme/web",
                owner: "acme",
                repoName: "web",
                remoteUrl: "https://github.com/acme/web",
                defaultBranch: "main",
                hasAccessToken: false,
                hasCiWebhookSecret: false,
                lastSyncedEventCursor: "",
                lastCommitSha: "",
                createdAt: "2026-12-10T00:00:00Z",
              },
            ]}
            defaultBranchName="feat/standalone"
          />
        </QueryClientProvider>,
      );

      fireEvent.change(screen.getByLabelText("Run doc check repository"), {
        target: { value: repoId },
      });
      fireEvent.change(screen.getByLabelText("Doc check base branch"), {
        target: { value: baseBranch },
      });
      fireEvent.click(screen.getByRole("button", { name: "Run Doc Check" }));

      await waitFor(() => {
        expect(screen.getAllByText("DOC PASS").length).toBeGreaterThan(0);
      });
      expect(sentBody?.["repoId"]).toBe(repoId);
      expect(sentBody?.["baseBranch"]).toBe(baseBranch);

      resultsList = [
        {
          id: `dc-fail-${String(trial)}`,
          teamId,
          repoId,
          branchName: extBranch,
          commitSha: "bbb2222",
          enforcement: "block",
          status: "failed",
          freshnessStatus: "stale",
          brokenLinks: [],
          lintIssues: [],
          missingDocUpdates: [],
          summary: "missing docs",
          checkedAt: "2026-12-10T02:00:00Z",
        },
      ];
      await qc.invalidateQueries({ queryKey: ["doc-check-results", teamId] });
      await waitFor(() => {
        expect(screen.getAllByText("DOC FAIL").length).toBeGreaterThan(0);
      });

      cleanup();
      const sha1 = rng.alphaNum(7);
      const sha2 = rng.alphaNum(7);
      const run1: PipelineRun = {
        id: "r1",
        teamId,
        branchName: `feat/${rng.alphaNum(4)}`,
        baseBranch: "main",
        commitSha: sha1,
        triggerSource: "manual",
        status: "running",
        rawConfigYaml: "",
        stages: [],
        createdAt: "2026-12-10T00:00:00Z",
        updatedAt: "2026-12-10T00:00:00Z",
      };
      const run2: PipelineRun = {
        ...run1,
        id: "r2",
        branchName: `feat/${rng.alphaNum(4)}`,
        commitSha: sha2,
      };
      const relView = render(
        <QueryClientProvider client={makeClient()}>
          <ReleaseGatePanel teamId={teamId} activeRun={run1} />
        </QueryClientProvider>,
      );
      expect(screen.getByLabelText<HTMLInputElement>("Release branch").value).toBe(
        run1.branchName,
      );
      expect(screen.getByLabelText<HTMLInputElement>("Release commit SHA").value).toBe(
        sha1,
      );
      relView.rerender(
        <QueryClientProvider client={makeClient()}>
          <ReleaseGatePanel teamId={teamId} activeRun={run2} />
        </QueryClientProvider>,
      );
      expect(screen.getByLabelText<HTMLInputElement>("Release branch").value).toBe(
        run2.branchName,
      );
      expect(screen.getByLabelText<HTMLInputElement>("Release commit SHA").value).toBe(
        sha2,
      );
    });
  });

  it("P28: ArenaShareLinksModal validates 1..168 integer TTL, clears createdSecret on revoke, and resets state per topic key", async () => {
    const teamId = "10101010-1010-4000-8000-000000000705";
    const invalidTtls = ["0", "-2", "169", "12.5", "2.75", "999"];

    await forAllAsync(0x54a70028, 6, async (rng, trial) => {
      cleanup();
      const topicA = `60606060-6060-4000-8000-0000000007${String(trial)}1`;
      const topicB = `60606060-6060-4000-8000-0000000007${String(trial)}2`;
      const linkId = `70707070-7070-4000-8000-0000000007${String(trial)}1`;
      let postedHours: number | null = null;
      let links: Array<Record<string, unknown>> = [];

      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
          const url = requestUrl(input);
          const method = requestMethod(input, init);
          if (url.endsWith(`/share-links`) && method === "POST") {
            const body = await readRequestJson(input, init);
            postedHours = Number(body["ttlHours"]);
            const link = {
              id: linkId,
              teamId,
              topicId: topicA,
              label: "Share Link",
              allowPins: true,
              allowVotes: true,
              revoked: false,
              guestPinCount: 0,
              guestVoteCount: 0,
              expiresAt: "2026-12-12T00:00:00Z",
              createdAt: "2026-12-10T00:00:00Z",
            };
            links = [link];
            return jsonResponse(
              {
                link,
                sharePath: `/review/tok-${String(trial)}`,
                accessCode: "7788",
              },
              201,
            );
          }
          if (url.endsWith(`/share-links/${linkId}`) && method === "DELETE") {
            links = links.map((l) => ({ ...l, revoked: true }));
            return new Response(null, { status: 204 });
          }
          return jsonResponse({ items: links });
        }),
      );

      const qc = makeClient();
      const view = render(
        <QueryClientProvider client={qc}>
          <ArenaShareLinksModal
            key={`${teamId}:${topicA}`}
            open
            teamId={teamId}
            topicId={topicA}
            topicTitle="Topic A"
            onClose={vi.fn()}
          />
        </QueryClientProvider>,
      );

      // Invalid out-of-range / non-integer TTL must be rejected client-side without POST
      const badTtl = rng.pick(invalidTtls);
      fireEvent.change(screen.getByLabelText("TTL (hours)"), {
        target: { value: badTtl },
      });
      const form = screen.getByLabelText("TTL (hours)").closest("form");
      if (form !== null) {
        fireEvent.submit(form);
      }
      await waitFor(() => {
        expect(
          screen.getByText("TTL must be a whole number between 1 and 168 hours"),
        ).toBeTruthy();
      });
      expect(postedHours).toBeNull();

      // Valid integer TTL (or "1e2" === 100) creates and then clears secret on revoke
      const validTtl = trial === 0 ? "1e2" : String(rng.int(1, 168));
      const wantHours = trial === 0 ? 100 : Number(validTtl);
      fireEvent.change(screen.getByLabelText("TTL (hours)"), {
        target: { value: validTtl },
      });
      if (form !== null) {
        fireEvent.submit(form);
      }
      await waitFor(() => {
        expect(screen.getByText(`/review/tok-${String(trial)}`)).toBeTruthy();
      });
      expect(postedHours).toBe(wantHours);

      fireEvent.click(screen.getByRole("button", { name: "Revoke link Share Link" }));
      await waitFor(() => {
        expect(screen.queryByText(`/review/tok-${String(trial)}`)).toBeNull();
      });

      // Switch topic key -> transient input state resets
      fireEvent.change(screen.getByLabelText("Label (optional)"), {
        target: { value: "TopicAOnly" },
      });
      view.rerender(
        <QueryClientProvider client={qc}>
          <ArenaShareLinksModal
            key={`${teamId}:${topicB}`}
            open
            teamId={teamId}
            topicId={topicB}
            topicTitle="Topic B"
            onClose={vi.fn()}
          />
        </QueryClientProvider>,
      );
      expect(
        screen.getByLabelText<HTMLInputElement>("Label (optional)").value,
      ).toBe("");
    });
  });

  it("P29: BranchArenaView scopes proof cards by exact candidateId/repoId and submits selected builderEngine", async () => {
    const teamId = "10101010-1010-4000-8000-000000000706";
    const memberId = "20202020-2020-4000-8000-000000000706";
    const team = makeTeam(teamId, memberId, [
      "team_space_core",
      "branch_arena_core",
      "trust_proof_card",
    ]);
    const engines: ReadonlyArray<BuilderEngine> = ["codex", "local_llm", "human"];

    await forAllAsync(0xba7e0029, 6, async (rng, trial) => {
      cleanup();
      const repoId = `50505050-5050-4000-8000-0000000007${String(trial)}1`;
      const otherRepoId = `50505050-5050-4000-8000-0000000007${String(trial)}9`;
      const topicId = `60606060-6060-4000-8000-0000000007${String(trial)}1`;
      const candId = `70707070-7070-4000-8000-0000000007${String(trial)}1`;
      const branchName = `feat/shared-${rng.alphaNum(4)}`;
      const chosenEngine = rng.pick(engines);

      const topicSummary: ArenaTopicSummary = {
        id: topicId,
        teamId,
        repoId,
        title: "Repo Scoped Topic",
        description: "desc",
        baseBranch: "main",
        baseCommitSha: "0000000",
        status: "open",
        candidateCount: 1,
        voteCount: 0,
        createdByMemberId: memberId,
        createdAt: "2026-12-10T00:00:00Z",
        updatedAt: "2026-12-10T00:00:00Z",
      };
      const candidate: ArenaCandidate = {
        id: candId,
        topicId,
        teamId,
        memberId,
        memberDisplayName: "Alice",
        label: "Candidate Exact",
        branchName,
        previewContainerId: "",
        previewRouteSlug: "cand-exact",
        canonicalPreviewHost: "",
        status: "ready",
        cleanupStatus: "none",
        cleanupError: "",
        voteCount: 0,
        callerVoted: false,
        artifacts: [],
        createdAt: "2026-12-10T00:00:00Z",
        updatedAt: "2026-12-10T00:00:00Z",
      };
      const detail: ArenaTopicDetail = {
        topic: topicSummary,
        candidates: [candidate],
        pins: [],
      };
      const wrongRepoCard: TrustProofCard = {
        id: "pc-wrong-repo",
        teamId,
        repoId: otherRepoId,
        branchName,
        baseBranch: "main",
        commitSha: "wrong11",
        prNumber: 0,
        builderEngine: "claude_code",
        verifierEngine: "codex",
        heterogeneousVerified: true,
        fallbackSameOrigin: false,
        verifierReadonly: true,
        verifierEgressAllowlisted: true,
        overallStatus: "failed",
        acceptanceCriteria: [
          {
            name: "WRONG REPO CRITERION",
            status: "failed",
            detail: "wrong repo",
          },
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
          dcoStatus: "passed",
          docCheckStatus: "passed",
          freshnessStatus: "fresh",
          replayEventCount: 0,
          replayDurationMs: 0,
          replaySummary: "",
        },
        topRisks: [],
        unverifiedScopes: [],
        rawDiffSummary: "",
        rawDiffLineCount: 0,
        diffTruncated: false,
        generatedByName: "Alice",
        createdAt: "2026-12-10T00:00:00Z",
        updatedAt: "2026-12-10T00:00:00Z",
      };
      const exactCard: TrustProofCard = {
        ...wrongRepoCard,
        id: "pc-exact",
        candidateId: candId,
        repoId,
        overallStatus: "verified",
        acceptanceCriteria: [
          {
            name: "EXACT CANDIDATE CRITERION",
            status: "passed",
            detail: "exact match",
          },
        ],
      };

      let postedEngine: unknown = null;
      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
          const url = requestUrl(input);
          const method = requestMethod(input, init);
          if (url.endsWith(`/arena/topics`) && method === "GET") {
            return jsonResponse({ items: [topicSummary] });
          }
          if (url.endsWith(`/arena/topics/${topicId}`) && method === "GET") {
            return jsonResponse(detail);
          }
          if (url.endsWith(`/proof-cards`) && method === "GET") {
            return jsonResponse({ items: [wrongRepoCard, exactCard] });
          }
          if (url.endsWith(`/proof-cards`) && method === "POST") {
            const body = await readRequestJson(input, init);
            postedEngine = body["builderEngine"];
            return jsonResponse(exactCard, 201);
          }
          return jsonResponse({ items: [] });
        }),
      );

      render(
        <QueryClientProvider client={makeClient()}>
          <BranchArenaView team={team} onOpenDeskForWorkspace={vi.fn()} />
        </QueryClientProvider>,
      );

      await waitFor(() => {
        expect(screen.getByText("EXACT CANDIDATE CRITERION")).toBeTruthy();
      });
      expect(screen.queryByText("WRONG REPO CRITERION")).toBeNull();

      fireEvent.change(screen.getByLabelText("Proof builder engine"), {
        target: { value: chosenEngine },
      });
      fireEvent.click(screen.getByRole("button", { name: "Generate Proof Card" }));
      await waitFor(() => {
        expect(postedEngine).toBe(chosenEngine);
      });
    });
  });

  it("P30: PublicReviewView clears cached candidate details and relocks on 401/403/404/410 auth revocation", async () => {
    const authFailStatuses = [401, 403, 404, 410];

    await forAllAsync(0x90b10030, 6, async (rng, trial) => {
      cleanup();
      const shareToken = `share-tok-${rng.alphaNum(6)}`;
      const failStatus = authFailStatuses[trial % authFailStatuses.length] ?? 403;
      let revoked = false;

      const topicPayload: PublicReviewTopicResponse = {
        topic: {
          id: "topic-pub-1",
          title: `Public Topic ${String(trial)}`,
          description: "desc",
          baseBranch: "main",
          baseCommitSha: "abc1234",
          status: "open",
          createdAt: "2026-12-10T00:00:00Z",
        },
        allowPins: true,
        allowVotes: true,
        expiresAt: new Date(Date.now() + 3_600_000).toISOString(),
        guestName: "Alex",
        candidates: [
          {
            id: "cand-pub-1",
            topicId: "topic-pub-1",
            memberDisplayName: "Alice",
            label: "Secret Candidate Detail",
            branchName: "feat/pub-only",
            previewRouteSlug: "pub-1",
            status: "ready",
            voteCount: 0,
            guestVoteCount: 0,
            callerVoted: false,
            artifacts: [],
            createdAt: "2026-12-10T00:00:00Z",
          },
        ],
        pins: [],
      };

      vi.stubGlobal(
        "fetch",
        vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
          const url = requestUrl(input);
          const method = requestMethod(input, init);
          if (url.endsWith(`/public/review/${shareToken}/verify`) && method === "POST") {
            return Promise.resolve(
              jsonResponse({
                guestToken: "guest-tok-mem",
                guestName: "Alex",
                topicTitle: topicPayload.topic.title,
                allowPins: true,
                allowVotes: true,
                expiresAt: topicPayload.expiresAt,
              }),
            );
          }
          if (url.endsWith(`/public/review/${shareToken}`) && method === "GET") {
            if (revoked) {
              return Promise.resolve(
                jsonResponse({ code: "UNAUTHORIZED", message: "Review link revoked" }, failStatus),
              );
            }
            return Promise.resolve(jsonResponse(topicPayload));
          }
          return Promise.resolve(jsonResponse({}));
        }),
      );

      const qc = makeClient();
      render(
        <QueryClientProvider client={qc}>
          <PublicReviewView shareToken={shareToken} />
        </QueryClientProvider>,
      );

      fireEvent.change(screen.getByLabelText("Your name"), {
        target: { value: "Alex" },
      });
      fireEvent.change(screen.getByLabelText("4-digit access code"), {
        target: { value: "4242" },
      });
      fireEvent.click(screen.getByRole("button", { name: "Unlock Review" }));

      await waitFor(() => {
        expect(screen.getByText("Secret Candidate Detail")).toBeTruthy();
      });

      // Revoke access and trigger refetch
      revoked = true;
      await qc.invalidateQueries({ queryKey: ["public-review-topic", shareToken] });

      await waitFor(() => {
        expect(screen.getByRole("button", { name: "Unlock Review" })).toBeTruthy();
      });
      expect(screen.queryByText("Secret Candidate Detail")).toBeNull();
    });
  });

  it("P31: ResourceProxyDrawer surfaces ACL_DENIED vs SOURCE_UNAVAILABLE honestly and syncs status cache on execute", async () => {
    const teamId = "10101010-1010-4000-8000-000000000707";
    const memberId = "20202020-2020-4000-8000-000000000707";
    const resourceId = "30303030-3030-4000-8000-000000000707";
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
      createdAt: "2026-12-10T00:00:00Z",
      updatedAt: "2026-12-10T00:00:00Z",
    };

    await forAllAsync(0x470c0031, 6, async (rng, trial) => {
      cleanup();
      const approvalId = `40404040-4040-4000-8000-0000000007${String(trial)}1`;
      const expiry = new Date(Date.now() + 600_000).toISOString();
      const isDenied = rng.bool();
      const failStatus = isDenied ? 403 : 503;
      const failCode = isDenied ? "ACL_DENIED" : "SOURCE_UNAVAILABLE";
      const failMsg = `err-${failCode}-${rng.alphaNum(4)}`;
      let statusFail = true;

      const baseApproval: ApprovalRequest = {
        id: approvalId,
        teamId,
        resourceId,
        resourceName: "Prod SSH",
        requesterMemberId: memberId,
        requesterName: "Alice",
        requesterHarness: "claude_code",
        kind: "ssh",
        permissionNodePath: "/team/resources/prod",
        actionSummary: "systemctl restart web",
        status: "approved",
        timeoutSeconds: 600,
        decisionNote: "",
        canDecide: false,
        canExecute: true,
        executionStatus: "",
        executionResultJson: "",
        expiresAt: expiry,
        createdAt: "2026-12-10T00:00:00Z",
        updatedAt: "2026-12-10T00:00:00Z",
      };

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
                  message: "Approval required",
                  approvalRequest: baseApproval,
                },
                202,
              ),
            );
          }
          if (url.endsWith(`/approvals/${approvalId}`) && method === "GET") {
            if (statusFail) {
              return Promise.resolve(
                jsonResponse({ code: failCode, message: failMsg }, failStatus),
              );
            }
            return Promise.resolve(jsonResponse(baseApproval));
          }
          if (url.endsWith(`/approvals/${approvalId}/execute`) && method === "POST") {
            return Promise.resolve(
              jsonResponse({
                approval: {
                  ...baseApproval,
                  status: "executed",
                  canExecute: false,
                  executionStatus: "succeeded",
                },
                sshResult: {
                  resourceId,
                  command: "systemctl restart web",
                  actionClass: "write",
                  exitCode: 0,
                  stdout: "ok",
                  stderr: "",
                  durationMs: 5,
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
        expect(screen.getByText(new RegExp(failMsg))).toBeTruthy();
      });
      expect(
        screen.getByRole<HTMLButtonElement>("button", { name: "Execute Approved" })
          .disabled,
      ).toBe(true);

      statusFail = false;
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
  });

  it("P32: AccessResourceMapView never leaks callerEffective onto other members and gates bot badge on team_bots", async () => {
    const teamId = "10101010-1010-4000-8000-000000000708";
    const aliceId = "20202020-2020-4000-8000-000000000708";
    const bobId = "20202020-2020-4000-8000-000000000709";
    const botId = "20202020-2020-4000-8000-000000000710";
    const prodNodeId = "80808080-8080-4000-8000-000000000708";

    await forAllAsync(0xac1e0032, 6, async (_rng, trial) => {
      cleanup();
      const teamBotsEnabled = trial % 2 === 0;
      const caps: CapabilityKey[] = teamBotsEnabled
        ? ["team_space_core", "tree_acl", "access_resource_map", "team_bots"]
        : ["team_space_core", "tree_acl", "access_resource_map"];
      const team = makeTeam(teamId, aliceId, caps);
      const inspectBot = (trial & 2) !== 0;
      const targetMemberId = inspectBot ? botId : bobId;
      const targetLabel = inspectBot ? /Inspect Bot/ : /Bob Member/;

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
            createdAt: "2026-12-10T00:00:00Z",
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
            createdAt: "2026-12-10T00:00:00Z",
          },
          {
            id: bobId,
            teamId,
            displayName: "Bob Member",
            email: "bob@hymn.test",
            memberType: "human",
            isOwner: false,
            roleIds: [],
            overrideCount: 0,
            createdAt: "2026-12-10T00:00:00Z",
          },
          {
            id: botId,
            teamId,
            displayName: "Inspect Bot",
            email: "bot@hymn.test",
            memberType: "bot",
            isOwner: false,
            roleIds: [],
            overrideCount: 0,
            createdAt: "2026-12-10T00:00:00Z",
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
          if (url.includes(`/acl/effective`) && url.includes(`memberId=${targetMemberId}`)) {
            return Promise.resolve(
              jsonResponse(
                { code: "SOURCE_UNAVAILABLE", message: "Effective lookup failed" },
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

      fireEvent.click(await screen.findByRole("tab", { name: /Members \(3\)/ }));
      await waitFor(() => {
        expect(screen.getByRole("button", { name: targetLabel })).toBeTruthy();
      });

      if (teamBotsEnabled) {
        expect(screen.getByText("bot")).toBeTruthy();
      } else {
        expect(screen.queryByText("bot")).toBeNull();
      }

      fireEvent.click(screen.getByRole("button", { name: targetLabel }));
      await waitFor(() => {
        expect(screen.getByText(/Effective lookup failed/)).toBeTruthy();
      });
      expect(
        screen.queryByRole("button", { name: /Set Prod permission manage/ }),
      ).toBeNull();
    });
  });

  it("P33: FileLaneCollisionPill shows checking while pending, ContextFreshness & Skillshare preserve repoId and report honest sync/branch status", async () => {
    const teamId = "10101010-1010-4000-8000-000000000709";
    const memberId = "20202020-2020-4000-8000-000000000709";

    await forAllAsync(0xf11e0033, 6, async (rng, trial) => {
      cleanup();
      const repoId = `50505050-5050-4000-8000-0000000007${String(trial)}5`;
      const branchCreated = rng.bool();
      const syncMsg = `Recorded sync preferences (${rng.alphaNum(5)})`;

      // Part A: FileLaneCollisionPill never displays "Lanes · clear" before first response resolves
      vi.stubGlobal(
        "fetch",
        vi.fn(() => new Promise<Response>(() => undefined)),
      );
      render(
        <QueryClientProvider client={makeClient()}>
          <FileLaneCollisionPill
            teamId={teamId}
            currentMemberId={memberId}
            currentMemberIsOwner
          />
        </QueryClientProvider>,
      );
      expect(screen.getByText("Lanes · checking")).toBeTruthy();
      expect(screen.queryByText("Lanes · clear")).toBeNull();
      cleanup();

      // Part B & C: ContextFreshnessDocsPanel + SkillshareSettingsTab + SkillshareStatusPill
      let scanBody: Record<string, unknown> | null = null;
      let skillPutBody: Record<string, unknown> | null = null;

      const freshnessOverview: ContextFreshnessOverview = {
        summary: {
          fresh: 0,
          stale: 1,
          broken: 0,
          rulesOverBudget: 0,
        },
        docs: [
          {
            id: "doc-1",
            teamId,
            repoId,
            docPath: "CLAUDE.md",
            docKind: "rules",
            verifiedAtCommitSha: "abc1111",
            latestCommitSha: "def2222",
            status: "stale",
            lineCount: 10,
            lineBudget: 150,
            rulesOverBudget: false,
            watchedSymbols: [],
            driftReasons: ["referenced path changed"],
            syncBranchName: "",
            lastCheckedAt: "2026-12-10T00:00:00Z",
            createdAt: "2026-12-10T00:00:00Z",
            updatedAt: "2026-12-10T00:00:00Z",
          },
        ],
        distillations: [],
      };
      const skillConfig: SkillshareConfig = {
        teamId,
        repoId,
        sourceDir: ".hymn/skills",
        targets: ["claude_code", "codex"],
        rulesReadonlyLocked: true,
        manifest: { skills: [], hooks: [], mcpDeclarations: [] },
        lastAuditStatus: "passed",
        lastAuditFindings: [],
        lastSyncedCommitSha: "abc1111",
        configured: true,
        updatedAt: "2026-12-10T00:00:00Z",
      };

      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
          const url = requestUrl(input);
          const method = requestMethod(input, init);
          if (url.endsWith(`/context-freshness`) && method === "GET") {
            return jsonResponse(freshnessOverview);
          }
          if (url.endsWith(`/context-freshness/scan`) && method === "POST") {
            scanBody = await readRequestJson(input, init);
            return jsonResponse(freshnessOverview);
          }
          if (url.includes(`/context-freshness/docs/`) && url.endsWith(`/sync`)) {
            return jsonResponse({
              doc: freshnessOverview.docs[0],
              syncBranchName: "docs/freshness-sync",
              branchCreated,
              rulesUnlockedForBranch: branchCreated,
              message: branchCreated ? "Branch created" : "Synced without branch",
            });
          }
          if (url.endsWith(`/skillshare/config`) && method === "GET") {
            return jsonResponse(skillConfig);
          }
          if (url.endsWith(`/skillshare/config`) && method === "PUT") {
            skillPutBody = await readRequestJson(input, init);
            return jsonResponse(skillConfig);
          }
          if (url.endsWith(`/skillshare/audits`) && method === "GET") {
            return jsonResponse({ items: [] });
          }
          if (url.endsWith(`/skillshare/sync`) && method === "POST") {
            return jsonResponse({ config: skillConfig, message: syncMsg });
          }
          return jsonResponse({ items: [] });
        }),
      );

      render(
        <QueryClientProvider client={makeClient()}>
          <ContextFreshnessDocsPanel teamId={teamId} />
        </QueryClientProvider>,
      );

      await waitFor(() => {
        expect(screen.getByText("CLAUDE.md")).toBeTruthy();
      });
      fireEvent.click(screen.getByRole("button", { name: "Scan Freshness" }));
      fireEvent.change(screen.getByLabelText("Scan markdown content"), {
        target: { value: `# Context ${rng.alphaNum(5)}` },
      });
      fireEvent.click(screen.getByRole("button", { name: "Run Scan" }));
      await waitFor(() => {
        expect(scanBody).not.toBeNull();
      });
      const scannedDocs = getRecordArray(scanBody, "docs");
      expect(scannedDocs[0]?.["repoId"]).toBe(repoId);

      fireEvent.click(screen.getByRole("button", { name: "Sync Freshness" }));
      await waitFor(() => {
        expect(
          screen.getByText(new RegExp(`branchCreated=${String(branchCreated)}`)),
        ).toBeTruthy();
      });

      cleanup();
      render(
        <QueryClientProvider client={makeClient()}>
          <SkillshareSettingsTab teamId={teamId} />
          <SkillshareStatusPill teamId={teamId} />
        </QueryClientProvider>,
      );
      await waitFor(() => {
        expect(
          screen.getByRole<HTMLButtonElement>("button", {
            name: "Save Skillshare Config",
          }),
        ).toBeTruthy();
      });
      fireEvent.click(screen.getByRole("button", { name: "Save Skillshare Config" }));
      await waitFor(() => {
        expect(skillPutBody).not.toBeNull();
      });
      expect(skillPutBody?.["repoId"]).toBe(repoId);

      fireEvent.click(
        screen.getByRole("button", { name: "Skillshare sync status" }),
      );
      fireEvent.click(
        await screen.findByRole("button", { name: "Sync Now" }),
      );
      await waitFor(() => {
        expect(screen.getByText(syncMsg)).toBeTruthy();
      });
    });
  });

  it("P34: TeamBotsSection allows non-owner governance manage and invalidates bot-jobs; BugDetailDrawer & BugCaptureModal gate launchDesk and invalidate triage", async () => {
    const teamId = "10101010-1010-4000-8000-000000000710";

    await forAllAsync(0xb0700034, 6, async (rng, trial) => {
      cleanup();
      const myDeskEnabled = trial % 2 === 0;
      const botMemberId = `90909090-9090-4000-8000-0000000007${String(trial)}1`;
      const bugId = `a1a1a1a1-a1a1-4000-8000-0000000007${String(trial)}1`;
      const botProfile: TeamBotProfile = {
        memberId: botMemberId,
        teamId,
        displayName: "Worker Bot",
        slug: "worker-bot",
        harnessType: "claude_code",
        modelId: "claude-sonnet-4",
        status: "idle",
        monthlyBudgetCents: 0,
        egressAllowlist: [],
        rulesReadonlyLocked: true,
        maxConcurrentJobs: 1,
        runningJobCount: 0,
        queuedJobCount: 0,
        monthSpendCents: 0,
        createdAt: "2026-12-10T00:00:00Z",
        updatedAt: "2026-12-10T00:00:00Z",
      };
      const bugDetail: BugReport = {
        id: bugId,
        teamId,
        taskId: `b2b2b2b2-b2b2-4000-8000-0000000007${String(trial)}1`,
        taskSeqNumber: 12,
        taskTitle: "Checkout crash",
        taskDescription: "desc",
        taskStatus: "todo",
        taskPriority: "high",
        reporterMemberId: "20202020-2020-4000-8000-000000000710",
        reporterDisplayName: "Alice",
        previewUrl: "",
        branchName: "main",
        commitSha: "abc1234",
        viewport: "1280x720",
        userAgent: "vitest",
        reproSteps: "",
        screenshotDataUrl: "",
        annotationsJson: "[]",
        consoleErrorsJson: "[]",
        networkErrorsJson: "[]",
        replayEventsJson: "[]",
        replayDurationMs: 0,
        replayEventCount: 0,
        replaySummary: "",
        aiFixStatus: "none",
        aiFixHarness: "",
        aiFixBranch: "",
        aiFixPreviewUrl: "",
        aiFixPromptSummary: "",
        createdAt: "2026-12-10T00:00:00Z",
      };

      let postedLaunchDesk: unknown = null;
      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
          const url = requestUrl(input);
          const method = requestMethod(input, init);
          if (url.endsWith(`/bots`) && method === "GET") {
            return jsonResponse({ items: [botProfile] });
          }
          if (url.endsWith(`/bots/${botMemberId}`) && method === "DELETE") {
            return new Response(null, { status: 204 });
          }
          if (url.endsWith(`/bugs/${bugId}`) && method === "GET") {
            return jsonResponse(bugDetail);
          }
          if (url.endsWith(`/bugs/${bugId}/ai-fix`) && method === "POST") {
            const body = await readRequestJson(input, init);
            postedLaunchDesk = body["launchDesk"];
            return jsonResponse({ bug: { ...bugDetail, aiFixStatus: "queued" } });
          }
          if (url.endsWith(`/bugs`) && method === "POST") {
            return jsonResponse(bugDetail, 201);
          }
          return jsonResponse({ items: [] });
        }),
      );

      // Part A: TeamBotsSection non-owner with canManage=true invalidates ["bot-jobs", teamId]
      const qc = makeClient();
      const invSpy = vi.spyOn(qc, "invalidateQueries");
      render(
        <QueryClientProvider client={qc}>
          <TeamBotsSection teamId={teamId} isOwner={false} canManage />
        </QueryClientProvider>,
      );
      const delBtn = await screen.findByRole("button", {
        name: "Delete bot Worker Bot",
      });
      fireEvent.click(delBtn);
      await waitFor(() => {
        const keys = invSpy.mock.calls.map((c) => c[0]?.queryKey);
        expect(keys).toContainEqual(["bot-jobs", teamId]);
      });

      cleanup();

      // Part B: BugDetailDrawer sends launchDesk=false when myDeskEnabled=false
      render(
        <QueryClientProvider client={makeClient()}>
          <BugDetailDrawer
            open
            teamId={teamId}
            bugId={bugId}
            taskId={null}
            bugToAiFixEnabled
            myDeskEnabled={myDeskEnabled}
            onClose={vi.fn()}
          />
        </QueryClientProvider>,
      );
      fireEvent.click(
        await screen.findByRole("button", { name: "Hand off to AI Fix" }),
      );
      const deskCheck = screen.getByRole<HTMLInputElement>("checkbox");
      expect(deskCheck.disabled).toBe(!myDeskEnabled);
      expect(deskCheck.checked).toBe(myDeskEnabled);
      fireEvent.click(screen.getByRole("button", { name: "Dispatch AI Fix" }));
      await waitFor(() => {
        expect(postedLaunchDesk).toBe(myDeskEnabled);
      });

      cleanup();

      // Part C: BugCaptureModal invalidates ["team-triage", teamId]
      const qcCap = makeClient();
      const capSpy = vi.spyOn(qcCap, "invalidateQueries");
      render(
        <QueryClientProvider client={qcCap}>
          <BugCaptureModal
            open
            teamId={teamId}
            initialContext={{ branchName: "main" }}
            onClose={vi.fn()}
          />
        </QueryClientProvider>,
      );
      fireEvent.change(screen.getByLabelText("Summary"), {
        target: { value: `Bug ${rng.alphaNum(6)}` },
      });
      fireEvent.click(screen.getByRole("button", { name: "Submit Bug" }));
      await waitFor(() => {
        const keys = capSpy.mock.calls.map((c) => c[0]?.queryKey);
        expect(keys).toContainEqual(["team-triage", teamId]);
      });
    });
  });

  it("P35: ReplayPlayer never overwrites route with network URLs and QrCodeSvg honors encodable vs oversized boundary", () => {
    // Part A: ReplayPlayer (20 randomized sequences)
    forAll(0x7e910035, 20, (rng) => {
      cleanup();
      const pageRoute = `/app/${rng.alphaNum(5)}/${rng.alphaNum(4)}`;
      const extUrl = `https://api-${rng.alphaNum(6)}.internal.example/v1/call`;
      const netCount = rng.int(1, 5);
      const events: Array<Record<string, unknown>> = [
        {
          type: "snapshot",
          timestamp: 1000,
          data: { url: pageRoute, viewport: "1280x720" },
        },
      ];
      for (let i = 0; i < netCount; i += 1) {
        events.push({
          type: "network",
          timestamp: 1500 + i * 500,
          data: {
            method: rng.pick(["GET", "POST", "PUT"]),
            status: rng.pick([200, 403, 500]),
            url: `${extUrl}/${String(i)}`,
          },
        });
      }
      const endTs = String(1500 + netCount * 500);
      render(
        <ReplayPlayer
          replayEventsJson={JSON.stringify(events)}
          replayDurationMs={netCount * 500 + 1000}
          replayEventCount={events.length}
          replaySummary=""
        />,
      );
      fireEvent.change(
        screen.getByRole("slider", { name: "Replay timeline scrubber" }),
        { target: { value: endTs } },
      );
      expect(screen.getByText(pageRoute)).toBeTruthy();
      expect(screen.queryByText(extUrl)).toBeNull();
    });

    // Part B: QrCodeSvg boundary (<=271 bytes renders svg; >271 bytes renders explicit unavailable fallback)
    forAll(0x04c00035, 12, (rng, trial) => {
      cleanup();
      const fits = trial < 6;
      const payload = fits
        ? `https://p.hymn.test/${rng.alphaNum(rng.int(8, 200))}`
        : `https://p.hymn.test/${rng.alphaNum(rng.int(270, 500))}`;
      const view = render(<QrCodeSvg value={payload} label="Preview QR" />);
      if (fits) {
        expect(view.container.querySelector("svg")).not.toBeNull();
        expect(screen.getByRole("img", { name: "Preview QR" })).toBeTruthy();
      } else {
        expect(view.container.querySelector("svg")).toBeNull();
        expect(
          screen.getByRole("img", { name: "Preview QR unavailable" }),
        ).toBeTruthy();
        expect(screen.getByText("Too long")).toBeTruthy();
      }
    });
  });
});
