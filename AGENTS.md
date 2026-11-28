# AGENTS.md — Hymn Engineering Guardrails

Hymn is an open-source, AI-native team development workbench built around **"Opt-In by Default, Egalitarian First, Zero-Secret Physical Baseline"**.

## Repository Map

- `apps/server/` — Go modular monolith (`cmd/hymn`, `internal/api`, `internal/acl`, `internal/capability`, `internal/store`, `internal/platform`, `internal/webui`).
- `apps/web/` — React + Vite + TypeScript + Tailwind SPA (`src/app`, `src/features`, `src/shared`, `src/api`).
- `contracts/openapi.yaml` — Single source of truth for HTTP contracts (OpenAPI).
- `deploy/` — `Dockerfile`, `docker-compose.yml`, and PostgreSQL init SQL.
- `docs/` — Product & architecture specifications (`PRD.md`, `DEVELOPMENT_PHILOSOPHY.md`, `FEATURE_CATALOG.md`, `UI_ARCHITECTURE.md`).
- `FEATURE_MAP.md` — User-facing status table for all 35 locked capabilities.

## Essential Commands

- `make verify` — Run full gate: `tools-check`, `gen-check`, `lint`, `test`, `build`.
- `make gen` — Regenerate OpenAPI Go/TS code and `sqlc` queries.
- `make dev-server` / `make dev-web` — Run Go server (`:8080`) or Vite dev server (`:5173`).

## Non-Negotiable Rules

1. **Contract-First API**: Edit `contracts/openapi.yaml` first and run `make gen`; never hand-write API DTOs or server/client stubs.
2. **Typed SQL Only**: Write queries in `apps/server/internal/store/queries/*.sql` and run `make gen`; never bypass `sqlc` with raw ad-hoc queries.
3. **Mandatory ACL Stub**: Every business handler must call `acl.Engine.Check(ctx, teamID, memberID, node, action)` before accessing team resources.
4. **Capability Gate**: Features stay hidden/disabled unless registered in `apps/server/internal/capability`, listed in `FEATURE_MAP.md`, and enabled in `team_capabilities`.
5. **Zero-Secret Baseline**: Never write SSH keys, DB passwords, or upstream API keys into workspace containers, env dumps, or logs.
6. **Fail-Closed & Honest Errors**: On errors or timeouts, deny access; always distinguish `ACL_DENIED` from `SOURCE_UNAVAILABLE` (never fake green status).
7. **Frontend Strictness**: No `any`, no `eslint-disable` comments, no cross-feature imports (`features/*` may only import `shared/` and `api/`), and no native emoji in production DOM.
8. **Transport Isolation**: Domain packages (`internal/acl`, `internal/capability`) must never import `net/http`, `internal/api`, or `internal/platform/httpserver`; use `log/slog` instead of `log`.

## Definition of Done

Before finishing any task: `make verify` exits 0 with clean generated diffs, and `FEATURE_MAP.md` reflects any newly shipped capability. Refer to `docs/` for product requirements and UI rules.
