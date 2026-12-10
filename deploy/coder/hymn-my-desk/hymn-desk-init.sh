#!/usr/bin/env bash
set -euo pipefail

POLICY="${CREDENTIAL_MOUNT_POLICY:-per_member_volume}"
BYOS_DIR="/var/lib/hymn/byos-credentials"
T3_PORT="${T3_PORT:-3773}"
LOG_DIR="${HYMN_LOG_DIR:-/home/coder/.hymn}"
# Docker recreates /dev/shm on start. Home and its logs survive a workspace restart.
PID_DIR="/dev/shm/hymn-${UID}"
WORKSPACE_DIR="${HYMN_WORKSPACE_DIR:-/home/coder/workspace}"
export HYMN_LOG_DIR="${LOG_DIR}"
export HYMN_WORKSPACE_DIR="${WORKSPACE_DIR}"
mkdir -p "${LOG_DIR}" "${WORKSPACE_DIR}"
mkdir -p -m 0700 "${PID_DIR}"

setup_byos_links() {
  if [[ ! -d "${BYOS_DIR}" ]] || [[ ! -w "${BYOS_DIR}" ]]; then
    echo "error: BYOS policy ${POLICY} requires writable credential volume at ${BYOS_DIR}" >&2
    exit 1
  fi
  mkdir -p "${BYOS_DIR}/claude" "${BYOS_DIR}/codex" "${BYOS_DIR}/run"
  rm -rf /home/coder/.claude /home/coder/.codex
  ln -s "${BYOS_DIR}/claude" /home/coder/.claude
  ln -s "${BYOS_DIR}/codex" /home/coder/.codex

  if [[ "${POLICY}" == "team_shared_locked_volume" ]]; then
    LOCK_PATH="${HYMN_CREDENTIAL_LOCK_FILE:-/var/run/hymn/byos-oauth.lock}"
    mkdir -p "$(dirname "${LOCK_PATH}")"
  fi
}

setup_gateway_isolation() {
  export T3_ALLOW_DIRECT_LOGIN="false"
  rm -rf /home/coder/.claude /home/coder/.codex
  if [[ -z "${ANTHROPIC_BASE_URL:-}" && -z "${OPENAI_BASE_URL:-}" ]]; then
    echo "error: gateway_virtual_key_only requires ANTHROPIC_BASE_URL or OPENAI_BASE_URL" >&2
    exit 1
  fi
  if [[ -z "${LITELLM_VIRTUAL_KEY:-}" ]]; then
    if [[ "${HYMN_LOCAL_LLM_ENABLED:-}" == true && "${HYMN_LOCAL_LLM_AIR_GAPPED_FALLBACK:-}" == true &&
          "${HYMN_AIR_GAPPED_FALLBACK_ACTIVE:-}" == true && -n "${HYMN_LOCAL_LLM_BASE_URL:-}" &&
          "${OPENAI_BASE_URL:-}" == "${HYMN_LOCAL_LLM_BASE_URL}" && "${ANTHROPIC_BASE_URL:-}" == "${HYMN_LOCAL_LLM_BASE_URL}" ]]; then
      return
    fi
    echo "error: gateway_virtual_key_only requires LITELLM_VIRTUAL_KEY" >&2
    exit 1
  fi
}

case "${POLICY}" in
  per_member_volume|team_shared_locked_volume)
    setup_byos_links
    ;;
  gateway_virtual_key_only)
    setup_gateway_isolation
    ;;
  *)
    echo "error: unsupported CREDENTIAL_MOUNT_POLICY=${POLICY}" >&2
    exit 1
    ;;
esac

if [[ -n "${REPO_URL:-}" ]] && [[ -z "$(ls -A "${WORKSPACE_DIR}" 2>/dev/null)" ]]; then
  BRANCH_NAME="${BRANCH:-${HYMN_BRANCH:-main}}"
  git clone --branch "${BRANCH_NAME}" "${REPO_URL}" "${WORKSPACE_DIR}" || git clone "${REPO_URL}" "${WORKSPACE_DIR}"
fi

# Apply workspace blueprint recipe (shared cache symlinks, language stacks, exposed ports, AI tool toggles).
node - <<'EOF'
const fs = require("node:fs");
const path = require("node:path");

const logDir = process.env.HYMN_LOG_DIR || "/home/coder/.hymn";
const sharedRoot = "/var/cache/hymn-shared";
const forbiddenSegs = new Set([".ssh", ".claude", ".codex", ".env", ".netrc", ".hymn", ".git", ".bashrc", ".profile", ".bash_profile", ".zshrc"]);

const ensureNoSymlinkAncestors = (baseDir, targetPath) => {
  const realBase = fs.realpathSync(baseDir);
  const rel = path.posix.relative(baseDir, targetPath);
  if (!rel || rel.startsWith("..") || path.posix.isAbsolute(rel)) return false;
  const segments = rel.split("/").filter(Boolean);
  let cur = baseDir;
  for (let i = 0; i < segments.length - 1; i++) {
    cur = path.posix.join(cur, segments[i]);
    try {
      const st = fs.lstatSync(cur);
      if (st.isSymbolicLink() || !st.isDirectory()) return false;
    } catch (e) {
      if (e && e.code === "ENOENT") {
        fs.mkdirSync(cur, { mode: 0o755 });
      } else {
        return false;
      }
    }
    const realCur = fs.realpathSync(cur);
    if (realCur !== realBase && !realCur.startsWith(realBase + "/")) return false;
  }
  return true;
};

const resolveSafeCacheTarget = (raw) => {
  const normalized = String(raw || "").trim().replace(/\\/g, "/");
  if (!normalized || normalized.includes("..")) return null;
  let target = null;
  if (normalized.startsWith("/")) {
    const cleanAbs = path.posix.normalize(normalized);
    if (cleanAbs.startsWith("/home/coder/") && cleanAbs !== "/home/coder") {
      target = cleanAbs;
    } else if (cleanAbs.startsWith("/cache/") && cleanAbs !== "/cache") {
      const sub = cleanAbs.slice("/cache/".length).replace(/^\/+/, "");
      if (!sub) return null;
      const mapped = path.posix.resolve("/home/coder/.hymn-cache", sub);
      if (!mapped.startsWith("/home/coder/.hymn-cache/")) return null;
      target = mapped;
    } else {
      return null;
    }
  } else {
    const mapped = path.posix.resolve("/home/coder", normalized);
    if (!mapped.startsWith("/home/coder/") || mapped === "/home/coder") return null;
    target = mapped;
  }
  const segs = target.split("/").filter(Boolean);
  if (segs.some((seg) => forbiddenSegs.has(seg.toLowerCase()) || seg.toLowerCase().startsWith(".env."))) {
    return null;
  }
  return target;
};

const stacks = (process.env.HYMN_BLUEPRINT_LANGUAGE_STACKS || "").split(",").map((s) => s.trim()).filter(Boolean);
const exposedPorts = (process.env.HYMN_BLUEPRINT_EXPOSED_PORTS || "").split(",").map((s) => Number(s.trim())).filter((n) => Number.isInteger(n) && n >= 1024 && n <= 65535);
const cachePaths = (process.env.HYMN_BLUEPRINT_SHARED_CACHE_PATHS || "").split(",").map((s) => s.trim()).filter(Boolean);

let aiTools = { t3Code: true, claudeCode: true, codex: true, skillshare: process.env.HYMN_ENABLE_SKILLSHARE === "true" };
if ((process.env.HYMN_BLUEPRINT_AI_TOOLS || "").trim()) {
  try {
    aiTools = { ...aiTools, ...JSON.parse(process.env.HYMN_BLUEPRINT_AI_TOOLS) };
  } catch (e) {}
}

const appliedCacheLinks = [];
if (fs.existsSync(sharedRoot)) {
  for (const rawPath of cachePaths) {
    const target = resolveSafeCacheTarget(rawPath);
    if (!target) continue;
    const slug = target.replace(/^\/home\/coder\//, "").replace(/[^a-zA-Z0-9._-]+/g, "_");
    const sharedDir = path.posix.join(sharedRoot, slug);
    try {
      if (!ensureNoSymlinkAncestors("/home/coder", target)) continue;
      fs.mkdirSync(sharedDir, { recursive: true });
      let linkApplied = false;
      let skipLink = false;
      try {
        const stat = fs.lstatSync(target);
        if (stat.isSymbolicLink()) {
          skipLink = true;
          linkApplied = fs.readlinkSync(target) === sharedDir;
        } else if (stat.isDirectory() && fs.readdirSync(target).length === 0) {
          fs.rmdirSync(target);
        } else {
          skipLink = true;
        }
      } catch (e) {}
      if (!skipLink) {
        fs.symlinkSync(sharedDir, target);
        linkApplied = true;
      }
      if (linkApplied) {
        appliedCacheLinks.push({ source: rawPath, target, sharedDir });
      }
    } catch (e) {}
  }
}

fs.writeFileSync(path.posix.join(logDir, "blueprint.json"), JSON.stringify({
  preset: process.env.HYMN_BLUEPRINT_PRESET || "",
  languageStacks: stacks,
  exposedPorts,
  aiTools,
  sharedCachePaths: cachePaths,
  appliedCacheLinks,
}, null, 2));

// Control-plane HYMN_ENABLE_SKILLSHARE=true is a hard prerequisite; blueprint may opt out (false) but never bypass false->true.
const skillshareEnabled = process.env.HYMN_ENABLE_SKILLSHARE === "true" && aiTools.skillshare !== false;
const envLines = [
  `HYMN_ENABLE_T3_CODE=${aiTools.t3Code === false ? "false" : "true"}`,
  `HYMN_ENABLE_CLAUDE_CODE=${aiTools.claudeCode === false ? "false" : "true"}`,
  `HYMN_ENABLE_CODEX=${aiTools.codex === false ? "false" : "true"}`,
  `HYMN_ENABLE_SKILLSHARE=${skillshareEnabled ? "true" : "false"}`,
];
fs.writeFileSync(path.posix.join(logDir, "blueprint.env"), envLines.join("\n") + "\n");
EOF

if [[ -f "${LOG_DIR}/blueprint.env" ]]; then
  set -a
  # shellcheck disable=SC1090
  source "${LOG_DIR}/blueprint.env"
  set +a
fi

# Restore workspace handoff snapshot bundle idempotently on first clone boot.
SNAPSHOT_ID="${HYMN_CLONED_FROM_SNAPSHOT_ID:-}"
RESTORE_MARKER="${LOG_DIR}/snapshot-${SNAPSHOT_ID}.restored"
if [[ -n "${SNAPSHOT_ID}" ]] && [[ ! -f "${RESTORE_MARKER}" ]]; then
  node - <<'EOF'
const fs = require("node:fs");
const path = require("node:path");
const zlib = require("node:zlib");
const { execFileSync } = require("node:child_process");

const logDir = process.env.HYMN_LOG_DIR || "/home/coder/.hymn";
const wsDir = process.env.HYMN_WORKSPACE_DIR || "/home/coder/workspace";
const snapshotId = process.env.HYMN_CLONED_FROM_SNAPSHOT_ID || "";
const bundleB64 = (process.env.HYMN_SNAPSHOT_BUNDLE_B64 || "").trim();
const forbiddenSegs = new Set([".git", ".ssh", ".claude", ".codex", ".env", ".netrc", ".npmrc", ".pypirc", ".hymn", ".bashrc", ".profile", ".bash_profile", ".zshrc"]);

const ensureSafePathUnder = (baseDir, targetPath, createLeafDir) => {
  const realBase = fs.realpathSync(baseDir);
  const rel = path.posix.relative(baseDir, targetPath);
  if (!rel || rel.startsWith("..") || path.posix.isAbsolute(rel)) return false;
  const segments = rel.split("/").filter(Boolean);
  const limit = createLeafDir ? segments.length : segments.length - 1;
  let cur = baseDir;
  for (let i = 0; i < limit; i++) {
    cur = path.posix.join(cur, segments[i]);
    try {
      const st = fs.lstatSync(cur);
      if (st.isSymbolicLink() || !st.isDirectory()) return false;
    } catch (e) {
      if (e && e.code === "ENOENT") {
        fs.mkdirSync(cur, { mode: 0o755 });
      } else {
        return false;
      }
    }
    const realCur = fs.realpathSync(cur);
    if (realCur !== realBase && !realCur.startsWith(realBase + "/")) return false;
  }
  return true;
};

let bundle = {};
if (bundleB64) {
  const gzBuf = Buffer.from(bundleB64, "base64");
  const jsonBuf = zlib.gunzipSync(gzBuf);
  bundle = JSON.parse(jsonBuf.toString("utf8"));
}

let checkoutFailed = false;
const commitSha = String(bundle.commitSha || process.env.HYMN_SNAPSHOT_COMMIT_SHA || "").trim();
if (/^[0-9a-fA-F]{7,64}$/.test(commitSha) && fs.existsSync(path.posix.join(wsDir, ".git"))) {
  try {
    execFileSync("git", ["-C", wsDir, "checkout", commitSha], { stdio: "ignore" });
  } catch (e) {
    checkoutFailed = true;
  }
}

let diffApplied = "none";
const patchText = String(bundle.dirtyDiffSummary || "");
if (patchText.trim() && fs.existsSync(path.posix.join(wsDir, ".git"))) {
  const patchFile = path.posix.join(logDir, "handoff.patch");
  fs.writeFileSync(patchFile, patchText.endsWith("\n") ? patchText : patchText + "\n");
  try {
    execFileSync("git", ["-C", wsDir, "apply", "--whitespace=nowarn", patchFile], { stdio: "ignore" });
    diffApplied = "applied";
  } catch (e) {
    try {
      execFileSync("git", ["-C", wsDir, "apply", "--3way", "--whitespace=nowarn", patchFile], { stdio: "ignore" });
      diffApplied = "applied_3way";
    } catch (e2) {
      diffApplied = "patch_saved_only";
    }
  }
}

const restoredFiles = [];
const contents = bundle.untrackedFileContents && typeof bundle.untrackedFileContents === "object" ? bundle.untrackedFileContents : {};
for (const [relPath, fileBody] of Object.entries(contents)) {
  const cleanRel = String(relPath || "").replace(/\\/g, "/").replace(/^\/+/, "");
  if (!cleanRel || cleanRel.includes("..")) continue;
  const parts = cleanRel.split("/").filter(Boolean);
  if (parts.some((p) => forbiddenSegs.has(p.toLowerCase()) || p.toLowerCase().startsWith(".env."))) continue;
  const target = path.posix.resolve(wsDir, cleanRel);
  if (!target.startsWith(wsDir + "/")) continue;
  if (!ensureSafePathUnder(wsDir, target, false)) continue;
  try {
    const existing = fs.lstatSync(target);
    if (existing.isSymbolicLink()) continue;
  } catch (e) {}
  fs.writeFileSync(target, String(fileBody));
  restoredFiles.push(cleanRel);
}

for (const cp of Array.isArray(bundle.cachePaths) ? bundle.cachePaths : []) {
  const norm = String(cp || "").trim().replace(/\\/g, "/");
  if (!norm || norm.includes("..")) continue;
  let resolved = null;
  if (norm.startsWith("/")) {
    const cleanAbs = path.posix.normalize(norm);
    if (cleanAbs.startsWith("/home/coder/") && cleanAbs !== "/home/coder") {
      resolved = cleanAbs;
    } else if (cleanAbs.startsWith("/cache/") && cleanAbs !== "/cache") {
      const sub = cleanAbs.slice("/cache/".length).replace(/^\/+/, "");
      if (sub) {
        const mapped = path.posix.resolve("/home/coder/.hymn-cache", sub);
        if (mapped.startsWith("/home/coder/.hymn-cache/")) resolved = mapped;
      }
    }
  } else {
    const mapped = path.posix.resolve("/home/coder", norm);
    if (mapped.startsWith("/home/coder/") && mapped !== "/home/coder") resolved = mapped;
  }
  if (!resolved) continue;
  const segs = resolved.split("/").filter(Boolean);
  if (segs.some((s) => forbiddenSegs.has(s.toLowerCase()) || s.toLowerCase().startsWith(".env."))) continue;
  try { ensureSafePathUnder("/home/coder", resolved, true); } catch (e) {}
}

if (bundle.sanitizedT3State && typeof bundle.sanitizedT3State === "object") {
  fs.writeFileSync(path.posix.join(logDir, "t3-state.json"), JSON.stringify(bundle.sanitizedT3State, null, 2));
}
if (bundle.handoffNote) {
  fs.writeFileSync(path.posix.join(logDir, "HANDOFF_NOTE.md"), `# Snapshot ${snapshotId}\n\n${String(bundle.handoffNote)}\n`);
}
const restoreStatus = {
  snapshotId,
  commitSha,
  checkoutFailed,
  diffApplied,
  restoredFiles,
  restoredAt: new Date().toISOString(),
};
if (checkoutFailed || diffApplied === "patch_saved_only") {
  fs.writeFileSync(path.posix.join(logDir, `snapshot-${snapshotId}.failed.json`), JSON.stringify(restoreStatus, null, 2));
} else {
  fs.writeFileSync(path.posix.join(logDir, `snapshot-${snapshotId}.restored`), JSON.stringify(restoreStatus, null, 2));
}
EOF
  if [[ -f "${LOG_DIR}/t3-state.json" ]]; then
    export T3_RESTORE_STATE_FILE="${LOG_DIR}/t3-state.json"
  fi
fi

# Zero-secret Skillshare sync & read-only rules lock (F1.6).
if [[ "${HYMN_ENABLE_SKILLSHARE:-false}" == "true" ]]; then
  SKILLSHARE_SOURCE_DIR="${HYMN_SKILLSHARE_SOURCE_DIR:-.skillshare}"
  if [[ -z "${SKILLSHARE_SOURCE_DIR}" || "${SKILLSHARE_SOURCE_DIR}" == "." || "${SKILLSHARE_SOURCE_DIR}" == /* || "${SKILLSHARE_SOURCE_DIR}" == *".."* || "${SKILLSHARE_SOURCE_DIR}" =~ [[:space:]\\\;\&\|\$\`\<\>\(\)\{\}\'\"\!\*\?\~] ]]; then
    echo "error: unsafe HYMN_SKILLSHARE_SOURCE_DIR=${SKILLSHARE_SOURCE_DIR}" >&2
    exit 1
  fi
  IFS='/' read -r -a SKILLSHARE_SEGS <<< "${SKILLSHARE_SOURCE_DIR}"
  for seg in "${SKILLSHARE_SEGS[@]}"; do
    if [[ -z "${seg}" || "${seg}" == "." || "${seg}" == ".." ]]; then
      echo "error: unsafe segment ${seg} in HYMN_SKILLSHARE_SOURCE_DIR" >&2
      exit 1
    fi
    seg_lower="$(printf '%s' "${seg}" | tr '[:upper:]' '[:lower:]')"
    case "${seg_lower}" in
      .ssh|.claude|.codex|.env|.env.*|.git|.netrc)
        echo "error: forbidden segment ${seg} in HYMN_SKILLSHARE_SOURCE_DIR" >&2
        exit 1
        ;;
    esac
  done

  export HYMN_LOG_DIR="${LOG_DIR}"
  export HYMN_WORKSPACE_DIR="${WORKSPACE_DIR}"
  export HYMN_SKILLSHARE_SOURCE_DIR="${SKILLSHARE_SOURCE_DIR}"

  node - <<'EOF'
const fs = require("node:fs");
const path = require("node:path");
const { execFileSync } = require("node:child_process");

const logDir = process.env.HYMN_LOG_DIR || "/home/coder/.hymn";
const wsDir = process.env.HYMN_WORKSPACE_DIR || "/home/coder/workspace";
const sourceDir = (process.env.HYMN_SKILLSHARE_SOURCE_DIR || ".skillshare").trim() || ".skillshare";
const allowedTargets = new Set(["claude_code", "codex", "local_ide"]);
const targets = (process.env.HYMN_SKILLSHARE_TARGETS || "claude_code,codex,local_ide")
  .split(",")
  .map((s) => s.trim().toLowerCase())
  .filter((s) => allowedTargets.has(s));

const wsReal = fs.realpathSync(wsDir);
const segments = sourceDir.split("/").filter(Boolean);
let safeSourceExists = false;
let symlinkBlocked = false;
let safeSourceReal = "";

if (segments.length > 0 && !segments.some((s) => s === "." || s === "..")) {
  let cur = wsReal;
  let allExist = true;
  for (const seg of segments) {
    cur = path.posix.join(cur, seg);
    if (!fs.existsSync(cur)) {
      try {
        // Detect broken symlinks as well.
        fs.lstatSync(cur);
        symlinkBlocked = true;
      } catch (e) {}
      allExist = false;
      break;
    }
    const lst = fs.lstatSync(cur);
    if (lst.isSymbolicLink()) {
      symlinkBlocked = true;
      allExist = false;
      break;
    }
  }
  if (allExist && !symlinkBlocked) {
    const resolvedReal = fs.realpathSync(cur);
    if (resolvedReal.startsWith(wsReal + "/") && fs.statSync(resolvedReal).isDirectory()) {
      safeSourceExists = true;
      safeSourceReal = resolvedReal;
    } else {
      symlinkBlocked = true;
    }
  }
}

if (symlinkBlocked) {
  console.error(`warning: blocked symlink or non-contained skillshare sourceDir=${sourceDir}`);
} else if (safeSourceExists) {
  try {
    execFileSync("skillshare", ["sync", "--source", sourceDir], { cwd: wsReal, stdio: "ignore" });
  } catch (e) {}
}

const targetsRoot = path.posix.join(logDir, "skillshare-targets");
fs.mkdirSync(targetsRoot, { recursive: true });
const linkedTargets = [];
for (const target of targets) {
  const linkPath = path.posix.join(targetsRoot, target);
  try {
    const st = fs.lstatSync(linkPath);
    if (st.isSymbolicLink() || st.isFile()) {
      fs.unlinkSync(linkPath);
    } else if (st.isDirectory()) {
      fs.rmSync(linkPath, { recursive: true, force: true });
    }
  } catch (e) {}
  if (safeSourceExists && safeSourceReal) {
    fs.symlinkSync(safeSourceReal, linkPath);
  } else {
    fs.mkdirSync(linkPath, { recursive: true });
  }
  linkedTargets.push({ target, path: linkPath });
}

const rulesLocked = process.env.HYMN_SKILLSHARE_RULES_LOCKED === "true";
const isSafeWorkspacePath = (candidate) => {
  try {
    const lst = fs.lstatSync(candidate);
    if (lst.isSymbolicLink()) return false;
    const real = fs.realpathSync(candidate);
    return real.startsWith(wsReal + "/");
  } catch (e) {
    return false;
  }
};

const applyChmod = (targetPath, lock, recursive) => {
  if (!isSafeWorkspacePath(targetPath)) return;
  try {
    const modeFlag = lock ? "a-w" : "u+w";
    const args = recursive ? ["-R", modeFlag, targetPath] : [modeFlag, targetPath];
    execFileSync("chmod", args, { stdio: "ignore" });
  } catch (e) {}
};

for (const ruleName of ["CLAUDE.md", "AGENTS.md"]) {
  applyChmod(path.posix.join(wsReal, ruleName), rulesLocked, false);
}
if (safeSourceExists && safeSourceReal) {
  applyChmod(safeSourceReal, rulesLocked, true);
}

fs.writeFileSync(path.posix.join(logDir, "skillshare-sync.json"), JSON.stringify({
  enabled: true,
  sourceDir,
  targets,
  linkedTargets,
  rulesLocked,
  symlinkBlocked,
  syncedAt: new Date().toISOString(),
}, null, 2));
EOF
elif [[ "${HYMN_SKILLSHARE_RULES_LOCKED:-false}" == "false" ]]; then
  for rule_file in "${WORKSPACE_DIR}/CLAUDE.md" "${WORKSPACE_DIR}/AGENTS.md"; do
    if [[ -e "${rule_file}" && ! -L "${rule_file}" ]]; then
      chmod u+w "${rule_file}" || true
    fi
  done
fi

# Start preview Bug Ball SDK injector reverse proxy (0.0.0.0:3774 -> 127.0.0.1:${HYMN_PREVIEW_PORT}).
if [[ -n "${HYMN_PREVIEW_SLUG:-}" ]]; then
  if [[ ! -f "${PID_DIR}/preview-proxy.pid" ]] || ! kill -0 "$(cat "${PID_DIR}/preview-proxy.pid")" >/dev/null 2>&1; then
    cat >"${LOG_DIR}/preview-proxy.mjs" <<'EOF'
import http from "node:http";
import net from "node:net";

const listenPort = 3774;
const upstreamPort = Number(process.env.HYMN_PREVIEW_PORT || 3000);
const teamId = process.env.HYMN_TEAM_ID || "";
const slug = process.env.HYMN_PREVIEW_SLUG || "";
const hymnDomain = (process.env.HYMN_DOMAIN || "localhost").toLowerCase();

const validHostRe = /^[a-z0-9.-]+(?::\d{1,5})?$/i;

function escapeHtmlAttr(str) {
  return String(str)
    .replace(/&/g, "&amp;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;");
}

function controlPlaneOrigin(req) {
  const rawProto = String(req.headers["x-forwarded-proto"] || (process.env.HYMN_ENABLE_TLS_PREVIEW === "true" ? "https" : "http")).split(",")[0].trim().toLowerCase();
  const proto = rawProto === "https" ? "https" : "http";
  const safeDomain = validHostRe.test(hymnDomain) ? hymnDomain.toLowerCase() : "localhost";
  const safeDomainHost = safeDomain.split(":")[0];
  const rawHost = String(req.headers["x-forwarded-host"] || req.headers.host || safeDomain).split(",")[0].trim();
  const prefix = `${slug}.preview.`;
  const lower = rawHost.toLowerCase();
  let baseHost = safeDomain;
  if (lower.startsWith(prefix)) {
    const candidateHost = rawHost.slice(prefix.length).toLowerCase();
    if (validHostRe.test(candidateHost)) {
      if (candidateHost === safeDomain || candidateHost === safeDomainHost || candidateHost.startsWith(`${safeDomainHost}:`)) {
        baseHost = candidateHost;
      }
    }
  }
  return `${proto}://${baseHost}`;
}

function relaxCSPForPreviewSDK(policy, origin) {
  const rawParts = String(policy || "").split(";").map((s) => s.trim()).filter(Boolean);
  const dirs = new Map();
  const order = [];
  for (const part of rawParts) {
    const idx = part.search(/\s/);
    const name = (idx === -1 ? part : part.slice(0, idx)).toLowerCase();
    const val = idx === -1 ? "" : part.slice(idx).trim();
    if (!dirs.has(name)) order.push(name);
    dirs.set(name, val);
  }
  const allowInDirective = (name, fallbackBase) => {
    let tokens = [];
    if (dirs.has(name)) {
      tokens = dirs.get(name).split(/\s+/).filter(Boolean);
    } else if (fallbackBase !== null) {
      tokens = fallbackBase.split(/\s+/).filter(Boolean);
      order.push(name);
    } else {
      return;
    }
    tokens = tokens.filter((t) => t.toLowerCase() !== "'none'");
    if (!tokens.includes(origin)) tokens.push(origin);
    dirs.set(name, tokens.join(" "));
  };
  const defaultVal = dirs.has("default-src") ? dirs.get("default-src") : null;
  if (dirs.has("script-src") || defaultVal !== null) {
    allowInDirective("script-src", defaultVal);
  }
  if (dirs.has("script-src-elem")) {
    allowInDirective("script-src-elem", null);
  }
  if (dirs.has("connect-src") || defaultVal !== null) {
    allowInDirective("connect-src", defaultVal);
  }
  return order.map((name) => {
    const val = dirs.get(name);
    return val ? `${name} ${val}` : name;
  }).join("; ");
}

const server = http.createServer((req, res) => {
  const proxyReq = http.request({
    host: "127.0.0.1",
    port: upstreamPort,
    path: req.url,
    method: req.method,
    headers: { ...req.headers, "accept-encoding": "identity" },
  }, (proxyRes) => {
    const ct = String(proxyRes.headers["content-type"] || "").toLowerCase();
    const isHTML = req.method !== "HEAD" && ct.includes("text/html") && Boolean(teamId);
    if (!isHTML) {
      res.writeHead(proxyRes.statusCode || 502, proxyRes.headers);
      proxyRes.pipe(res);
      return;
    }
    const chunks = [];
    proxyRes.on("data", (chunk) => chunks.push(chunk));
    proxyRes.on("end", () => {
      let html = Buffer.concat(chunks).toString("utf8");
      const cpOrigin = controlPlaneOrigin(req);
      const sdkURL = `${cpOrigin}/api/v1/bug-ball/sdk.js?teamId=${encodeURIComponent(teamId)}&slug=${encodeURIComponent(slug)}`;
      const tag = `<script src="${escapeHtmlAttr(sdkURL)}" defer></script>`;
      if (/<\/body>/i.test(html)) {
        html = html.replace(/<\/body>/i, (match) => `${tag}${match}`);
      } else {
        html += tag;
      }
      const headers = { ...proxyRes.headers };
      delete headers["transfer-encoding"];
      delete headers["content-encoding"];
      delete headers["content-length"];
      for (const cspKey of ["content-security-policy", "content-security-policy-report-only"]) {
        if (typeof headers[cspKey] === "string" && headers[cspKey].trim()) {
          headers[cspKey] = relaxCSPForPreviewSDK(headers[cspKey], cpOrigin);
        }
      }
      headers["content-length"] = String(Buffer.byteLength(html, "utf8"));
      res.writeHead(proxyRes.statusCode || 200, headers);
      res.end(html);
    });
  });
  proxyReq.on("error", () => {
    res.writeHead(502, { "Content-Type": "text/plain; charset=utf-8" });
    res.end("Preview app is starting or unavailable");
  });
  req.pipe(proxyReq);
});

server.on("upgrade", (req, socket, head) => {
  const upstream = net.connect(upstreamPort, "127.0.0.1", () => {
    const reqLine = `${req.method} ${req.url} HTTP/${req.httpVersion}\r\n`;
    const hdrs = Object.entries(req.headers).map(([k, v]) => `${k}: ${Array.isArray(v) ? v.join(", ") : v}\r\n`).join("");
    upstream.write(reqLine + hdrs + "\r\n");
    if (head && head.length) upstream.write(head);
    socket.pipe(upstream).pipe(socket);
  });
  upstream.on("error", () => socket.destroy());
  upstream.on("close", () => socket.destroy());
  socket.on("error", () => upstream.destroy());
  socket.on("close", () => upstream.destroy());
});

server.listen(listenPort, "0.0.0.0");
EOF
    nohup node "${LOG_DIR}/preview-proxy.mjs" >"${LOG_DIR}/preview-proxy.log" 2>&1 &
    echo $! >"${PID_DIR}/preview-proxy.pid"
  fi
fi

# Start non-root workspace sshd on internal port 2222 for Hymn workspace-scoped IDE tunnel.
# Zero secrets: never mounts server SSH private keys; AuthorizedKeysCommand queries only active
# non-expired, non-revoked SSH public keys for this exact HYMN_WORKSPACE_ID.
if [[ -n "${HYMN_WORKSPACE_ID:-}" ]]; then
  cat >"${LOG_DIR}/ide-bridge.env" <<EOF
HYMN_WORKSPACE_ID=${HYMN_WORKSPACE_ID}
HYMN_CONTROL_PLANE_URL=${HYMN_CONTROL_PLANE_URL:-http://hymn:8080}
EOF
  chmod 0644 "${LOG_DIR}/ide-bridge.env"

  SSHD_BIN="$(command -v sshd || echo /usr/sbin/sshd)"
  if [[ -x "${SSHD_BIN}" ]]; then
    SSH_DIR="${LOG_DIR}/ssh"
    mkdir -p "${SSH_DIR}"
    chmod 0700 "${SSH_DIR}"
    if [[ ! -f "${SSH_DIR}/ssh_host_ed25519_key" ]]; then
      ssh-keygen -q -t ed25519 -N "" -f "${SSH_DIR}/ssh_host_ed25519_key"
    fi
    cat >"${SSH_DIR}/sshd_config" <<EOF
Port 2222
ListenAddress 0.0.0.0
HostKey ${SSH_DIR}/ssh_host_ed25519_key
PidFile ${PID_DIR}/sshd.pid
PasswordAuthentication no
KbdInteractiveAuthentication no
ChallengeResponseAuthentication no
PubkeyAuthentication yes
AuthorizedKeysFile none
AuthorizedKeysCommand /usr/local/bin/hymn-authorized-keys
AuthorizedKeysCommandUser coder
UsePAM no
StrictModes no
AllowAgentForwarding no
PrintMotd no
Subsystem sftp internal-sftp
EOF
    if [[ ! -f "${PID_DIR}/sshd.pid" ]] || ! kill -0 "$(cat "${PID_DIR}/sshd.pid")" >/dev/null 2>&1; then
      "${SSHD_BIN}" -f "${SSH_DIR}/sshd_config" >"${LOG_DIR}/sshd.log" 2>&1 || true
    fi
  fi
fi

if [[ "${HYMN_ENABLE_T3_CODE:-true}" == "false" ]]; then
  exit 0
fi

if [[ -f "${PID_DIR}/t3.pid" ]] && kill -0 "$(cat "${PID_DIR}/t3.pid")" >/dev/null 2>&1; then
  exit 0
fi

if command -v "${T3_CODE_CMD:-t3}" >/dev/null 2>&1; then
  nohup "${T3_CODE_CMD:-t3}" server --host 127.0.0.1 --port "${T3_PORT}" --cwd "${WORKSPACE_DIR}" >"${LOG_DIR}/t3.log" 2>&1 &
  echo $! >"${PID_DIR}/t3.pid"
  exit 0
fi

# Fallback status harness endpoint on 127.0.0.1:3773 when the `t3` binary is not preinstalled.
# Strictly redacts all secrets/tokens and reports active zero-secret workspace metadata.
cat >"${LOG_DIR}/t3-fallback.mjs" <<'EOF'
import http from "node:http";
import fs from "node:fs";

const port = Number(process.env.T3_PORT || 3773);
const readJSON = (p) => {
  try { return JSON.parse(fs.readFileSync(p, "utf8")); } catch { return null; }
};
const statusPayload = () => ({
  harness: process.env.HYMN_HARNESS || "t3_code",
  mode: "t3_binary_not_installed",
  teamId: process.env.HYMN_TEAM_ID || "",
  memberId: process.env.HYMN_MEMBER_ID || "",
  workspaceId: process.env.HYMN_WORKSPACE_ID || "",
  branch: process.env.HYMN_BRANCH || process.env.BRANCH || "main",
  credentialMountPolicy: process.env.CREDENTIAL_MOUNT_POLICY || "per_member_volume",
  directLoginAllowed: process.env.T3_ALLOW_DIRECT_LOGIN === "true",
  gatewayConfigured: Boolean(process.env.ANTHROPIC_BASE_URL || process.env.OPENAI_BASE_URL),
  blueprint: readJSON("/home/coder/.hymn/blueprint.json"),
  restoredT3State: readJSON("/home/coder/.hymn/t3-state.json"),
});

http.createServer((req, res) => {
  if (req.url === "/healthz" || req.url === "/status.json") {
    res.writeHead(200, { "Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store" });
    res.end(JSON.stringify(statusPayload()));
    return;
  }
  const statusText = JSON.stringify(statusPayload(), null, 2).replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
  res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store" });
  res.end(`<!doctype html><html><body style="font-family:sans-serif;background:#111;color:#eee;padding:24px">
    <h2>Hymn My Desk (T3 Code Harness Ready)</h2>
    <pre>${statusText}</pre>
  </body></html>`);
}).listen(port, "127.0.0.1");
EOF

nohup node "${LOG_DIR}/t3-fallback.mjs" >"${LOG_DIR}/t3.log" 2>&1 &
echo $! >"${PID_DIR}/t3.pid"
