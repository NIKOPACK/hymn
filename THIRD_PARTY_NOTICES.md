# Third-Party Notices

Hymn integrates with external container images, embedded workspace tooling, and open-source libraries. Their respective licenses apply as listed below:

## Containerized Infrastructure & Optional Profiles

- **Traefik** — MIT License (official container image, unmodified)
- **Coder** — AGPL-3.0 License (official container image, unmodified; orchestrated via HTTP API and Docker labels)
- **Forgejo** — GPL-3.0-or-later License (official container image, unmodified; optional profile)
- **LiteLLM** — MIT License (open-source container image, unmodified; note that upstream `enterprise/` directories carry separate commercial terms and are not used)
- **PostgreSQL** — PostgreSQL License (official container image, unmodified)

## Workspace Tooling & Agent CLI Integration

- **T3 Code** — MIT License (default in-workspace orchestration UI/server)
- **runkids/skillshare** — MIT License (in-workspace `.skillshare/` sync tool)
- **OpenAI Codex CLI** — Apache-2.0 License
- **Claude Code** — Anthropic Commercial Terms of Service (installed by end users inside their own workspace containers; not redistributed by Hymn)

## Go & JavaScript Dependencies

All Go module dependencies (`apps/server/go.mod`, `apps/server/go.sum`) and npm package dependencies (`pnpm-lock.yaml`) remain under their respective open-source licenses as recorded in the lockfiles.
