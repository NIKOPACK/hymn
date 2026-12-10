terraform {
  required_providers {
    coder = {
      source  = "coder/coder"
      version = "~> 2.0"
    }
    docker = {
      source  = "kreuzwerker/docker"
      version = "~> 3.0"
    }
  }
}

variable "docker_socket" {
  description = "(Optional) Host Docker socket path used ONLY by Coder's provisioner daemon. Never mounted into workspace containers."
  type        = string
  default     = ""
}

variable "hymn_domain" {
  description = "Base Hymn domain used for *.preview.<hymn_domain> Traefik labels."
  type        = string
  default     = "localhost"
}

variable "preview_network" {
  description = "Docker network shared with Traefik (isolated from hymn_db_net)."
  type        = string
  default     = "hymn_net"
}

variable "workspace_image" {
  description = "Workspace container image built from deploy/coder/hymn-my-desk/Dockerfile."
  type        = string
  default     = "hymn-my-desk:v0.2"
}

variable "enable_tls_preview" {
  description = "Set true when Traefik runs with deploy/docker-compose.tls.yml (websecure)."
  type        = bool
  default     = false
}

provider "docker" {
  host = var.docker_socket != "" ? "unix://${var.docker_socket}" : null
}

data "coder_provisioner" "me" {}
data "coder_workspace" "me" {}
data "coder_workspace_owner" "me" {}

# --- Parameters sent by Hymn CoderAdapter (apps/server/internal/workspace/coder.go) ---

data "coder_parameter" "repo_url" {
  name         = "repo_url"
  display_name = "Git Repository URL"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "branch" {
  name         = "branch"
  display_name = "Workspace Branch"
  type         = "string"
  default      = "main"
  mutable      = true
}

data "coder_parameter" "cpu_millicores" {
  name         = "cpu_millicores"
  display_name = "CPU Quota (millicores)"
  type         = "number"
  default      = "2000"
  mutable      = true
  validation {
    min = 500
    max = 8000
  }
}

data "coder_parameter" "memory_mb" {
  name         = "memory_mb"
  display_name = "Memory Hard Limit (MB)"
  type         = "number"
  default      = "2048"
  mutable      = true
  validation {
    min = 512
    max = 8192
  }
}

data "coder_parameter" "idle_timeout_minutes" {
  name         = "idle_timeout_minutes"
  display_name = "Idle Sleep Timeout (minutes)"
  type         = "number"
  default      = "30"
  mutable      = true
  validation {
    min = 5
    max = 240
  }
}

data "coder_parameter" "harness_type" {
  name         = "harness_type"
  display_name = "AI Harness Type"
  type         = "string"
  default      = "t3_code"
  mutable      = true
}

data "coder_parameter" "credential_mount_policy" {
  name         = "credential_mount_policy"
  display_name = "Credential Mount Policy"
  type         = "string"
  default      = "per_member_volume"
  mutable      = true
}

data "coder_parameter" "credential_volume" {
  name         = "credential_volume"
  display_name = "BYOS Credential Docker Volume"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "credential_lock_file" {
  name         = "credential_lock_file"
  display_name = "BYOS Shared OAuth Lock File"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "t3_allow_direct_login" {
  name         = "t3_allow_direct_login"
  display_name = "Allow Direct BYOS Subscription Login"
  type         = "string"
  default      = "true"
  mutable      = true
}

data "coder_parameter" "hymn_harness" {
  name         = "hymn_harness"
  display_name = "Hymn Harness Key"
  type         = "string"
  default      = "t3_code"
  mutable      = true
}

data "coder_parameter" "hymn_team_id" {
  name         = "hymn_team_id"
  display_name = "Hymn Team ID"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "hymn_member_id" {
  name         = "hymn_member_id"
  display_name = "Hymn Member ID"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "hymn_workspace_id" {
  name         = "hymn_workspace_id"
  display_name = "Hymn Workspace ID"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "hymn_branch" {
  name         = "hymn_branch"
  display_name = "Hymn Branch"
  type         = "string"
  default      = "main"
  mutable      = true
}

data "coder_parameter" "t3_claude_bin" {
  name         = "t3_claude_bin"
  display_name = "Claude Code CLI Binary"
  type         = "string"
  default      = "claude"
  mutable      = true
}

data "coder_parameter" "t3_codex_bin" {
  name         = "t3_codex_bin"
  display_name = "Codex CLI Binary"
  type         = "string"
  default      = "codex"
  mutable      = true
}

data "coder_parameter" "t3_devtools_mcp" {
  name         = "t3_devtools_mcp"
  display_name = "Chrome DevTools MCP Toggle"
  type         = "string"
  default      = "enabled"
  mutable      = true
}

data "coder_parameter" "hymn_credential_volume" {
  name         = "hymn_credential_volume"
  display_name = "Hymn Credential Volume Env"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "hymn_credential_lock_file" {
  name         = "hymn_credential_lock_file"
  display_name = "Hymn Credential Lock File Env"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "anthropic_base_url" {
  name         = "anthropic_base_url"
  display_name = "LiteLLM Anthropic Base URL"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "openai_base_url" {
  name         = "openai_base_url"
  display_name = "LiteLLM OpenAI Base URL"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "hymn_default_model" {
  name         = "hymn_default_model"
  display_name = "Hymn Default Model"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "anthropic_api_key" {
  name         = "anthropic_api_key"
  display_name = "LiteLLM Virtual Key (Anthropic)"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "openai_api_key" {
  name         = "openai_api_key"
  display_name = "LiteLLM Virtual Key (OpenAI)"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "litellm_virtual_key" {
  name         = "litellm_virtual_key"
  display_name = "LiteLLM Virtual Key"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "hymn_local_llm_enabled" {
  name    = "hymn_local_llm_enabled"
  type    = "string"
  default = ""
  mutable = true
}

data "coder_parameter" "hymn_local_llm_provider" {
  name    = "hymn_local_llm_provider"
  type    = "string"
  default = ""
  mutable = true
}

data "coder_parameter" "hymn_local_llm_base_url" {
  name    = "hymn_local_llm_base_url"
  type    = "string"
  default = ""
  mutable = true
}

data "coder_parameter" "hymn_local_llm_model" {
  name    = "hymn_local_llm_model"
  type    = "string"
  default = ""
  mutable = true
}

data "coder_parameter" "hymn_local_llm_air_gapped_fallback" {
  name    = "hymn_local_llm_air_gapped_fallback"
  type    = "string"
  default = ""
  mutable = true
}

data "coder_parameter" "ollama_host" {
  name    = "ollama_host"
  type    = "string"
  default = ""
  mutable = true
}

data "coder_parameter" "hymn_air_gapped_fallback_active" {
  name    = "hymn_air_gapped_fallback_active"
  type    = "string"
  default = ""
  mutable = true
}

data "coder_parameter" "preview_slug" {
  name         = "preview_slug"
  display_name = "Optional Branch Arena Preview Slug"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "preview_port" {
  name         = "preview_port"
  display_name = "Preview Dev Server Port"
  type         = "number"
  default      = "3000"
  mutable      = true
  validation {
    min = 1024
    max = 65535
  }
}

data "coder_parameter" "hymn_blueprint_preset" {
  name         = "hymn_blueprint_preset"
  display_name = "Hymn Workspace Blueprint Preset"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "hymn_cloned_from_snapshot_id" {
  name         = "hymn_cloned_from_snapshot_id"
  display_name = "Hymn Cloned Snapshot ID"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "hymn_blueprint_language_stacks" {
  name         = "hymn_blueprint_language_stacks"
  display_name = "Hymn Blueprint Language Stacks"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "hymn_blueprint_exposed_ports" {
  name         = "hymn_blueprint_exposed_ports"
  display_name = "Hymn Blueprint Exposed Ports"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "hymn_blueprint_ai_tools" {
  name         = "hymn_blueprint_ai_tools"
  display_name = "Hymn Blueprint AI Tools JSON"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "hymn_blueprint_shared_cache_paths" {
  name         = "hymn_blueprint_shared_cache_paths"
  display_name = "Hymn Blueprint Shared Cache Paths"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "hymn_snapshot_commit_sha" {
  name         = "hymn_snapshot_commit_sha"
  display_name = "Hymn Snapshot Commit SHA"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "hymn_snapshot_bundle_b64" {
  name         = "hymn_snapshot_bundle_b64"
  display_name = "Hymn Sanitized Snapshot Bundle (gzip+base64)"
  type         = "string"
  default      = ""
  mutable      = true
}

data "coder_parameter" "hymn_enable_skillshare" {
  name         = "hymn_enable_skillshare"
  display_name = "Enable Skillshare Sync (F1.6)"
  type         = "string"
  default      = "false"
  mutable      = true
}

data "coder_parameter" "hymn_skillshare_source_dir" {
  name         = "hymn_skillshare_source_dir"
  display_name = "Skillshare Repository Source Directory"
  type         = "string"
  default      = ".skillshare"
  mutable      = true
}

data "coder_parameter" "hymn_skillshare_targets" {
  name         = "hymn_skillshare_targets"
  display_name = "Skillshare Sync Targets"
  type         = "string"
  default      = "claude_code,codex,local_ide"
  mutable      = true
}

data "coder_parameter" "hymn_skillshare_rules_locked" {
  name         = "hymn_skillshare_rules_locked"
  display_name = "Lock CLAUDE.md/AGENTS.md/.skillshare Read-Only"
  type         = "string"
  default      = "true"
  mutable      = true
}

locals {
  is_gateway_mode = data.coder_parameter.credential_mount_policy.value == "gateway_virtual_key_only"
  is_byos_mode = (
    data.coder_parameter.credential_mount_policy.value == "per_member_volume" ||
    data.coder_parameter.credential_mount_policy.value == "team_shared_locked_volume"
  )
  effective_credential_volume = trimspace(
    data.coder_parameter.credential_volume.value != ""
    ? data.coder_parameter.credential_volume.value
    : data.coder_parameter.hymn_credential_volume.value
  )
  effective_lock_file = trimspace(
    data.coder_parameter.credential_lock_file.value != ""
    ? data.coder_parameter.credential_lock_file.value
    : data.coder_parameter.hymn_credential_lock_file.value
  )
  mount_byos_volume = local.is_byos_mode && local.effective_credential_volume != ""
  direct_login_flag = local.is_gateway_mode ? "false" : data.coder_parameter.t3_allow_direct_login.value

  clean_preview_slug = lower(trimspace(data.coder_parameter.preview_slug.value))
  has_preview_slug   = can(regex("^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$", local.clean_preview_slug))
  preview_host       = local.has_preview_slug ? "${local.clean_preview_slug}.preview.${lower(trimspace(var.hymn_domain))}" : ""
  preview_entrypoint = var.enable_tls_preview ? "websecure" : "web"
  preview_router     = "hymn-preview-${local.clean_preview_slug}"

  blueprint_exposed_ports = toset([
    for p in compact(split(",", data.coder_parameter.hymn_blueprint_exposed_ports.value)) :
    trimspace(p)
    if can(tonumber(trimspace(p))) && tonumber(trimspace(p)) >= 1024 && tonumber(trimspace(p)) <= 65535
  ])
  clean_team_slug = lower(replace(trimspace(data.coder_parameter.hymn_team_id.value), "/[^a-zA-Z0-9-]/", ""))
  has_shared_cache = trimspace(data.coder_parameter.hymn_blueprint_shared_cache_paths.value) != "" && local.clean_team_slug != ""
  shared_cache_volume_name = local.has_shared_cache ? "hymn-team-${substr(local.clean_team_slug, 0, 12)}-shared-cache" : ""

  preview_labels = local.has_preview_slug ? merge(
    {
      "traefik.enable"                                                 = "true"
      "traefik.docker.network"                                         = var.preview_network
      "traefik.http.routers.${local.preview_router}.rule"              = "Host(`${local.preview_host}`)"
      "traefik.http.routers.${local.preview_router}.entrypoints"       = local.preview_entrypoint
      "traefik.http.routers.${local.preview_router}.priority"          = "100"
      "traefik.http.routers.${local.preview_router}.middlewares"       = "hymn-preview-headers@file"
      "traefik.http.services.${local.preview_router}.loadbalancer.server.port" = "3774"
    },
    var.enable_tls_preview ? {
      "traefik.http.routers.${local.preview_router}.tls" = "true"
    } : {}
  ) : {}

  base_env = [
    "CODER_AGENT_TOKEN=${coder_agent.main.token}",
    "HOME=/home/coder",
    "HYMN_CONTROL_PLANE_URL=http://hymn:8080",
    "HYMN_DOMAIN=${lower(trimspace(var.hymn_domain))}",
    "HYMN_ENABLE_TLS_PREVIEW=${tostring(var.enable_tls_preview)}",
    "REPO_URL=${data.coder_parameter.repo_url.value}",
    "BRANCH=${data.coder_parameter.branch.value}",
    "HYMN_HARNESS=${data.coder_parameter.hymn_harness.value}",
    "HYMN_TEAM_ID=${data.coder_parameter.hymn_team_id.value}",
    "HYMN_MEMBER_ID=${data.coder_parameter.hymn_member_id.value}",
    "HYMN_WORKSPACE_ID=${data.coder_parameter.hymn_workspace_id.value}",
    "HYMN_BRANCH=${data.coder_parameter.hymn_branch.value}",
    "CREDENTIAL_MOUNT_POLICY=${data.coder_parameter.credential_mount_policy.value}",
    "HYMN_CREDENTIAL_VOLUME=${local.effective_credential_volume}",
    "HYMN_CREDENTIAL_LOCK_FILE=${local.effective_lock_file}",
    "T3_CLAUDE_BIN=${data.coder_parameter.t3_claude_bin.value}",
    "T3_CODEX_BIN=${data.coder_parameter.t3_codex_bin.value}",
    "T3_DEVTOOLS_MCP=${data.coder_parameter.t3_devtools_mcp.value}",
    "T3_ALLOW_DIRECT_LOGIN=${local.direct_login_flag}",
    "HYMN_PREVIEW_SLUG=${local.clean_preview_slug}",
    "HYMN_PREVIEW_PORT=${data.coder_parameter.preview_port.value}",
    "HYMN_BLUEPRINT_PRESET=${data.coder_parameter.hymn_blueprint_preset.value}",
    "HYMN_BLUEPRINT_LANGUAGE_STACKS=${data.coder_parameter.hymn_blueprint_language_stacks.value}",
    "HYMN_BLUEPRINT_EXPOSED_PORTS=${data.coder_parameter.hymn_blueprint_exposed_ports.value}",
    "HYMN_BLUEPRINT_AI_TOOLS=${data.coder_parameter.hymn_blueprint_ai_tools.value}",
    "HYMN_BLUEPRINT_SHARED_CACHE_PATHS=${data.coder_parameter.hymn_blueprint_shared_cache_paths.value}",
    "HYMN_CLONED_FROM_SNAPSHOT_ID=${data.coder_parameter.hymn_cloned_from_snapshot_id.value}",
    "HYMN_SNAPSHOT_COMMIT_SHA=${data.coder_parameter.hymn_snapshot_commit_sha.value}",
    "HYMN_SNAPSHOT_BUNDLE_B64=${data.coder_parameter.hymn_snapshot_bundle_b64.value}",
    "HYMN_ENABLE_SKILLSHARE=${data.coder_parameter.hymn_enable_skillshare.value}",
    "HYMN_LOCAL_LLM_ENABLED=${data.coder_parameter.hymn_local_llm_enabled.value}",
    "HYMN_LOCAL_LLM_PROVIDER=${data.coder_parameter.hymn_local_llm_provider.value}",
    "HYMN_LOCAL_LLM_BASE_URL=${data.coder_parameter.hymn_local_llm_base_url.value}",
    "HYMN_LOCAL_LLM_MODEL=${data.coder_parameter.hymn_local_llm_model.value}",
    "HYMN_LOCAL_LLM_AIR_GAPPED_FALLBACK=${data.coder_parameter.hymn_local_llm_air_gapped_fallback.value}",
    "OLLAMA_HOST=${data.coder_parameter.ollama_host.value}",
    "HYMN_AIR_GAPPED_FALLBACK_ACTIVE=${data.coder_parameter.hymn_air_gapped_fallback_active.value}",
    "HYMN_SKILLSHARE_SOURCE_DIR=${data.coder_parameter.hymn_skillshare_source_dir.value}",
    "HYMN_SKILLSHARE_TARGETS=${data.coder_parameter.hymn_skillshare_targets.value}",
    "HYMN_SKILLSHARE_RULES_LOCKED=${data.coder_parameter.hymn_skillshare_rules_locked.value}",
  ]

  gateway_env = local.is_gateway_mode ? [
    "ANTHROPIC_BASE_URL=${data.coder_parameter.anthropic_base_url.value}",
    "OPENAI_BASE_URL=${data.coder_parameter.openai_base_url.value}",
    "HYMN_DEFAULT_MODEL=${data.coder_parameter.hymn_default_model.value}",
    "ANTHROPIC_API_KEY=${data.coder_parameter.anthropic_api_key.value}",
    "OPENAI_API_KEY=${data.coder_parameter.openai_api_key.value}",
    "LITELLM_VIRTUAL_KEY=${data.coder_parameter.litellm_virtual_key.value}",
  ] : []
}

resource "docker_volume" "home_volume" {
  name = "hymn-ws-${data.coder_workspace.me.id}-home"
}

resource "coder_agent" "main" {
  arch           = data.coder_provisioner.me.arch
  os             = "linux"
  dir            = "/home/coder/workspace"
  startup_script = <<-EOT
    set -euo pipefail
    /usr/local/bin/hymn-desk-init.sh
  EOT

  metadata {
    display_name = "CPU Usage"
    key          = "cpu_usage"
    script       = "coder stat cpu"
    interval     = 10
    timeout      = 1
  }

  metadata {
    display_name = "RAM Usage"
    key          = "ram_usage"
    script       = "coder stat mem"
    interval     = 10
    timeout      = 1
  }
}

resource "coder_app" "t3_code" {
  agent_id     = coder_agent.main.id
  slug         = "t3-code"
  display_name = "T3 Code"
  url          = "http://127.0.0.1:3773"
  subdomain    = false
  share        = "owner"
}

resource "coder_app" "preview" {
  count        = local.has_preview_slug ? 1 : 0
  agent_id     = coder_agent.main.id
  slug         = "preview"
  display_name = "Branch Preview"
  url          = "http://127.0.0.1:${data.coder_parameter.preview_port.value}"
  subdomain    = false
  share        = "owner"
}

resource "coder_app" "blueprint_port" {
  for_each     = local.blueprint_exposed_ports
  agent_id     = coder_agent.main.id
  slug         = "port-${each.key}"
  display_name = "Port ${each.key}"
  url          = "http://127.0.0.1:${each.key}"
  subdomain    = false
  share        = "owner"
}

resource "docker_network" "workspace" {
  name = "hymn-private-${data.coder_workspace.me.id}"
}

resource "docker_container" "relay" {
  count    = data.coder_workspace.me.start_count
  name     = "hymn-relay-${data.coder_workspace.me.id}"
  image    = var.workspace_image
  user     = "coder"
  restart  = "unless-stopped"
  read_only = true
  memory    = 64
  init      = true
  entrypoint = ["node", "/usr/local/bin/workspace-network.mjs"]
  env = ["HYMN_RELAY_ID=${data.coder_workspace.me.id}"]
  security_opts = ["no-new-privileges:true"]
  capabilities {
    drop = ["ALL"]
  }
  networks_advanced {
    name = docker_network.workspace.name
    aliases = ["relay-private-${data.coder_workspace.me.id}", "hymn", "coder", "forgejo", "litellm"]
  }
  networks_advanced {
    name = var.preview_network
    aliases = concat(["relay-services-${data.coder_workspace.me.id}"], trimspace(data.coder_parameter.hymn_workspace_id.value) != "" ? ["hymn-ws-${lower(trimspace(data.coder_parameter.hymn_workspace_id.value))}"] : [])
  }
  dynamic "labels" {
    for_each = local.preview_labels
    content {
      label = labels.key
      value = labels.value
    }
  }
}

resource "docker_container" "workspace" {
  count = data.coder_workspace.me.start_count

  image    = var.workspace_image
  name     = "hymn-desk-${data.coder_workspace_owner.me.name}-${lower(data.coder_workspace.me.name)}"
  hostname = "desk-${substr(data.coder_workspace.me.id, 0, 8)}"
  user     = "coder"
  restart  = "unless-stopped"
  init     = true

  # Zero-Secret Physical Baseline: no privileged mode, no docker.sock, no SSH/DB/master keys.
  security_opts = ["no-new-privileges:true"]

  # Hard memory & CPU limits synchronized from Hymn SleepManager / UpdateLimits.
  memory      = tonumber(data.coder_parameter.memory_mb.value)
  memory_swap = tonumber(data.coder_parameter.memory_mb.value)
  cpu_shares  = max(256, floor(tonumber(data.coder_parameter.cpu_millicores.value) * 1024 / 1000))

  entrypoint = ["sh", "-c", replace(replace(coder_agent.main.init_script, "/(localhost|127\\.0\\.0\\.1):7080/", "coder:7080"), "/localhost|127\\.0\\.0\\.1/", "host.docker.internal")]
  depends_on = [docker_container.relay]

  env = concat(local.base_env, local.gateway_env)

  networks_advanced {
    name    = docker_network.workspace.name
    aliases = ["desk-${data.coder_workspace.me.id}"]
  }

  host {
    host = "host.docker.internal"
    ip   = "host-gateway"
  }

  volumes {
    volume_name    = docker_volume.home_volume.name
    container_path = "/home/coder"
  }

  # BYOS named volume mounted directly (never copied statically across workspaces).
  dynamic "volumes" {
    for_each = local.mount_byos_volume ? [1] : []
    content {
      volume_name    = local.effective_credential_volume
      container_path = "/var/lib/hymn/byos-credentials"
    }
  }

  # Team-scoped shared build/dependency cache volume from workspace blueprint recipe.
  dynamic "volumes" {
    for_each = local.has_shared_cache ? [1] : []
    content {
      volume_name    = local.shared_cache_volume_name
      container_path = "/var/cache/hymn-shared"
    }
  }

}
