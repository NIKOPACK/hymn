import { useState } from "react";
import type { TeamRole } from "../../api/types.ts";
import { CloseIcon, TrashIcon } from "../../shared/ui/Icons.tsx";

interface RoleDeleteModalProps {
  role: TeamRole | null;
  otherRoles: ReadonlyArray<TeamRole>;
  isPending: boolean;
  errorMessage: string | null;
  onConfirm: (opts: {
    roleId: string;
    migrateToRoleId?: string;
    stripRole?: boolean;
  }) => void;
  onClose: () => void;
}

export function RoleDeleteModal({
  role,
  otherRoles,
  isPending,
  errorMessage,
  onConfirm,
  onClose,
}: RoleDeleteModalProps) {
  const [strategy, setStrategy] = useState<"migrate" | "strip">(
    otherRoles.length > 0 ? "migrate" : "strip",
  );
  const [targetRoleId, setTargetRoleId] = useState<string>(
    otherRoles[0]?.id ?? "",
  );

  if (role === null) {
    return null;
  }

  const effectiveStrategy =
    otherRoles.length === 0 ? "strip" : strategy;
  const effectiveTargetId =
    otherRoles.some((r) => r.id === targetRoleId)
      ? targetRoleId
      : (otherRoles[0]?.id ?? "");

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={`Delete role ${role.name}`}
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 px-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-md border border-zinc-800 bg-zinc-950 p-5 text-zinc-100"
        onClick={(e) => {
          e.stopPropagation();
        }}
      >
        <div className="mb-3 flex items-center justify-between border-b border-zinc-800/80 pb-3">
          <h3 className="text-[14px] font-semibold text-zinc-100">
            Delete role: {role.name}
          </h3>
          <button
            type="button"
            aria-label="Close delete role modal"
            onClick={onClose}
            className="flex h-7 w-7 items-center justify-center text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100"
          >
            <CloseIcon className="h-4 w-4" />
          </button>
        </div>

        <p className="text-xs text-zinc-300">
          {String(role.memberCount)} member
          {role.memberCount === 1 ? " is" : "s are"} currently bound to this
          role. Choose how to migrate affected members:
        </p>

        <div className="mt-4 space-y-3">
          {otherRoles.length > 0 && (
            <label className="block border border-zinc-800 bg-zinc-900/30 p-3 text-xs">
              <div className="flex items-center gap-2">
                <input
                  type="radio"
                  name="delete-role-strategy"
                  checked={effectiveStrategy === "migrate"}
                  onChange={() => {
                    setStrategy("migrate");
                  }}
                />
                <span className="font-medium text-zinc-200">
                  Migrate bound members to another role
                </span>
              </div>
              <select
                aria-label="Migration target role"
                disabled={effectiveStrategy !== "migrate"}
                value={effectiveTargetId}
                onChange={(e) => {
                  setTargetRoleId(e.target.value);
                }}
                className="mt-2 w-full border border-zinc-800 bg-zinc-950 px-2 py-1.5 font-mono text-xs text-zinc-100 disabled:opacity-50"
              >
                {otherRoles.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.name}
                  </option>
                ))}
              </select>
            </label>
          )}

          <label className="flex items-start gap-2 border border-zinc-800 bg-zinc-900/30 p-3 text-xs">
            <input
              type="radio"
              name="delete-role-strategy"
              checked={effectiveStrategy === "strip"}
              onChange={() => {
                setStrategy("strip");
              }}
              className="mt-0.5"
            />
            <span className="text-zinc-300">
              Strip role only and preserve each member&apos;s personal ACL
              overrides
            </span>
          </label>
        </div>

        {errorMessage !== null && (
          <p role="alert" className="mt-3 text-xs text-red-400">
            {errorMessage}
          </p>
        )}

        <div className="mt-5 flex items-center justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            className="border border-zinc-800 px-3 py-1.5 text-xs text-zinc-300 hover:bg-zinc-900"
          >
            Cancel
          </button>
          <button
            type="button"
            disabled={isPending}
            onClick={() => {
              if (effectiveStrategy === "migrate" && effectiveTargetId !== "") {
                onConfirm({
                  roleId: role.id,
                  migrateToRoleId: effectiveTargetId,
                });
              } else {
                onConfirm({
                  roleId: role.id,
                  stripRole: true,
                });
              }
            }}
            className="inline-flex items-center gap-1.5 border border-red-900/70 bg-red-950/50 px-3 py-1.5 text-xs text-red-200 hover:bg-red-950 disabled:opacity-50"
          >
            <TrashIcon className="h-3.5 w-3.5" />
            <span>Confirm delete &amp; migrate</span>
          </button>
        </div>
      </div>
    </div>
  );
}
