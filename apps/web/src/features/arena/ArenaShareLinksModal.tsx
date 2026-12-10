import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type SubmitEvent } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type { CreateArenaShareLinkResponse } from "../../api/types.ts";
import { useCloseFeatureModals } from "../../shared/hooks/useCloseFeatureModals.ts";
import {
  CheckIcon,
  CloseIcon,
  CopyIcon,
  LinkIcon,
  TrashIcon,
} from "../../shared/ui/Icons.tsx";

interface ArenaShareLinksModalProps {
  open: boolean;
  teamId: string;
  topicId: string;
  topicTitle: string;
  onClose: () => void;
}

export function ArenaShareLinksModal({
  open,
  teamId,
  topicId,
  topicTitle,
  onClose,
}: ArenaShareLinksModalProps) {
  const queryClient = useQueryClient();
  const [label, setLabel] = useState("");
  const [ttlHours, setTtlHours] = useState("24");
  const [accessCode, setAccessCode] = useState("");
  const [allowPins, setAllowPins] = useState(true);
  const [allowVotes, setAllowVotes] = useState(true);
  const [createdSecret, setCreatedSecret] =
    useState<CreateArenaShareLinkResponse | null>(null);
  const [copiedField, setCopiedField] = useState<"url" | "code" | null>(null);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  useCloseFeatureModals(() => {
    onClose();
  });

  const linksQuery = useQuery({
    queryKey: ["arena-share-links", teamId, topicId],
    enabled: open,
    queryFn: async () => {
      const res = await apiClient.GET(
        "/api/v1/teams/{teamId}/arena/topics/{topicId}/share-links",
        {
          params: { path: { teamId, topicId } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load share links"),
        );
      }
      return res.data.items;
    },
  });

  const createMutation = useMutation({
    mutationFn: async () => {
      const trimmedTtl = ttlHours.trim();
      const parsedHours = trimmedTtl === "" ? 24 : Number(trimmedTtl);
      if (
        !Number.isInteger(parsedHours) ||
        parsedHours < 1 ||
        parsedHours > 168
      ) {
        throw new Error(
          "TTL must be a whole number between 1 and 168 hours",
        );
      }
      const trimmedCode = accessCode.trim();
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/arena/topics/{topicId}/share-links",
        {
          params: { path: { teamId, topicId } },
          body: {
            ...(label.trim() !== "" ? { label: label.trim() } : {}),
            ttlHours: parsedHours,
            ...(trimmedCode !== "" ? { accessCode: trimmedCode } : {}),
            allowPins,
            allowVotes,
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to create share link"),
        );
      }
      return res.data;
    },
    onSuccess: (resp) => {
      setErrorMessage(null);
      setCreatedSecret(resp);
      setCopiedField(null);
      setLabel("");
      setAccessCode("");
      void queryClient.invalidateQueries({
        queryKey: ["arena-share-links", teamId, topicId],
      });
    },
    onError: (err) => {
      setErrorMessage(
        extractApiErrorMessage(err, "Failed to create share link"),
      );
    },
  });

  const revokeMutation = useMutation({
    mutationFn: async (linkId: string) => {
      const res = await apiClient.DELETE(
        "/api/v1/teams/{teamId}/arena/topics/{topicId}/share-links/{linkId}",
        {
          params: { path: { teamId, topicId, linkId } },
        },
      );
      if (!res.response.ok) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to revoke share link"),
        );
      }
    },
    onSuccess: (_data, linkId) => {
      setErrorMessage(null);
      if (createdSecret !== null && createdSecret.link.id === linkId) {
        setCreatedSecret(null);
      }
      void queryClient.invalidateQueries({
        queryKey: ["arena-share-links", teamId, topicId],
      });
    },
    onError: (err) => {
      setErrorMessage(
        extractApiErrorMessage(err, "Failed to revoke share link"),
      );
    },
  });

  if (!open) {
    return null;
  }

  const fullShareUrl =
    createdSecret !== null
      ? typeof window !== "undefined"
        ? `${window.location.origin}${createdSecret.sharePath}`
        : createdSecret.sharePath
      : "";

  const copyText = (field: "url" | "code", value: string) => {
    if (
      typeof navigator === "undefined" ||
      typeof navigator.clipboard === "undefined"
    ) {
      setErrorMessage("Clipboard unavailable in this browser context");
      return;
    }
    void navigator.clipboard
      .writeText(value)
      .then(() => {
        setErrorMessage(null);
        setCopiedField(field);
      })
      .catch((err: unknown) => {
        setErrorMessage(extractApiErrorMessage(err, "Failed to copy value"));
      });
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Shareable external review links"
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 px-4"
      onClick={onClose}
    >
      <div
        className="max-h-[90vh] w-full max-w-lg overflow-y-auto border border-zinc-800 bg-zinc-950 p-5 text-xs text-zinc-100"
        onClick={(e) => {
          e.stopPropagation();
        }}
      >
        <div className="mb-3 flex items-center justify-between border-b border-zinc-800/80 pb-2.5">
          <div className="flex items-center gap-2">
            <LinkIcon className="h-4 w-4 text-zinc-300" />
            <h2 className="text-[14px] font-semibold">
              Shareable Review Links · {topicTitle}
            </h2>
          </div>
          <button
            type="button"
            aria-label="Close share links modal"
            onClick={onClose}
            className="flex h-6 w-6 items-center justify-center text-zinc-400 hover:text-zinc-100"
          >
            <CloseIcon className="h-4 w-4" />
          </button>
        </div>

        <form
          className="space-y-3 border border-zinc-800/80 bg-zinc-900/20 p-3"
          onSubmit={(e: SubmitEvent<HTMLFormElement>) => {
            e.preventDefault();
            createMutation.mutate();
          }}
        >
          <div className="grid gap-2.5 sm:grid-cols-3">
            <div className="sm:col-span-2">
              <label htmlFor="share-label" className="block text-zinc-400">
                Label (optional)
              </label>
              <input
                id="share-label"
                value={label}
                onChange={(e) => {
                  setLabel(e.target.value);
                }}
                placeholder="Client Design Review"
                className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 text-zinc-100"
              />
            </div>

            <div>
              <label htmlFor="share-ttl" className="block text-zinc-400">
                TTL (hours)
              </label>
              <input
                id="share-ttl"
                type="number"
                min={1}
                max={168}
                value={ttlHours}
                onChange={(e) => {
                  setTtlHours(e.target.value);
                }}
                className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono tabular-nums text-zinc-100"
              />
            </div>
          </div>

          <div className="grid gap-2.5 sm:grid-cols-2">
            <div>
              <label htmlFor="share-code" className="block text-zinc-400">
                4-digit access code (auto if blank)
              </label>
              <input
                id="share-code"
                inputMode="numeric"
                maxLength={4}
                value={accessCode}
                onChange={(e) => {
                  setAccessCode(e.target.value);
                }}
                placeholder="Auto-generated"
                className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono tabular-nums text-zinc-100"
              />
            </div>

            <div className="flex flex-col justify-end gap-1.5 pb-1">
              <label className="flex items-center gap-2 text-zinc-300">
                <input
                  type="checkbox"
                  checked={allowPins}
                  onChange={(e) => {
                    setAllowPins(e.target.checked);
                  }}
                />
                <span>Allow guest pin comments</span>
              </label>
              <label className="flex items-center gap-2 text-zinc-300">
                <input
                  type="checkbox"
                  checked={allowVotes}
                  onChange={(e) => {
                    setAllowVotes(e.target.checked);
                  }}
                />
                <span>Allow guest votes</span>
              </label>
            </div>
          </div>

          <div className="flex justify-end">
            <button
              type="submit"
              disabled={createMutation.isPending}
              className="border border-zinc-200 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
            >
              {createMutation.isPending ? "Generating..." : "Create Share Link"}
            </button>
          </div>
        </form>

        {createdSecret !== null && (
          <div className="mt-3 space-y-2 border border-emerald-900/70 bg-emerald-950/20 p-3">
            <p className="font-medium text-emerald-300">
              One-time share link &amp; 4-digit code (copy now; not stored in
              plaintext)
            </p>
            <div className="flex items-center gap-1.5">
              <code className="min-w-0 flex-1 truncate border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-[11px] text-zinc-100">
                {createdSecret.sharePath}
              </code>
              <button
                type="button"
                aria-label="Copy share link URL"
                onClick={() => {
                  copyText("url", fullShareUrl);
                }}
                className="inline-flex items-center gap-1 border border-zinc-700 px-2 py-1 text-zinc-200 hover:bg-zinc-900"
              >
                {copiedField === "url" ? (
                  <CheckIcon className="h-3 w-3 text-emerald-400" />
                ) : (
                  <CopyIcon className="h-3 w-3" />
                )}
                <span>Copy Link</span>
              </button>
            </div>
            <div className="flex items-center justify-between gap-2">
              <span className="font-mono text-zinc-300">
                Access code:{" "}
                <strong className="text-zinc-100 tabular-nums">
                  {createdSecret.accessCode}
                </strong>
              </span>
              <button
                type="button"
                aria-label="Copy access code"
                onClick={() => {
                  copyText("code", createdSecret.accessCode);
                }}
                className="inline-flex items-center gap-1 border border-zinc-700 px-2 py-1 text-zinc-200 hover:bg-zinc-900"
              >
                {copiedField === "code" ? (
                  <CheckIcon className="h-3 w-3 text-emerald-400" />
                ) : (
                  <CopyIcon className="h-3 w-3" />
                )}
                <span>Copy Code</span>
              </button>
            </div>
          </div>
        )}

        {errorMessage !== null && (
          <p
            role="alert"
            className="mt-3 border border-red-900/70 bg-red-950/30 px-2.5 py-1.5 text-red-300"
          >
            {errorMessage}
          </p>
        )}

        <div className="mt-4 space-y-2 border-t border-zinc-800/80 pt-3">
          <div className="flex items-center justify-between text-zinc-400">
            <span>Issued links</span>
            <span className="font-mono tabular-nums">
              {String(linksQuery.data?.length ?? 0)}
            </span>
          </div>

          {linksQuery.isError ? (
            <p role="alert" className="text-red-400">
              {extractApiErrorMessage(
                linksQuery.error,
                "Failed to load share links",
              )}
            </p>
          ) : linksQuery.isPending ? (
            <p className="text-zinc-500">Loading share links...</p>
          ) : linksQuery.data.length === 0 ? (
            <p className="text-zinc-500">
              No shareable review links created for this topic yet.
            </p>
          ) : (
            <ul className="divide-y divide-zinc-900 border border-zinc-800/80">
              {linksQuery.data.map((link) => (
                <li
                  key={link.id}
                  className="flex items-center justify-between gap-2 px-3 py-2"
                >
                  <div className="min-w-0 space-y-0.5">
                    <div className="flex items-center gap-2">
                      <span className="truncate font-medium text-zinc-100">
                        {link.label || "External Review Link"}
                      </span>
                      <span
                        className={`border px-1.5 py-0.5 font-mono text-[10px] uppercase ${
                          link.revoked
                            ? "border-red-900/60 bg-red-950/20 text-red-300"
                            : "border-emerald-900/60 bg-emerald-950/20 text-emerald-300"
                        }`}
                      >
                        {link.revoked ? "revoked" : "active"}
                      </span>
                    </div>
                    <p className="font-mono text-[10px] tabular-nums text-zinc-500">
                      expires {new Date(link.expiresAt).toLocaleString()} ·{" "}
                      {String(link.guestPinCount)} pin(s) ·{" "}
                      {String(link.guestVoteCount)} vote(s)
                    </p>
                  </div>
                  {!link.revoked && (
                    <button
                      type="button"
                      aria-label={`Revoke link ${link.label || link.id}`}
                      disabled={revokeMutation.isPending}
                      onClick={() => {
                        revokeMutation.mutate(link.id);
                      }}
                      className="inline-flex shrink-0 items-center gap-1 border border-zinc-800 px-2 py-1 text-zinc-300 hover:border-red-900 hover:text-red-300"
                    >
                      <TrashIcon className="h-3 w-3" />
                      <span>Revoke</span>
                    </button>
                  )}
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </div>
  );
}
