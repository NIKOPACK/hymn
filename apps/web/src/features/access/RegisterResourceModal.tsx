import { useState } from "react";
import type {
  ManagedResourceKind,
  ManagedResourcePolicy,
  PermissionNode,
} from "../../api/types.ts";
import { CloseIcon } from "../../shared/ui/Icons.tsx";

export interface RegisterResourcePayload {
  name: string;
  kind: ManagedResourceKind;
  parentPath: string;
  targetHost?: string;
  targetPort?: number;
  targetUser?: string;
  targetDatabase?: string;
  baseUrl?: string;
  secret?: string;
  hostKeyFingerprint?: string;
  policy?: ManagedResourcePolicy;
}

interface RegisterResourceModalProps {
  open: boolean;
  folderParents: ReadonlyArray<PermissionNode>;
  isPending: boolean;
  error: string | null;
  onSubmit: (payload: RegisterResourcePayload) => void;
  onClose: () => void;
}

export function RegisterResourceModal({
  open,
  folderParents,
  isPending,
  error,
  onSubmit,
  onClose,
}: RegisterResourceModalProps) {
  const [kind, setKind] = useState<ManagedResourceKind>("ssh");
  const [name, setName] = useState("");
  const [parentPath, setParentPath] = useState("/team/resources/staging");
  const [targetHost, setTargetHost] = useState("");
  const [targetPort, setTargetPort] = useState("22");
  const [targetUser, setTargetUser] = useState("");
  const [targetDatabase, setTargetDatabase] = useState("");
  const [baseUrl, setBaseUrl] = useState("");
  const [secret, setSecret] = useState("");
  const [hostKeyFingerprint, setHostKeyFingerprint] = useState("");
  const [maskedColumns, setMaskedColumns] = useState("");
  const [maxRows, setMaxRows] = useState("200");
  const [sqlReadOnly, setSqlReadOnly] = useState(false);
  const [allowedContainers, setAllowedContainers] = useState("");
  const [authHeaderName, setAuthHeaderName] = useState("Authorization");
  const [authScheme, setAuthScheme] = useState("Bearer");

  if (!open) {
    return null;
  }

  const handleKindChange = (nextKind: ManagedResourceKind) => {
    setKind(nextKind);
    if (nextKind === "ssh") {
      setTargetPort("22");
      setParentPath("/team/resources/staging");
    } else if (nextKind === "sql") {
      setTargetPort("5432");
      setParentPath("/team/resources/staging");
    } else if (nextKind === "http_api") {
      setParentPath("/team/resources/api-gateway");
    } else {
      setParentPath("/team/resources/staging");
    }
  };

  const handleSubmit = () => {
    const policy: ManagedResourcePolicy = {};
    if (kind === "sql") {
      const parsedMax = Number.parseInt(maxRows, 10);
      if (!Number.isNaN(parsedMax) && parsedMax > 0) {
        policy.maxRows = parsedMax;
      }
      if (sqlReadOnly) {
        policy.readOnly = true;
      }
      const cols = maskedColumns
        .split(",")
        .map((s) => s.trim())
        .filter((s) => s.length > 0);
      if (cols.length > 0) {
        policy.maskedColumns = cols;
      }
    } else if (kind === "container") {
      const ctrs = allowedContainers
        .split(",")
        .map((s) => s.trim())
        .filter((s) => s.length > 0);
      if (ctrs.length > 0) {
        policy.allowedContainers = ctrs;
      }
    } else if (kind === "http_api") {
      if (authHeaderName.trim() !== "") {
        policy.authHeaderName = authHeaderName.trim();
      }
      if (authScheme.trim() !== "") {
        policy.authScheme = authScheme.trim();
      }
    }

    const parsedPort = Number.parseInt(targetPort, 10);
    onSubmit({
      name: name.trim(),
      kind,
      parentPath,
      ...(targetHost.trim() !== "" ? { targetHost: targetHost.trim() } : {}),
      ...(!Number.isNaN(parsedPort) && parsedPort > 0
        ? { targetPort: parsedPort }
        : {}),
      ...(targetUser.trim() !== "" ? { targetUser: targetUser.trim() } : {}),
      ...(targetDatabase.trim() !== ""
        ? { targetDatabase: targetDatabase.trim() }
        : {}),
      ...(baseUrl.trim() !== "" ? { baseUrl: baseUrl.trim() } : {}),
      ...(secret.trim() !== "" ? { secret: secret.trim() } : {}),
      ...(hostKeyFingerprint.trim() !== ""
        ? { hostKeyFingerprint: hostKeyFingerprint.trim() }
        : {}),
      policy,
    });
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Register managed resource"
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 px-4"
      onClick={onClose}
    >
      <div
        className="max-h-[90vh] w-full max-w-md overflow-y-auto border border-zinc-800 bg-zinc-950 p-5 text-zinc-100"
        onClick={(e) => {
          e.stopPropagation();
        }}
      >
        <div className="mb-3 flex items-center justify-between border-b border-zinc-800 pb-2.5">
          <div>
            <h3 className="text-[14px] font-semibold">
              Register Managed Resource
            </h3>
            <p className="mt-0.5 text-[11px] text-zinc-400">
              Secrets are sealed with AES-256-GCM and never mounted into desks.
            </p>
          </div>
          <button
            type="button"
            aria-label="Close register resource modal"
            onClick={onClose}
            className="flex h-6 w-6 items-center justify-center text-zinc-400 hover:text-zinc-100"
          >
            <CloseIcon className="h-4 w-4" />
          </button>
        </div>

        <form
          className="space-y-3 text-xs"
          onSubmit={(e) => {
            e.preventDefault();
            handleSubmit();
          }}
        >
          <div>
            <span className="block text-zinc-400">Resource kind</span>
            <div className="mt-1 grid grid-cols-4 gap-1.5">
              {(["ssh", "sql", "container", "http_api"] as const).map((k) => (
                <button
                  key={k}
                  type="button"
                  aria-pressed={kind === k}
                  onClick={() => {
                    handleKindChange(k);
                  }}
                  className={`border px-2 py-1.5 font-mono text-[11px] ${
                    kind === k
                      ? "border-zinc-500 bg-zinc-800 text-zinc-100"
                      : "border-zinc-800 bg-zinc-900/40 text-zinc-400 hover:text-zinc-200"
                  }`}
                >
                  {k}
                </button>
              ))}
            </div>
          </div>

          <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
            <div>
              <label htmlFor="res-name" className="block text-zinc-400">
                Resource name
              </label>
              <input
                id="res-name"
                type="text"
                required
                value={name}
                onChange={(e) => {
                  setName(e.target.value);
                }}
                placeholder="Staging Postgres"
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 text-zinc-100 placeholder:text-zinc-600"
              />
            </div>

            <div>
              <label htmlFor="res-parent-path" className="block text-zinc-400">
                ACL tree folder
              </label>
              <select
                id="res-parent-path"
                value={parentPath}
                onChange={(e) => {
                  setParentPath(e.target.value);
                }}
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
              >
                {folderParents.length === 0 ? (
                  <option value="/team/resources/staging">
                    /team/resources/staging
                  </option>
                ) : (
                  folderParents.map((p) => (
                    <option key={p.id} value={p.path}>
                      {p.path}
                    </option>
                  ))
                )}
              </select>
            </div>
          </div>

          {(kind === "ssh" || kind === "sql") && (
            <div className="grid grid-cols-3 gap-2">
              <div className="col-span-2">
                <label htmlFor="res-host" className="block text-zinc-400">
                  Target host
                </label>
                <input
                  id="res-host"
                  type="text"
                  required
                  value={targetHost}
                  onChange={(e) => {
                    setTargetHost(e.target.value);
                  }}
                  placeholder={kind === "ssh" ? "bastion.internal" : "pg.internal"}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
                />
              </div>
              <div>
                <label htmlFor="res-port" className="block text-zinc-400">
                  Port
                </label>
                <input
                  id="res-port"
                  type="number"
                  value={targetPort}
                  onChange={(e) => {
                    setTargetPort(e.target.value);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono tabular-nums text-zinc-100"
                />
              </div>
            </div>
          )}

          {(kind === "ssh" || kind === "sql") && (
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <div>
                <label htmlFor="res-user" className="block text-zinc-400">
                  Target user
                </label>
                <input
                  id="res-user"
                  type="text"
                  value={targetUser}
                  onChange={(e) => {
                    setTargetUser(e.target.value);
                  }}
                  placeholder={kind === "ssh" ? "deploy" : "readonly_user"}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
                />
              </div>

              {kind === "sql" && (
                <div>
                  <label htmlFor="res-db" className="block text-zinc-400">
                    Database name
                  </label>
                  <input
                    id="res-db"
                    type="text"
                    value={targetDatabase}
                    onChange={(e) => {
                      setTargetDatabase(e.target.value);
                    }}
                    placeholder="orders"
                    className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
                  />
                </div>
              )}
            </div>
          )}

          {(kind === "container" || kind === "http_api") && (
            <div>
              <label htmlFor="res-base-url" className="block text-zinc-400">
                {kind === "http_api" ? "Base URL (SSRF-guarded)" : "Runtime endpoint URL (optional)"}
              </label>
              <input
                id="res-base-url"
                type="url"
                required={kind === "http_api"}
                value={baseUrl}
                onChange={(e) => {
                  setBaseUrl(e.target.value);
                }}
                placeholder={
                  kind === "http_api"
                    ? "https://api.internal.example.com"
                    : "http://docker-proxy.internal:2375"
                }
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
              />
            </div>
          )}

          {kind !== "container" && (
            <div>
              <label htmlFor="res-secret" className="block text-zinc-400">
                {kind === "ssh"
                  ? "Private key or SSH password (write-only)"
                  : kind === "sql"
                    ? "Database password or DSN (write-only)"
                    : "Upstream API token (write-only)"}
              </label>
              <input
                id="res-secret"
                type="password"
                value={secret}
                onChange={(e) => {
                  setSecret(e.target.value);
                }}
                placeholder="Sealed on save; never echoed back"
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
              />
            </div>
          )}

          {kind === "ssh" && (
            <div>
              <label htmlFor="res-fingerprint" className="block text-zinc-400">
                Host key fingerprint (SHA256)
              </label>
              <input
                id="res-fingerprint"
                type="text"
                value={hostKeyFingerprint}
                onChange={(e) => {
                  setHostKeyFingerprint(e.target.value);
                }}
                placeholder="SHA256:..."
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
              />
            </div>
          )}

          {kind === "sql" && (
            <div className="space-y-2 border border-zinc-800/80 bg-zinc-900/30 p-2.5">
              <div className="grid grid-cols-2 gap-2">
                <div>
                  <label htmlFor="res-max-rows" className="block text-zinc-400">
                    Max rows (LIMIT)
                  </label>
                  <input
                    id="res-max-rows"
                    type="number"
                    min={1}
                    value={maxRows}
                    onChange={(e) => {
                      setMaxRows(e.target.value);
                    }}
                    className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono tabular-nums text-zinc-100"
                  />
                </div>
                <label className="mt-5 flex items-center gap-2 text-zinc-300">
                  <input
                    type="checkbox"
                    checked={sqlReadOnly}
                    onChange={(e) => {
                      setSqlReadOnly(e.target.checked);
                    }}
                  />
                  <span>Strict read-only</span>
                </label>
              </div>
              <div>
                <label htmlFor="res-masked-cols" className="block text-zinc-400">
                  Extra masked columns (comma-separated)
                </label>
                <input
                  id="res-masked-cols"
                  type="text"
                  value={maskedColumns}
                  onChange={(e) => {
                    setMaskedColumns(e.target.value);
                  }}
                  placeholder="email, tax_id"
                  className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-zinc-100"
                />
              </div>
            </div>
          )}

          {kind === "container" && (
            <div>
              <label htmlFor="res-containers" className="block text-zinc-400">
                Allowed container names (comma-separated)
              </label>
              <input
                id="res-containers"
                type="text"
                value={allowedContainers}
                onChange={(e) => {
                  setAllowedContainers(e.target.value);
                }}
                placeholder="web-staging, worker-1"
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100"
              />
            </div>
          )}

          {kind === "http_api" && (
            <div className="grid grid-cols-2 gap-2">
              <div>
                <label htmlFor="res-auth-header" className="block text-zinc-400">
                  Auth header name
                </label>
                <input
                  id="res-auth-header"
                  type="text"
                  value={authHeaderName}
                  onChange={(e) => {
                    setAuthHeaderName(e.target.value);
                  }}
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-zinc-100"
                />
              </div>
              <div>
                <label htmlFor="res-auth-scheme" className="block text-zinc-400">
                  Auth scheme
                </label>
                <input
                  id="res-auth-scheme"
                  type="text"
                  value={authScheme}
                  onChange={(e) => {
                    setAuthScheme(e.target.value);
                  }}
                  placeholder="Bearer or raw"
                  className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-zinc-100"
                />
              </div>
            </div>
          )}

          {error !== null && (
            <p role="alert" className="text-xs text-red-400">
              {error}
            </p>
          )}

          <div className="flex justify-end gap-2 pt-2">
            <button
              type="button"
              onClick={onClose}
              className="border border-zinc-800 px-3 py-1.5 text-zinc-300 hover:bg-zinc-900"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={isPending}
              className="border border-zinc-700 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
            >
              {isPending ? "Sealing..." : "Register resource"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
