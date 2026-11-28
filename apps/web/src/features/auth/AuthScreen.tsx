import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type { AuthSessionResponse } from "../../api/types.ts";
import { KeyIcon, ShieldIcon } from "../../shared/ui/Icons.tsx";

interface AuthScreenProps {
  onAuthenticated: (session: AuthSessionResponse) => void;
}

type AuthTab = "login" | "register";

export function AuthScreen({ onAuthenticated }: AuthScreenProps) {
  const [tab, setTab] = useState<AuthTab>("login");
  const [email, setEmail] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [password, setPassword] = useState("");
  const [inviteCode, setInviteCode] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const authConfigQuery = useQuery({
    queryKey: ["auth-config"],
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/auth/config");
      if (!res.response.ok || res.data === undefined) {
        throw new Error("Unable to load authentication configuration");
      }
      return res.data;
    },
  });

  const authConfig = authConfigQuery.data;
  const dbUnavailable = authConfig !== undefined && !authConfig.dbAvailable;
  const inviteRequired =
    authConfig !== undefined &&
    authConfig.registrationMode === "invite_only" &&
    !authConfig.bootstrapRequired;

  const handleSubmit = async () => {
    setErrorMessage(null);
    setSubmitting(true);
    try {
      if (tab === "login") {
        const res = await apiClient.POST("/api/v1/auth/login", {
          body: { email, password },
        });
        if (!res.response.ok || res.data === undefined) {
          setErrorMessage(
            extractApiErrorMessage(res.error, "Sign-in failed"),
          );
          return;
        }
        onAuthenticated(res.data);
        return;
      }

      const trimmedInvite = inviteCode.trim();
      const body =
        trimmedInvite.length > 0
          ? { email, displayName, password, inviteCode: trimmedInvite }
          : { email, displayName, password };
      const res = await apiClient.POST("/api/v1/auth/register", { body });
      if (!res.response.ok || res.data === undefined) {
        setErrorMessage(
          extractApiErrorMessage(res.error, "Registration failed"),
        );
        return;
      }
      onAuthenticated(res.data);
    } catch (err) {
      setErrorMessage(extractApiErrorMessage(err, "Request failed"));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="flex min-h-screen items-center justify-center bg-zinc-950 px-4 text-zinc-100">
      <div className="w-full max-w-sm border border-zinc-800/90 bg-zinc-950 p-6">
        <div className="flex items-center justify-between border-b border-zinc-800/80 pb-4">
          <div>
            <h1 className="text-[15px] font-semibold tracking-tight text-zinc-100">
              Hymn Control Plane
            </h1>
            <p className="mt-0.5 text-xs text-zinc-400">
              {authConfig === undefined
                ? "Loading instance policy..."
                : authConfig.registrationMode === "invite_only"
                  ? "Invite-only registration"
                  : "Open registration"}
            </p>
          </div>
          <ShieldIcon className="h-4 w-4 text-zinc-500" />
        </div>

        {authConfigQuery.isError && (
          <div
            role="alert"
            className="mt-4 flex items-center gap-2 border border-red-900/70 bg-red-950/30 px-3 py-2 text-xs text-red-300"
          >
            <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-red-400" />
            <span>
              {extractApiErrorMessage(
                authConfigQuery.error,
                "SOURCE_UNAVAILABLE: Unable to load authentication configuration.",
              )}
            </span>
          </div>
        )}

        {dbUnavailable && (
          <div
            role="alert"
            className="mt-4 flex items-center gap-2 border border-red-900/70 bg-red-950/30 px-3 py-2 text-xs text-red-300"
          >
            <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-red-400" />
            <span>SOURCE_UNAVAILABLE: PostgreSQL is unreachable.</span>
          </div>
        )}

        {authConfig?.bootstrapRequired === true && tab === "register" && (
          <div className="mt-4 flex items-center gap-2 border border-zinc-800 bg-zinc-900/50 px-3 py-2 text-xs text-zinc-300">
            <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-emerald-400" />
            <span>First account setup: no invite code required.</span>
          </div>
        )}

        <div className="mt-4 grid grid-cols-2 border border-zinc-800/80 bg-zinc-900/40 p-0.5 text-xs">
          <button
            type="button"
            onClick={() => {
              setTab("login");
              setErrorMessage(null);
            }}
            className={`py-1.5 font-medium transition-colors ${
              tab === "login"
                ? "bg-zinc-800 text-zinc-100"
                : "text-zinc-400 hover:text-zinc-200"
            }`}
          >
            Sign in
          </button>
          <button
            type="button"
            onClick={() => {
              setTab("register");
              setErrorMessage(null);
            }}
            className={`py-1.5 font-medium transition-colors ${
              tab === "register"
                ? "bg-zinc-800 text-zinc-100"
                : "text-zinc-400 hover:text-zinc-200"
            }`}
          >
            Register
          </button>
        </div>

        <form
          className="mt-4 space-y-3"
          onSubmit={(e) => {
            e.preventDefault();
            void handleSubmit();
          }}
        >
          <div>
            <label
              htmlFor="auth-email"
              className="block text-xs text-zinc-400"
            >
              Email
            </label>
            <input
              id="auth-email"
              type="email"
              required
              autoComplete="email"
              value={email}
              onChange={(e) => {
                setEmail(e.target.value);
              }}
              placeholder="dev@team.dev"
              className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 text-[13px] text-zinc-100 placeholder:text-zinc-600 focus:border-zinc-600 focus:outline-none"
            />
          </div>

          {tab === "register" && (
            <div>
              <label
                htmlFor="auth-display-name"
                className="block text-xs text-zinc-400"
              >
                Display name
              </label>
              <input
                id="auth-display-name"
                type="text"
                required
                value={displayName}
                onChange={(e) => {
                  setDisplayName(e.target.value);
                }}
                placeholder="Alex Chen"
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 text-[13px] text-zinc-100 placeholder:text-zinc-600 focus:border-zinc-600 focus:outline-none"
              />
            </div>
          )}

          <div>
            <label
              htmlFor="auth-password"
              className="block text-xs text-zinc-400"
            >
              Password
            </label>
            <input
              id="auth-password"
              type="password"
              required
              minLength={8}
              autoComplete={
                tab === "login" ? "current-password" : "new-password"
              }
              value={password}
              onChange={(e) => {
                setPassword(e.target.value);
              }}
              placeholder="Minimum 8 characters"
              className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 text-[13px] text-zinc-100 placeholder:text-zinc-600 focus:border-zinc-600 focus:outline-none"
            />
          </div>

          {tab === "register" && (
            <div>
              <label
                htmlFor="auth-invite-code"
                className="flex items-center justify-between text-xs text-zinc-400"
              >
                <span>Invite code</span>
                <span className="font-mono text-zinc-500">
                  {inviteRequired ? "required" : "optional"}
                </span>
              </label>
              <div className="relative mt-1">
                <input
                  id="auth-invite-code"
                  type="text"
                  required={inviteRequired}
                  value={inviteCode}
                  onChange={(e) => {
                    setInviteCode(e.target.value.toUpperCase());
                  }}
                  placeholder="HYMN-XXXX-XXXX-XXXX"
                  className="w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 pr-8 font-mono text-[13px] text-zinc-100 placeholder:text-zinc-600 focus:border-zinc-600 focus:outline-none"
                />
                <KeyIcon className="pointer-events-none absolute right-2.5 top-2 h-4 w-4 text-zinc-600" />
              </div>
            </div>
          )}

          {errorMessage !== null && (
            <p role="alert" className="text-xs text-red-400">
              {errorMessage}
            </p>
          )}

          <button
            type="submit"
            disabled={submitting || dbUnavailable}
            className="w-full border border-zinc-700 bg-zinc-100 py-1.5 text-[13px] font-medium text-zinc-950 transition-colors hover:bg-white disabled:cursor-not-allowed disabled:opacity-50"
          >
            {submitting
              ? "Working..."
              : tab === "login"
                ? "Sign in"
                : "Create account"}
          </button>
        </form>
      </div>
    </div>
  );
}
