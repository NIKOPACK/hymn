import { useState } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type {
  ByosAccountSharing,
  GitProvider,
  ModelAuthMode,
  Team,
  User,
} from "../../api/types.ts";
import { LogOutIcon, PlusIcon, LinkIcon } from "../../shared/ui/Icons.tsx";

interface CreateTeamFormProps {
  onCreated: (team: Team) => void;
  onCancel?: () => void;
}

export function CreateTeamForm({ onCreated, onCancel }: CreateTeamFormProps) {
  const [name, setName] = useState("");
  const [gitProvider, setGitProvider] = useState<GitProvider>("github");
  const [modelAuthMode, setModelAuthMode] = useState<ModelAuthMode>("byos");
  const [byosAccountSharing, setByosAccountSharing] =
    useState<ByosAccountSharing>("strict_personal");
  const [gatewayBaseUrl, setGatewayBaseUrl] = useState("");
  const [defaultModel, setDefaultModel] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const handleSubmit = async () => {
    setErrorMessage(null);
    setSubmitting(true);
    try {
      const trimmedGateway = gatewayBaseUrl.trim();
      const trimmedModel = defaultModel.trim();
      const res = await apiClient.POST("/api/v1/teams", {
        body: {
          name: name.trim(),
          gitProvider,
          modelAuthMode,
          byosAccountSharing,
          ...(modelAuthMode === "litellm_gateway" && trimmedGateway.length > 0
            ? { gatewayBaseUrl: trimmedGateway }
            : {}),
          ...(modelAuthMode === "litellm_gateway" && trimmedModel.length > 0
            ? { defaultModel: trimmedModel }
            : {}),
        },
      });
      if (!res.response.ok || res.data === undefined) {
        setErrorMessage(
          extractApiErrorMessage(res.error, "Failed to create team space"),
        );
        return;
      }
      onCreated(res.data);
    } catch (err) {
      setErrorMessage(extractApiErrorMessage(err, "Failed to create team space"));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        void handleSubmit();
      }}
    >
      <div>
        <label htmlFor="team-name-input" className="block text-xs text-zinc-400">
          Team name
        </label>
        <input
          id="team-name-input"
          type="text"
          required
          value={name}
          onChange={(e) => {
            setName(e.target.value);
          }}
          placeholder="Core-App"
          className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 text-[13px] text-zinc-100 placeholder:text-zinc-600 focus:border-zinc-600 focus:outline-none"
        />
      </div>

      <div>
        <span className="block text-xs text-zinc-400">Git provider</span>
        <div className="mt-1 grid grid-cols-3 gap-1.5">
          {(
            [
              { value: "github", label: "GitHub" },
              { value: "gitlab", label: "GitLab" },
              { value: "forgejo", label: "Forgejo" },
            ] as const
          ).map((opt) => (
            <button
              key={opt.value}
              type="button"
              aria-pressed={gitProvider === opt.value}
              onClick={() => {
                setGitProvider(opt.value);
              }}
              className={`border py-1.5 text-xs font-medium transition-colors ${
                gitProvider === opt.value
                  ? "border-zinc-500 bg-zinc-800 text-zinc-100"
                  : "border-zinc-800 bg-zinc-900/40 text-zinc-400 hover:text-zinc-200"
              }`}
            >
              {opt.label}
            </button>
          ))}
        </div>
      </div>

      <div>
        <span className="block text-xs text-zinc-400">Model access track</span>
        <div className="mt-1 grid grid-cols-2 gap-1.5">
          <button
            type="button"
            aria-pressed={modelAuthMode === "byos"}
            onClick={() => {
              setModelAuthMode("byos");
            }}
            className={`border px-2.5 py-1.5 text-left text-xs transition-colors ${
              modelAuthMode === "byos"
                ? "border-zinc-500 bg-zinc-800 text-zinc-100"
                : "border-zinc-800 bg-zinc-900/40 text-zinc-400 hover:text-zinc-200"
            }`}
          >
            BYOS Subscription
          </button>
          <button
            type="button"
            aria-pressed={modelAuthMode === "litellm_gateway"}
            onClick={() => {
              setModelAuthMode("litellm_gateway");
            }}
            className={`border px-2.5 py-1.5 text-left text-xs transition-colors ${
              modelAuthMode === "litellm_gateway"
                ? "border-zinc-500 bg-zinc-800 text-zinc-100"
                : "border-zinc-800 bg-zinc-900/40 text-zinc-400 hover:text-zinc-200"
            }`}
          >
            LiteLLM Gateway
          </button>
        </div>
      </div>

      {modelAuthMode === "byos" ? (
        <div>
          <span className="block text-xs text-zinc-400">
            BYOS credential isolation
          </span>
          <div className="mt-1 grid grid-cols-2 gap-1.5">
            <button
              type="button"
              aria-pressed={byosAccountSharing === "strict_personal"}
              onClick={() => {
                setByosAccountSharing("strict_personal");
              }}
              className={`border px-2.5 py-1.5 text-left text-xs transition-colors ${
                byosAccountSharing === "strict_personal"
                  ? "border-zinc-500 bg-zinc-800 text-zinc-100"
                  : "border-zinc-800 bg-zinc-900/40 text-zinc-400 hover:text-zinc-200"
              }`}
            >
              strict_personal
            </button>
            <button
              type="button"
              aria-pressed={byosAccountSharing === "team_shared"}
              onClick={() => {
                setByosAccountSharing("team_shared");
              }}
              className={`border px-2.5 py-1.5 text-left text-xs transition-colors ${
                byosAccountSharing === "team_shared"
                  ? "border-zinc-500 bg-zinc-800 text-zinc-100"
                  : "border-zinc-800 bg-zinc-900/40 text-zinc-400 hover:text-zinc-200"
              }`}
            >
              team_shared
            </button>
          </div>
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <div>
            <label
              htmlFor="create-gateway-url"
              className="block text-xs text-zinc-400"
            >
              Gateway URL
            </label>
            <input
              id="create-gateway-url"
              type="url"
              value={gatewayBaseUrl}
              onChange={(e) => {
                setGatewayBaseUrl(e.target.value);
              }}
              placeholder="http://litellm:4000"
              className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-zinc-600 focus:outline-none"
            />
            <p className="mt-1 text-[11px] text-zinc-500">
              Leave blank to use deployment default; custom URLs must be allowlisted.
            </p>
          </div>
          <div>
            <label
              htmlFor="create-default-model"
              className="block text-xs text-zinc-400"
            >
              Default model
            </label>
            <input
              id="create-default-model"
              type="text"
              value={defaultModel}
              onChange={(e) => {
                setDefaultModel(e.target.value);
              }}
              placeholder="claude-sonnet-4"
              className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-zinc-600 focus:outline-none"
            />
          </div>
        </div>
      )}

      {errorMessage !== null && (
        <p role="alert" className="text-xs text-red-400">
          {errorMessage}
        </p>
      )}

      <div className="flex items-center justify-end gap-2 pt-1">
        {onCancel !== undefined && (
          <button
            type="button"
            onClick={onCancel}
            className="border border-zinc-800 px-3 py-1.5 text-xs text-zinc-300 hover:bg-zinc-900"
          >
            Cancel
          </button>
        )}
        <button
          type="submit"
          disabled={submitting}
          className="inline-flex items-center gap-1.5 border border-zinc-700 bg-zinc-100 px-3 py-1.5 text-[13px] font-medium text-zinc-950 transition-colors hover:bg-white disabled:opacity-50"
        >
          <PlusIcon className="h-3.5 w-3.5" />
          <span>{submitting ? "Creating..." : "Create team"}</span>
        </button>
      </div>
    </form>
  );
}

interface JoinTeamFormProps {
  onJoined: (team: Team) => void;
  onCancel?: () => void;
}

export function JoinTeamForm({ onJoined, onCancel }: JoinTeamFormProps) {
  const [code, setCode] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const handleSubmit = async () => {
    setErrorMessage(null);
    setSubmitting(true);
    try {
      const res = await apiClient.POST("/api/v1/teams/join", {
        body: { code: code.trim().toUpperCase() },
      });
      if (!res.response.ok || res.data === undefined) {
        setErrorMessage(
          extractApiErrorMessage(res.error, "Failed to join team space"),
        );
        return;
      }
      onJoined(res.data);
    } catch (err) {
      setErrorMessage(extractApiErrorMessage(err, "Failed to join team space"));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        void handleSubmit();
      }}
    >
      <div>
        <label htmlFor="join-code-input" className="block text-xs text-zinc-400">
          Invite code
        </label>
        <input
          id="join-code-input"
          type="text"
          required
          value={code}
          onChange={(e) => {
            setCode(e.target.value.toUpperCase());
          }}
          placeholder="HYMN-XXXX-XXXX-XXXX"
          className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-[13px] text-zinc-100 placeholder:text-zinc-600 focus:border-zinc-600 focus:outline-none"
        />
      </div>

      {errorMessage !== null && (
        <p role="alert" className="text-xs text-red-400">
          {errorMessage}
        </p>
      )}

      <div className="flex items-center justify-end gap-2 pt-1">
        {onCancel !== undefined && (
          <button
            type="button"
            onClick={onCancel}
            className="border border-zinc-800 px-3 py-1.5 text-xs text-zinc-300 hover:bg-zinc-900"
          >
            Cancel
          </button>
        )}
        <button
          type="submit"
          disabled={submitting}
          className="inline-flex items-center gap-1.5 border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-[13px] font-medium text-zinc-100 transition-colors hover:bg-zinc-800 disabled:opacity-50"
        >
          <LinkIcon className="h-3.5 w-3.5" />
          <span>{submitting ? "Joining..." : "Join team"}</span>
        </button>
      </div>
    </form>
  );
}

interface TeamOnboardingScreenProps {
  user: User;
  onTeamSelected: (team: Team) => void;
  onLogout: () => void;
}

export function TeamOnboardingScreen({
  user,
  onTeamSelected,
  onLogout,
}: TeamOnboardingScreenProps) {
  return (
    <div className="min-h-screen bg-zinc-950 px-6 py-10 text-zinc-100">
      <div className="mx-auto max-w-3xl">
        <header className="flex items-center justify-between border-b border-zinc-800/80 pb-4">
          <div>
            <h1 className="text-[15px] font-semibold tracking-tight text-zinc-100">
              Create or join a Team Space
            </h1>
            <p className="mt-0.5 text-xs text-zinc-400">
              {user.displayName} · {user.email} · egalitarian Day-0 baseline
            </p>
          </div>
          <button
            type="button"
            onClick={onLogout}
            className="inline-flex items-center gap-1.5 border border-zinc-800 px-2.5 py-1 text-xs text-zinc-300 hover:bg-zinc-900"
          >
            <LogOutIcon className="h-3.5 w-3.5" />
            <span>Sign out</span>
          </button>
        </header>

        <div className="mt-8 grid grid-cols-1 gap-6 md:grid-cols-2">
          <section className="border border-zinc-800/80 bg-zinc-900/30 p-5">
            <h2 className="text-[13px] font-semibold text-zinc-100">
              Create team space
            </h2>
            <p className="mt-0.5 border-b border-zinc-800/70 pb-3 text-xs text-zinc-400">
              Isolated space with 10 Day-0 capabilities enabled
            </p>
            <div className="mt-4">
              <CreateTeamForm onCreated={onTeamSelected} />
            </div>
          </section>

          <section className="border border-zinc-800/80 bg-zinc-900/30 p-5">
            <h2 className="text-[13px] font-semibold text-zinc-100">
              Join existing team
            </h2>
            <p className="mt-0.5 border-b border-zinc-800/70 pb-3 text-xs text-zinc-400">
              Enter an invite code from a teammate
            </p>
            <div className="mt-4">
              <JoinTeamForm onJoined={onTeamSelected} />
            </div>
          </section>
        </div>
      </div>
    </div>
  );
}
