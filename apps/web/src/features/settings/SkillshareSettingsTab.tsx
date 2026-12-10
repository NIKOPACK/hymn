import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type SubmitEvent } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type {
  SkillshareAuditRun,
  SkillshareAuditRunStatus,
  SkillshareHookItem,
  SkillshareMCPDeclaration,
  SkillshareSkillItem,
  SkillshareTarget,
} from "../../api/types.ts";
import {
  LockIcon,
  PlusIcon,
  ShieldIcon,
  TrashIcon,
} from "../../shared/ui/Icons.tsx";

const TARGET_OPTIONS: ReadonlyArray<{ id: SkillshareTarget; label: string }> = [
  { id: "claude_code", label: "Claude Code" },
  { id: "codex", label: "Codex" },
  { id: "local_ide", label: "Local IDE" },
];

const AUDIT_RUN_DOT: Record<SkillshareAuditRunStatus, string> = {
  passed: "bg-emerald-400",
  warning: "bg-amber-400",
  blocked: "bg-red-400",
};

interface SkillshareDraft {
  sourceDir: string;
  targets: SkillshareTarget[];
  rulesReadonlyLocked: boolean;
  skills: SkillshareSkillItem[];
  hooks: SkillshareHookItem[];
  mcpDeclarations: SkillshareMCPDeclaration[];
}

function parseEnvLines(raw: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of raw.split("\n")) {
    const trimmed = line.trim();
    if (trimmed === "" || !trimmed.includes("=")) {
      continue;
    }
    const idx = trimmed.indexOf("=");
    const k = trimmed.slice(0, idx).trim();
    const v = trimmed.slice(idx + 1).trim();
    if (k !== "") {
      out[k] = v;
    }
  }
  return out;
}

interface SkillshareSettingsTabProps {
  teamId: string;
}

export function SkillshareSettingsTab({ teamId }: SkillshareSettingsTabProps) {
  const queryClient = useQueryClient();
  const [draft, setDraft] = useState<SkillshareDraft | null>(null);
  const [saveErr, setSaveErr] = useState<string | null>(null);
  const [saveMsg, setSaveMsg] = useState<string | null>(null);

  const [newSkillName, setNewSkillName] = useState("");
  const [newSkillPath, setNewSkillPath] = useState(
    ".skillshare/skills/review/SKILL.md",
  );
  const [newSkillContent, setNewSkillContent] = useState("");
  const [newSkillSourceUrl, setNewSkillSourceUrl] = useState("");

  const [newHookName, setNewHookName] = useState("");
  const [newHookEvent, setNewHookEvent] = useState("PreToolUse");
  const [newHookCommand, setNewHookCommand] = useState("");

  const [newMcpName, setNewMcpName] = useState("");
  const [newMcpCommand, setNewMcpCommand] = useState("");
  const [newMcpUrl, setNewMcpUrl] = useState("");
  const [newMcpEnvLines, setNewMcpEnvLines] = useState(
    "HYMN_MCP_TOKEN=${HYMN_MCP_TOKEN}",
  );

  const [auditSourceLabel, setAuditSourceLabel] = useState("external-skill");
  const [auditRawText, setAuditRawText] = useState("");
  const [auditErr, setAuditErr] = useState<string | null>(null);
  const [latestAudit, setLatestAudit] = useState<SkillshareAuditRun | null>(
    null,
  );

  const configQuery = useQuery({
    queryKey: ["skillshare-config", teamId],
    queryFn: async () => {
      const res = await apiClient.GET(
        "/api/v1/teams/{teamId}/skillshare/config",
        {
          params: { path: { teamId } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load Skillshare config"),
        );
      }
      return res.data;
    },
  });

  const auditsQuery = useQuery({
    queryKey: ["skillshare-audits", teamId],
    queryFn: async () => {
      const res = await apiClient.GET(
        "/api/v1/teams/{teamId}/skillshare/audits",
        {
          params: { path: { teamId } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load audit runs"),
        );
      }
      return res.data.items;
    },
  });

  const baseDraft: SkillshareDraft = {
    sourceDir: configQuery.data?.sourceDir ?? ".skillshare",
    targets: configQuery.data?.targets ?? ["claude_code", "codex", "local_ide"],
    rulesReadonlyLocked: configQuery.data?.rulesReadonlyLocked ?? true,
    skills: configQuery.data?.manifest.skills ?? [],
    hooks: configQuery.data?.manifest.hooks ?? [],
    mcpDeclarations: configQuery.data?.manifest.mcpDeclarations ?? [],
  };

  const activeDraft = draft ?? baseDraft;

  const updateDraft = (patch: Partial<SkillshareDraft>) => {
    setDraft({
      ...activeDraft,
      ...patch,
    });
  };

  const saveConfigMutation = useMutation({
    mutationFn: async () => {
      const res = await apiClient.PUT(
        "/api/v1/teams/{teamId}/skillshare/config",
        {
          params: { path: { teamId } },
          body: {
            ...(configQuery.data?.repoId !== undefined &&
            configQuery.data.repoId !== ""
              ? { repoId: configQuery.data.repoId }
              : {}),
            sourceDir: activeDraft.sourceDir.trim(),
            targets: activeDraft.targets,
            rulesReadonlyLocked: activeDraft.rulesReadonlyLocked,
            manifest: {
              skills: activeDraft.skills,
              hooks: activeDraft.hooks,
              mcpDeclarations: activeDraft.mcpDeclarations,
            },
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to save Skillshare config"),
        );
      }
      return res.data;
    },
    onSuccess: (data) => {
      setSaveErr(null);
      setSaveMsg("Skillshare config audited and saved");
      setDraft(null);
      queryClient.setQueryData(["skillshare-config", teamId], data);
      void queryClient.invalidateQueries({
        queryKey: ["skillshare-audits", teamId],
      });
    },
    onError: (err) => {
      setSaveMsg(null);
      setSaveErr(
        extractApiErrorMessage(err, "Failed to save Skillshare config"),
      );
      void queryClient.invalidateQueries({
        queryKey: ["skillshare-audits", teamId],
      });
    },
  });

  const runAuditMutation = useMutation({
    mutationFn: async () => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/skillshare/audit",
        {
          params: { path: { teamId } },
          body: {
            sourceLabel: auditSourceLabel.trim() || "external-skill",
            rawExternalText: auditRawText,
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Security audit failed"),
        );
      }
      return res.data;
    },
    onSuccess: (run) => {
      setAuditErr(null);
      setLatestAudit(run);
      void queryClient.invalidateQueries({
        queryKey: ["skillshare-audits", teamId],
      });
    },
    onError: (err) => {
      setAuditErr(extractApiErrorMessage(err, "Security audit failed"));
    },
  });

  const handleSaveSubmit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (activeDraft.targets.length === 0) {
      setSaveErr("Select at least one sync target");
      return;
    }
    saveConfigMutation.mutate();
  };

  const handleAuditSubmit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    runAuditMutation.mutate();
  };

  if (configQuery.isPending) {
    return <p className="text-xs text-zinc-400">Loading Skillshare config...</p>;
  }

  if (configQuery.isError) {
    return (
      <p role="alert" className="text-xs text-red-400">
        {extractApiErrorMessage(
          configQuery.error,
          "Failed to load Skillshare config",
        )}
      </p>
    );
  }

  return (
    <div className="space-y-6 text-xs">
      <form className="space-y-4" onSubmit={handleSaveSubmit}>
        <div className="flex items-center justify-between border-b border-zinc-800/70 pb-2">
          <div>
            <h3 className="text-[13px] font-medium text-zinc-100">
              Skillshare Sync Configuration (F1.6)
            </h3>
            <p className="mt-0.5 text-[11px] text-zinc-500">
              Zero-secret .skillshare manifest synced to Claude Code, Codex, and
              Local IDE.
            </p>
          </div>
          <ShieldIcon className="h-4 w-4 text-zinc-400" />
        </div>

        <div>
          <label htmlFor="ss-source-dir" className="block text-zinc-400">
            Repository source directory
          </label>
          <input
            id="ss-source-dir"
            value={activeDraft.sourceDir}
            onChange={(e) => {
              updateDraft({ sourceDir: e.target.value });
            }}
            placeholder=".skillshare"
            className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
          />
        </div>

        <div>
          <span className="block text-zinc-400">Sync targets</span>
          <div className="mt-1 grid grid-cols-3 gap-1.5">
            {TARGET_OPTIONS.map((opt) => {
              const active = activeDraft.targets.includes(opt.id);
              return (
                <button
                  key={opt.id}
                  type="button"
                  aria-pressed={active}
                  onClick={() => {
                    const next = active
                      ? activeDraft.targets.filter((t) => t !== opt.id)
                      : [...activeDraft.targets, opt.id];
                    updateDraft({ targets: next });
                  }}
                  className={`border px-2 py-1.5 font-mono text-[11px] ${
                    active
                      ? "border-zinc-500 bg-zinc-800 text-zinc-100"
                      : "border-zinc-800 bg-zinc-950 text-zinc-500 hover:text-zinc-300"
                  }`}
                >
                  {opt.label}
                </button>
              );
            })}
          </div>
        </div>

        <label className="flex items-center gap-2 border border-zinc-800/80 bg-zinc-900/20 px-2.5 py-2 text-zinc-300">
          <input
            type="checkbox"
            checked={activeDraft.rulesReadonlyLocked}
            onChange={(e) => {
              updateDraft({ rulesReadonlyLocked: e.target.checked });
            }}
          />
          <LockIcon className="h-3.5 w-3.5 text-zinc-400" />
          <span>
            Lock CLAUDE.md, AGENTS.md, and .skillshare/ read-only during tasks
          </span>
        </label>

        <div className="space-y-2 border border-zinc-800/80 bg-zinc-900/20 p-3">
          <div className="flex items-center justify-between text-zinc-300">
            <span>Skills ({String(activeDraft.skills.length)})</span>
          </div>
          {activeDraft.skills.length > 0 && (
            <ul className="divide-y divide-zinc-900 border border-zinc-800/70">
              {activeDraft.skills.map((sk, idx) => (
                <li
                  key={`${sk.name}-${String(idx)}`}
                  className="flex items-center justify-between px-2 py-1.5"
                >
                  <div className="min-w-0">
                    <span className="font-medium text-zinc-200">{sk.name}</span>{" "}
                    <span className="font-mono text-[11px] text-zinc-500">
                      {sk.path}
                    </span>
                  </div>
                  <button
                    type="button"
                    aria-label={`Remove skill ${sk.name}`}
                    onClick={() => {
                      updateDraft({
                        skills: activeDraft.skills.filter((_, i) => i !== idx),
                      });
                    }}
                    className="text-zinc-500 hover:text-red-300"
                  >
                    <TrashIcon className="h-3.5 w-3.5" />
                  </button>
                </li>
              ))}
            </ul>
          )}
          <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
            <input
              aria-label="New skill name"
              value={newSkillName}
              onChange={(e) => {
                setNewSkillName(e.target.value);
              }}
              placeholder="go-review"
              className="border border-zinc-800 bg-zinc-950 px-2 py-1 text-zinc-100"
            />
            <input
              aria-label="New skill path"
              value={newSkillPath}
              onChange={(e) => {
                setNewSkillPath(e.target.value);
              }}
              placeholder=".skillshare/skills/review/SKILL.md"
              className="border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100"
            />
          </div>
          <input
            aria-label="New skill source URL"
            value={newSkillSourceUrl}
            onChange={(e) => {
              setNewSkillSourceUrl(e.target.value);
            }}
            placeholder="Optional pinned source URL"
            className="w-full border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100"
          />
          <textarea
            aria-label="New skill content"
            rows={2}
            value={newSkillContent}
            onChange={(e) => {
              setNewSkillContent(e.target.value);
            }}
            placeholder="Skill instructions (markdown)"
            className="w-full border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100"
          />
          <button
            type="button"
            onClick={() => {
              if (newSkillName.trim() === "" || newSkillPath.trim() === "") {
                return;
              }
              updateDraft({
                skills: [
                  ...activeDraft.skills,
                  {
                    name: newSkillName.trim(),
                    path: newSkillPath.trim(),
                    content: newSkillContent,
                    ...(newSkillSourceUrl.trim() !== ""
                      ? { sourceUrl: newSkillSourceUrl.trim() }
                      : {}),
                  },
                ],
              });
              setNewSkillName("");
              setNewSkillContent("");
              setNewSkillSourceUrl("");
            }}
            className="inline-flex items-center gap-1 border border-zinc-800 px-2 py-1 text-zinc-300 hover:bg-zinc-900"
          >
            <PlusIcon className="h-3 w-3" />
            <span>Add Skill</span>
          </button>
        </div>

        <div className="space-y-2 border border-zinc-800/80 bg-zinc-900/20 p-3">
          <div className="text-zinc-300">
            Hooks ({String(activeDraft.hooks.length)})
          </div>
          {activeDraft.hooks.length > 0 && (
            <ul className="divide-y divide-zinc-900 border border-zinc-800/70">
              {activeDraft.hooks.map((hk, idx) => (
                <li
                  key={`${hk.name}-${String(idx)}`}
                  className="flex items-center justify-between px-2 py-1.5"
                >
                  <span className="font-mono text-[11px] text-zinc-300">
                    {hk.name} ({hk.event}): {hk.command}
                  </span>
                  <button
                    type="button"
                    aria-label={`Remove hook ${hk.name}`}
                    onClick={() => {
                      updateDraft({
                        hooks: activeDraft.hooks.filter((_, i) => i !== idx),
                      });
                    }}
                    className="text-zinc-500 hover:text-red-300"
                  >
                    <TrashIcon className="h-3.5 w-3.5" />
                  </button>
                </li>
              ))}
            </ul>
          )}
          <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-3">
            <input
              aria-label="New hook name"
              value={newHookName}
              onChange={(e) => {
                setNewHookName(e.target.value);
              }}
              placeholder="gofmt"
              className="border border-zinc-800 bg-zinc-950 px-2 py-1 text-zinc-100"
            />
            <input
              aria-label="New hook event"
              value={newHookEvent}
              onChange={(e) => {
                setNewHookEvent(e.target.value);
              }}
              placeholder="PreToolUse"
              className="border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100"
            />
            <input
              aria-label="New hook command"
              value={newHookCommand}
              onChange={(e) => {
                setNewHookCommand(e.target.value);
              }}
              placeholder="gofmt -l ."
              className="border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100"
            />
          </div>
          <button
            type="button"
            onClick={() => {
              if (newHookName.trim() === "" || newHookCommand.trim() === "") {
                return;
              }
              updateDraft({
                hooks: [
                  ...activeDraft.hooks,
                  {
                    name: newHookName.trim(),
                    event: newHookEvent.trim() || "PreToolUse",
                    command: newHookCommand.trim(),
                  },
                ],
              });
              setNewHookName("");
              setNewHookCommand("");
            }}
            className="inline-flex items-center gap-1 border border-zinc-800 px-2 py-1 text-zinc-300 hover:bg-zinc-900"
          >
            <PlusIcon className="h-3 w-3" />
            <span>Add Hook</span>
          </button>
        </div>

        <div className="space-y-2 border border-zinc-800/80 bg-zinc-900/20 p-3">
          <div className="text-zinc-300">
            Zero-Secret MCP Declarations (
            {String(activeDraft.mcpDeclarations.length)})
          </div>
          {activeDraft.mcpDeclarations.length > 0 && (
            <ul className="divide-y divide-zinc-900 border border-zinc-800/70">
              {activeDraft.mcpDeclarations.map((mcp, idx) => (
                <li
                  key={`${mcp.name}-${String(idx)}`}
                  className="flex items-center justify-between px-2 py-1.5"
                >
                  <span className="font-mono text-[11px] text-zinc-300">
                    {mcp.name}
                    {mcp.command !== undefined && mcp.command !== ""
                      ? ` · ${mcp.command}`
                      : mcp.url !== undefined && mcp.url !== ""
                        ? ` · ${mcp.url}`
                        : ""}
                  </span>
                  <button
                    type="button"
                    aria-label={`Remove MCP ${mcp.name}`}
                    onClick={() => {
                      updateDraft({
                        mcpDeclarations: activeDraft.mcpDeclarations.filter(
                          (_, i) => i !== idx,
                        ),
                      });
                    }}
                    className="text-zinc-500 hover:text-red-300"
                  >
                    <TrashIcon className="h-3.5 w-3.5" />
                  </button>
                </li>
              ))}
            </ul>
          )}
          <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-3">
            <input
              aria-label="New MCP name"
              value={newMcpName}
              onChange={(e) => {
                setNewMcpName(e.target.value);
              }}
              placeholder="hymn-sql-proxy"
              className="border border-zinc-800 bg-zinc-950 px-2 py-1 text-zinc-100"
            />
            <input
              aria-label="New MCP command"
              value={newMcpCommand}
              onChange={(e) => {
                setNewMcpCommand(e.target.value);
              }}
              placeholder="hymn-mcp-sql"
              className="border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100"
            />
            <input
              aria-label="New MCP URL"
              value={newMcpUrl}
              onChange={(e) => {
                setNewMcpUrl(e.target.value);
              }}
              placeholder="https://proxy.example/mcp"
              className="border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100"
            />
          </div>
          <textarea
            aria-label="New MCP env placeholders"
            rows={2}
            value={newMcpEnvLines}
            onChange={(e) => {
              setNewMcpEnvLines(e.target.value);
            }}
            placeholder="KEY=${VAR_NAME}"
            className="w-full border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100"
          />
          <button
            type="button"
            onClick={() => {
              if (newMcpName.trim() === "") {
                return;
              }
              const parsedEnv = parseEnvLines(newMcpEnvLines);
              updateDraft({
                mcpDeclarations: [
                  ...activeDraft.mcpDeclarations,
                  {
                    name: newMcpName.trim(),
                    ...(newMcpCommand.trim() !== ""
                      ? { command: newMcpCommand.trim() }
                      : {}),
                    ...(newMcpUrl.trim() !== ""
                      ? { url: newMcpUrl.trim() }
                      : {}),
                    ...(Object.keys(parsedEnv).length > 0
                      ? { env: parsedEnv }
                      : {}),
                  },
                ],
              });
              setNewMcpName("");
              setNewMcpCommand("");
              setNewMcpUrl("");
            }}
            className="inline-flex items-center gap-1 border border-zinc-800 px-2 py-1 text-zinc-300 hover:bg-zinc-900"
          >
            <PlusIcon className="h-3 w-3" />
            <span>Add MCP</span>
          </button>
        </div>

        {saveErr !== null && (
          <p
            role="alert"
            className="border border-red-900/70 bg-red-950/30 px-2.5 py-1.5 text-red-300"
          >
            {saveErr}
          </p>
        )}
        {saveMsg !== null && <p className="text-emerald-400">{saveMsg}</p>}

        <div className="flex justify-end">
          <button
            type="submit"
            disabled={saveConfigMutation.isPending}
            className="border border-zinc-700 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
          >
            {saveConfigMutation.isPending
              ? "Auditing & Saving..."
              : "Save Skillshare Config"}
          </button>
        </div>
      </form>

      <section className="space-y-3 border-t border-zinc-800/80 pt-4">
        <h3 className="text-[13px] font-medium text-zinc-100">
          External Skill Security Audit
        </h3>
        <form className="space-y-2" onSubmit={handleAuditSubmit}>
          <input
            aria-label="Audit source label"
            value={auditSourceLabel}
            onChange={(e) => {
              setAuditSourceLabel(e.target.value);
            }}
            placeholder="github.com/org/skill"
            className="w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
          />
          <textarea
            aria-label="External skill content to audit"
            rows={3}
            value={auditRawText}
            onChange={(e) => {
              setAuditRawText(e.target.value);
            }}
            placeholder="Paste external SKILL.md, hook, or MCP snippet to scan for secret leaks, prompt injection, or exfiltration..."
            className="w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
          />
          {auditErr !== null && (
            <p role="alert" className="text-red-400">
              {auditErr}
            </p>
          )}
          <div className="flex justify-end">
            <button
              type="submit"
              disabled={runAuditMutation.isPending}
              className="border border-zinc-700 px-3 py-1.5 text-zinc-200 hover:bg-zinc-900 disabled:opacity-50"
            >
              {runAuditMutation.isPending
                ? "Auditing..."
                : "Run Security Audit"}
            </button>
          </div>
        </form>

        {latestAudit !== null && (
          <div className="space-y-1.5 border border-zinc-800 bg-zinc-900/30 p-2.5">
            <div className="flex items-center justify-between font-mono text-[11px]">
              <span className="inline-flex items-center gap-1.5 text-zinc-100">
                <span
                  className={`h-1.5 w-1.5 rounded-full ${AUDIT_RUN_DOT[latestAudit.status]}`}
                />
                {latestAudit.sourceLabel} · {latestAudit.status}
              </span>
              <span className="text-zinc-400">
                {String(latestAudit.blockedCount)} blocked ·{" "}
                {String(latestAudit.warningCount)} warn
              </span>
            </div>
            {latestAudit.findings.map((f, idx) => (
              <p
                key={`latest-${f.category}-${String(idx)}`}
                className={`text-[11px] ${
                  f.severity === "block" ? "text-red-300" : "text-amber-300"
                }`}
              >
                [{f.severity}] {f.category}: {f.message}
              </p>
            ))}
          </div>
        )}
      </section>

      <section className="space-y-2 border-t border-zinc-800/80 pt-4">
        <div className="flex items-center justify-between text-zinc-300">
          <span>Recent Security Audits</span>
          <span className="font-mono text-zinc-500">
            {String(auditsQuery.data?.length ?? 0)}
          </span>
        </div>
        {auditsQuery.isPending ? (
          <p className="text-zinc-500">Loading audit history...</p>
        ) : auditsQuery.isError ? (
          <p role="alert" className="text-red-400">
            {extractApiErrorMessage(
              auditsQuery.error,
              "Failed to load audit runs",
            )}
          </p>
        ) : auditsQuery.data.length === 0 ? (
          <p className="text-zinc-500">No security audits recorded yet.</p>
        ) : (
          <ul className="divide-y divide-zinc-900 border border-zinc-800/80">
            {auditsQuery.data.map((run) => (
              <li key={run.id} className="space-y-1 px-2.5 py-2 text-[11px]">
                <div className="flex items-center justify-between font-mono">
                  <span className="inline-flex items-center gap-1.5 text-zinc-200">
                    <span
                      className={`h-1.5 w-1.5 rounded-full ${AUDIT_RUN_DOT[run.status]}`}
                    />
                    {run.sourceLabel}
                  </span>
                  <span className="text-zinc-400">
                    {run.status} ({String(run.blockedCount)}b /{" "}
                    {String(run.warningCount)}w)
                  </span>
                </div>
                {run.findings.slice(0, 2).map((f, idx) => (
                  <p key={`${run.id}-${String(idx)}`} className="text-zinc-400">
                    {f.severity}: {f.message}
                  </p>
                ))}
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  );
}
