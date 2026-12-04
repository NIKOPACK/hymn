# Hymn Engineering & Feature Map

## Already Implemented Engineering Capabilities (Sprint 0)

- `GET /api/v1/healthz`: Server liveness and database status (`ok` / `disabled` / `unavailable`).
- `GET /api/v1/capabilities`: Machine-readable catalog of all 35 locked capabilities (`apps/server/internal/capability`).
- `acl.Engine.Check`: Unified authorization stub (`apps/server/internal/acl`) enforcing cross-team isolation, fail-closed `SOURCE_UNAVAILABLE`, and governance `Team Owner` protection.
- PostgreSQL schema & migrations (`hymn.users`, `hymn.team_spaces`, `hymn.team_members`, `hymn.team_capabilities`) via `goose` + `sqlc`.

## Implemented Engineering Capabilities (Slice 1)

- `F1.1 (team_space_core)`: Registration & login (`POST /api/v1/auth/register`, `/login`, `/logout`, `/me`, `/config`) gated by `HYMN_REGISTRATION_MODE` (`invite_only` with advisory-locked first-user bootstrap | `open`), PBKDF2-HMAC-SHA256 passwords, opaque HTTP-only cookie sessions with same-origin CSRF middleware (`HYMN_TRUSTED_ORIGINS`), 10-second team creation (`github|gitlab|forgejo` × `byos|litellm_gateway`), invite code join/revoke, top-bar multi-team isolation switcher, bottom-left capability blocks drawer, and PostgreSQL-backed `acl.Directory` (`store.NewACLDirectory`, verified against PostgreSQL 16).
- `F2.5 Base (model_auth_core)`: Dual-track team model auth configuration (`GET/PATCH /api/v1/teams/{teamId}/model-auth`, `POST /api/v1/teams/{teamId}/model-auth/check`) gated by `requireTeamCapability("model_auth_core")`, supporting BYOS (`strict_personal` | `team_shared`) and LiteLLM Gateway (`gateway_virtual_key_only`) policies with fail-closed `SOURCE_UNAVAILABLE` health checks and zero upstream secret leakage.

## Implemented Engineering Capabilities (Slice 2)

- `F3.1 (simple_task_board)`: AES-256-GCM token sealer (`internal/crypto`), SSRF-safe Git provider adapter (`internal/gitadapter` for GitHub, GitLab, Forgejo) with persistent bookmark cursors (`last_synced_event_cursor`, `last_commit_sha`) & transactional sync event deduplication, race-safe sequential task cards (`GET/POST /tasks`, partial `PATCH /tasks/{taskId}`), and optimistic `<50 ms` React board + global `C` / `⌘K` creation.
- `F3.2 (task_branch_launch)`: One-click `POST /api/v1/teams/{teamId}/tasks/{taskId}/launch` generating validated semantic branch names (`feat|fix|docs/task-<seq>-<slug>`), idempotently creating upstream branches, provisioning/resuming My Desk workspaces, linking branch + workspace, and advancing `todo -> in_progress`.
- `F1.3 (my_desk_cli)`: Coder workspace orchestrator (`internal/workspace.CoderAdapter`) + `T3 Code` (`internal/harness.T3CodeAdapter`) mounting zero-secret BYOS volumes (`per_member_volume`, `team_shared_locked_volume`) or ephemeral LiteLLM virtual keys (`gateway_virtual_key_only`, `T3_ALLOW_DIRECT_LOGIN=false`), exposed in the minimalist 3-column `My Desk` UI.
- `F1.5 (workspace_sleep_limit)`: Workspace Start/Wake, Sleep (0 MB RAM), Stop, activity heartbeat (`POST /workspaces/{workspaceId}/heartbeat`), per-workspace CPU/RAM/idle-timeout limits (`PATCH /workspaces/{workspaceId}/limits`), host-wide memory budget LRU eviction (`SleepManager.EnsureMemoryBudget`), and 60-second background idle-sleep sweeper.

## Implemented Engineering Capabilities (Slice 3)

- `F4.1 (branch_arena_core)`: Same-origin multi-branch exploration topics (`GET/POST /api/v1/teams/{teamId}/arena/topics`, `GET /api/v1/teams/{teamId}/arena/topics/{topicId}`) & branch candidates (`POST /api/v1/teams/{teamId}/arena/topics/{topicId}/candidates`) anchored to a shared `base_branch` / `base_commit_sha` via `GitAndIssueAdapter.GetHeadCommitSHA`, with optional personal My Desk launch.
- `F4.2 (preview_artifacts)`: Hybrid Web/API `PreviewArtifact` reporting (`POST /api/v1/teams/{teamId}/arena/candidates/{candidateId}/artifacts`) with SSRF URL validation, JSON payload validation, canonical preview hosts (`<previewSlug>.preview.<HYMN_DOMAIN>`), and preview route resolution (`GET /api/v1/teams/{teamId}/arena/preview/{slug}`).
- `F4.3 (arena_compare_pins)`: Side-by-side Split & Slider Web/API comparator in `BranchArenaView`, interactive `(xPct, yPct)` pin comments (`POST .../pins`, author/owner `PATCH /pins/{pinId}` resolve/reopen), and idempotent optimistic `<50 ms` voting (`PUT .../vote`).
- `F4.4 (arena_adopt_cleanup)`: One-click `POST /api/v1/teams/{teamId}/arena/topics/{topicId}/adopt` merging the winning branch via Git provider (`ErrMergeConflict` fail-closed 409), transitioning linked task to `done`, destroying sibling preview containers (`internal/preview.RuntimeAdapter`), and auto-sleeping sibling desks under strict lock ordering while reporting honest per-sibling `cleaned` vs `cleanup_failed` outcomes.

## Runtime & Deployment Hardening (Slice 3.5)

- `deploy/coder/hymn-my-desk`: Docker-backed Coder workspace template & non-root `T3 Code` harness image synced with `CoderAdapter` (`28` mutable rich parameters, `coder_app` slug `t3-code`, zero-secret BYOS/flock vs `gateway_virtual_key_only` physical isolation, no `docker.sock` / SSH / DB / master key mounts, hard CPU/RAM caps, optional Traefik preview labels).
- `deploy/traefik` & `deploy/docker-compose*.yml`: Wildcard `*.preview.<HYMN_DOMAIN>` routing (priority `100` active preview containers override priority `10` fail-closed `503` Hymn fallback), internal `hymn_db_net` database isolation, and opt-in `docker-compose.tls.yml` DNS-01 wildcard TLS + `docker-compose.dev-db.yml`.
- `scripts/smoke-compose.sh`: Reproducible end-to-end Docker Compose + Traefik wildcard preview + real PostgreSQL 17 integration & API smoke suite (`make smoke-compose`).

## Implemented Engineering Capabilities (Slice 4)

- `F2.0 (tree_acl)`: Opt-in PostgreSQL-backed Tree ACL schema (`00006_tree_acl.sql`: `permission_nodes`, `team_roles`, `team_member_roles`, `acl_entries`), deterministic `acl.Engine` (`Check`, `Explain`, `InvalidateTeam`, 3-second TTL per-team snapshot cache), Team Owner bypass, personal member override, multi-role union with Explicit Deny Wins (`manage > use > approve > read`), `APPROVAL_REQUIRED` mapping, last `Team Owner` protection (`409 LAST_OWNER_PROTECTED`), and transactional `tree_acl` toggle seeding 10 canonical nodes + 6 editable/deletable preset roles (`Admin`, `Lead`, `Developer`, `QA`, `Doc Writer`, `External Reviewer`).
- `F2.1 (access_resource_map)`: Full ACL HTTP API (`GET /acl/overview`, `GET /acl/effective`, role CRUD/clone/delete-with-migration, member role bindings, owner promotion/demotion, custom `/team/resources/...` folder nodes, explicit entry upsert/restore-inherit) and dual-view `Access & Resource Map` UI (`Permission Tree` with 5-icon monochrome bar & provenance footer ↔ 3-column interactive SVG `Resource Topology` with Zero-Secret Shield and dynamic L1 navigation clipping).

## Implemented Engineering Capabilities (Slice 5)

- `F2.2 (ssh_secret_proxy)`: Zero-Key SSH Proxy (`internal/secretproxy/sshproxy`, `POST /api/v1/teams/{teamId}/resources/{resourceId}/ssh/exec`) with strict command tokenization, shell metacharacter/chaining/redirection/subshell rejection, destructive command blocking, read-only diagnostic allowlist (`ls`, `cat`, `head`, `tail`, `grep`, `ps`, `df`, `free`, `ss`, `systemctl status`, `docker ps`, `uptime`, `whoami`), Tree ACL `ActionView`/`ActionWrite`/`APPROVAL_REQUIRED` enforcement, `AES-256-GCM` credential unsealing at dial time, and mandatory SHA256 `host_key_fingerprint` verification (`ssh.HostKeyCallback`).
- `F2.3 (sql_secret_proxy)`: Zero-Password SQL AST Proxy (`internal/secretproxy/sqlast` & `sqlproxy`, `POST /api/v1/teams/{teamId}/resources/{resourceId}/sql/query`) with pure-Go SQL lexer/parser (handling nested comments, dollar-quoting, single-statement enforcement, writable CTE detection, `EXPLAIN ANALYZE` DML/DDL rejection, `SELECT ... INTO` & `FOR UPDATE` rejection), automatic `LIMIT` injection/clamping (`<= 200`), deterministic sensitive column masking (`***`), and `pgx/v5` execution.
- `F2.4 (container_action_proxy)`: Controlled Container Proxy (`internal/secretproxy/containerproxy`, `POST /api/v1/teams/{teamId}/resources/{resourceId}/container/action`) restricting operations to 4 allowlisted actions (`logs`, `inspect_health`, `restart`, `rolling_update`) scoped strictly to `allowedContainers[]` from resource policy and audited in `hymn.proxy_audit_logs`.
- `F2.5 Full (model_auth_core)`: SSRF-safe reverse HTTP API proxy (`internal/secretproxy/httpproxy`, `POST /api/v1/teams/{teamId}/resources/{resourceId}/http/proxy`) injecting sealed upstream auth headers and stripping `Authorization`/`Cookie`/`Set-Cookie`, plus monthly AI spend & RPM quota tracking (`hymn.model_usage_ledger`, `GET /model-auth/budget`, `POST /model-auth/usage` fail-closed `429 BUDGET_EXCEEDED`), `BudgetRing` SVG threshold indicator (`>= 80%` amber, `>= 100%` red), and `+ Register Resource` / Controlled Execution Console & Proxy Audit UI drawer.
- `F10.4 (local_llm)`: Local & LAN LLM Routing (`hymn.local_llm_providers`, `internal/secretproxy/localllm`, `GET/POST/PATCH/DELETE /local-llm`, `POST /local-llm/{providerId}/check`) supporting Ollama, vLLM, and OpenAI-compatible endpoints with cloud-metadata SSRF blocking, connectivity/model discovery probes, `Settings -> Model Gateway` management UI, and `T3CodeAdapter` workspace `air_gapped_fallback` integration with zero secret leakage.

## Implemented Engineering Capabilities (Slice 6)

- `F1.2 (workspace_blueprints)`: Team workspace blueprint templates (`00008_blueprints_snapshots_ide.sql`: `hymn.workspace_blueprints`, `GET/POST /blueprints`, `PATCH/DELETE /blueprints/{blueprintId}`) with `dev`/`qa`/`doc`/`general` role presets, language stacks, exposed ports, AI tool toggles, shared cache paths (rejecting forbidden credential paths), CPU/RAM/idle sleep quotas, Tree ACL `/team/workspaces` `ActionManage` gate, `Settings -> Blueprints` tab, and optional `blueprintId` selection in `POST /workspaces` & `POST /tasks/{taskId}/launch`.
- `F1.4 (workspace_snapshot_handoff)`: Zero-secret workspace snapshot freeze & relay (`hymn.workspace_snapshots`, `workspace.SanitizeSnapshotPayload` enforcing `<= 2 GB` budget and recursively stripping `~/.claude`, `~/.codex`, `~/.ssh`, `.env*`, `.netrc`, `id_rsa`/`id_ed25519`, `*_KEY`/`*_SECRET`/`*_TOKEN`/`*_PASSWORD`/`*_CREDENTIAL`, `DATABASE_URL`, `LITELLM_VIRTUAL_KEY`, `CODER_SESSION_TOKEN`, PEM keys, and creator privilege metadata while logging key/path names only in `strippedSecretPaths`), 1-click `POST /snapshots/{snapshotId}/clone` with **strict caller privilege & credential rebinding** (recomputing caller's own Tree ACL `authorizedResourcePaths`, `per_member_volume` / `team_shared_locked_volume` with `staticCredentialCopyForbidden=true` or fresh caller-scoped `LITELLM_VIRTUAL_KEY` + `local_llm`), `POST /snapshots/{snapshotId}/promote` to blueprint, and `My Desk` Snapshot Relay UI.
- `F1.8 (local_ide_bridge)`: Ephemeral Local IDE & SSH Bridge (`hymn.workspace_ide_sessions`, `GET/POST /workspaces/{workspaceId}/ide-bridge`, `DELETE .../ide-bridge/{sessionId}`) issuing short-lived SHA-256 hashed bridge sessions for `vscode`, `cursor`, `jetbrains`, and `ssh_cli` with zero server SSH keys/DB secrets mounted (`zeroSecretVerified: true`, `mountedSecretPaths: []`), workspace ownership enforcement, and `My Desk -> IDE / SSH` modal.

## Implemented Engineering Capabilities (Slice 7)

- `F4.2 Full (preview_artifacts)`: Hybrid Mobile & Desktop CI Artifact ingestion (`00009_hybrid_artifacts_qa_bugs.sql`: `preview_artifacts` extended for `web|api|mobile|desktop` with `commit_sha`, `platform`, `screenshots_json`, `pixel_diff_heatmap_url`, `recording_url`, `install_binary_url`; `git_repositories.encrypted_ci_webhook_secret`), `POST /api/v1/teams/{teamId}/repos/{repoId}/ci-secret` (ACL `/team/code` or `/team/governance` `ActionManage`, AES-256-GCM sealed storage, one-time plaintext return), CSRF-exempt HMAC-SHA256 `POST /api/v1/ci/artifacts` (`X-Hymn-Repo-Id` + `X-Hymn-Signature-256` constant-time `hmac.Equal` verification + strict SSRF URL rejection across all URL fields), and `BranchArenaView` mobile device frames with pixel-diff heatmap toggle & deterministic install QR badge + desktop screenshot slider, recording playback, and binary downloads.
- `F5.1 (qa_desk_view)`: Opt-in QA Dual Desk & Preview View (`GET /api/v1/teams/{teamId}/qa/previews` gated on `qa_desk_view` + `/team/qa` `ActionView`), surfacing ready/exploring preview candidates across open topics with open bug counts, 1-click `[Launch QA Desk]`, `[Open Preview]`, `[Report Bug]`, and linked bug inspection in `MyDeskView -> QA Previews`.
- `F5.2 (bug_floating_ball)`: Opt-in Bug Floating Ball & Annotated Bug Capture (`hymn.bug_reports`, `GET/POST /api/v1/teams/{teamId}/bugs`, `GET /api/v1/teams/{teamId}/bugs/{bugId}` atomically creating `kind='bug'` `task_cards` + `bug_reports` with `<= 2 MiB` data URL/SSRF validation & JSON array checks), zero-dependency safe-DOM vanilla JS widget (`GET /api/v1/bug-ball/sdk.js` gated on `bug_floating_ball`, Traefik preview integration comments in `deploy/traefik/dynamic.yml`), `BugCaptureModal` canvas annotation + `BugDetailDrawer` in `App`, `Report Bug` action in `BranchArenaView` / `MyDeskView`, and `Bugs` filter + `Bug Detail` action in `TaskBoardView`.

## Implemented Engineering Capabilities (Slice 8)

- `F6.1 (pipeline_track)`: Opt-in Visual Pipeline Block Track (`00010_pipelines_dco.sql`: `hymn.pipeline_runs`, `hymn.pipeline_stages`, `GET/POST /api/v1/teams/{teamId}/pipelines`, `GET /pipelines/{runId}`, `PATCH /pipelines/{runId}/stages/{stageId}` gated on `pipeline_track` + `/team/delivery` ACL), provisioning default ordered visual blocks (`Checkout` -> `Build Preview` -> `Tests` -> `DCO Check` -> `Ready`) with automatic parent run status rollup (`failed > running > warning > all passed > pending`), L1 Nav Icon 4 (`Pipelines & Checks`, `G 4` chord, dynamically clipped in `tree_acl` mode when `/team/delivery` is `deny`), `6px` semantic CSS status dots, `11px font-mono` `DCO` status stamps, and raw build logs & workflow YAML collapsed by default behind an expandable toggle.
- `F6.2 (dco_gate)`: Opt-in Pure-Go DCO Sign-off Gate (`internal/dco`, `hymn.dco_check_results`, `gitadapter.ListBranchCommits` for GitHub/GitLab/Forgejo, `GET /pipelines/dco/checks`, `POST /pipelines/dco/check`, `POST /pipelines/dco/signoff` gated on `dco_gate` + `/team/delivery` ACL), validating case-insensitive `Signed-off-by: Name <email>` trailers in the trailing commit paragraph (supporting CRLF, multiple trailers, and `ParentCount > 1` merge commits), persisting check results and updating `dco_check` pipeline stages, enforcing pre-merge DCO sign-off inside `AdoptArenaCandidate` (`409 DCO_CHECK_FAILED` + clean `adopting` lock release; zero extra Git calls when `dco_gate` is off; fail-closed `503 SOURCE_UNAVAILABLE` if Git or workspace/Coder is offline), and surfacing a minimal remediation card with `[Copy command]` (`git rebase --signoff <safeBaseBranch> && git push --force-with-lease`) and `[Sign off in workspace]`.

## 35 Locked Capabilities (Single Source of Truth)

| Feature ID | Name | Capability Key | Release | Default | Status | Entry Point |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| F1.1 | Team Space & Auth | `team_space_core` | v0.1 | on | shipped | Top-bar Team Switcher |
| F1.2 | Workspace Blueprints | `workspace_blueprints` | v0.2 | off | shipped | Settings -> Blueprints |
| F1.3 | Personal Workspace (`My Desk`) | `my_desk_cli` | v0.1 | on | shipped | L1 Nav: My Desk |
| F1.4 | Workspace Snapshot & Handoff | `workspace_snapshot_handoff` | v0.2 | off | shipped | My Desk Top Bar |
| F1.5 | Workspace Sleep & Limits | `workspace_sleep_limit` | v0.1 | on | shipped | My Desk Top Bar |
| F1.6 | Skillshare Sync | `skillshare_sync` | v0.3 | off | planned | Settings -> Capability Blocks |
| F1.8 | Local IDE Bridge | `local_ide_bridge` | v0.2 | off | shipped | My Desk Top Bar |
| F10.4 | Local LLM Routing | `local_llm` | v0.2 | off | shipped | Settings -> Model Gateway |
| F7.5 | AI Context Freshness Engine | `context_freshness` | v0.3 | off | planned | My Desk Doc Tab |
| F2.0 | Tree ACL & Custom Roles | `tree_acl` | v0.2 | off | shipped | L1 Nav: Access & Resource Map |
| F2.1 | Permission Tree & Resource Map | `access_resource_map` | v0.2 | off | shipped | L1 Nav: Access & Resource Map |
| F2.2 | Zero-Key SSH Proxy | `ssh_secret_proxy` | v0.2 | off | shipped | Access & Resource Map |
| F2.3 | Zero-Password SQL AST Proxy | `sql_secret_proxy` | v0.2 | off | shipped | Access & Resource Map |
| F2.4 | Container Controlled Actions | `container_action_proxy` | v0.2 | off | shipped | Access & Resource Map |
| F2.5 | Dual-Track Model Auth & HTTP Proxy | `model_auth_core` | v0.1 | on | shipped | Settings -> Model Gateway |
| F2.6 | High-Risk Approval & Audit | `high_risk_approval` | v0.3 | off | planned | Real-time Approval Overlay |
| F3.1 | Simple Task Board & Git Adapter | `simple_task_board` | v0.1 | on | shipped | L1 Nav: Branch Arena / Tasks |
| F3.2 | Task-to-Branch & Desk Launch | `task_branch_launch` | v0.1 | on | shipped | Task Card Action |
| F3.6 | Live File-Lane Guardrails | `file_lane_guard` | v0.3 | off | planned | My Desk Collision Pill |
| F4.1 | Multi-Branch Exploration | `branch_arena_core` | v0.1 | on | shipped | L1 Nav: Branch Arena |
| F4.2 | Hybrid Preview Artifacts | `preview_artifacts` | v0.1 | on | shipped | L1 Nav: Branch Arena |
| F4.3 | Split Compare, Pins & Voting | `arena_compare_pins` | v0.1 | on | shipped | Branch Arena Comparator |
| F4.4 | One-Click Adopt & Cleanup | `arena_adopt_cleanup` | v0.1 | on | shipped | Branch Arena Card |
| F4.6 | Hybrid Synthesis | `hybrid_synthesis` | v0.3 | off | planned | Branch Arena Comparator |
| F4.7 | Shareable Review Link | `shareable_review_link` | v0.3 | off | planned | Branch Arena Top Bar |
| F5.1 | QA Dual Desk & Preview View | `qa_desk_view` | v0.2 | off | shipped | My Desk -> QA Previews |
| F5.2 | Bug Floating Ball | `bug_floating_ball` | v0.2 | off | shipped | Preview Page Overlay / Bug Capture |
| F5.3 | rrweb 60s Replay & Logs | `rrweb_replay` | v0.3 | off | planned | Bug Card Drawer |
| F5.4 | Bug-to-AI Fix Handoff | `bug_to_ai_fix` | v0.3 | off | planned | Bug Card Action |
| F8.1 | Team Bots as Members | `team_bots` | v0.3 | off | planned | Settings -> Team Members |
| F3.7 | Trust Proof Card | `trust_proof_card` | v0.3 | off | planned | PR / Arena Review Card |
| F6.1 | Visual Pipeline Track | `pipeline_track` | v0.2 | off | shipped | L1 Nav: Pipelines & Checks |
| F6.2 | DCO Sign-off Gate | `dco_gate` | v0.2 | off | shipped | Pipelines & Checks |
| F6.4 | Doc Check Gate | `doc_check` | v0.3 | off | planned | Pipelines & Checks |
| F6.5 | Release Gate & Rollback | `release_gate_rollback` | v0.3 | off | planned | Pipelines & Checks |
