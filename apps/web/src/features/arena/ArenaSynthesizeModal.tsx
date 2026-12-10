import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState, type SubmitEvent } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type {
  ArenaCandidate,
  ArenaPinComment,
  ArenaSynthesisResponse,
  SynthesisHarnessType,
} from "../../api/types.ts";
import { useCloseFeatureModals } from "../../shared/hooks/useCloseFeatureModals.ts";
import { CloseIcon, GitMergeIcon } from "../../shared/ui/Icons.tsx";

interface ArenaSynthesizeModalProps {
  open: boolean;
  teamId: string;
  topicId: string;
  topicTitle: string;
  deskEnabled: boolean;
  selectedPins: ReadonlyArray<ArenaPinComment>;
  candidates: ReadonlyArray<ArenaCandidate>;
  onSynthesized: (resp: ArenaSynthesisResponse) => void;
  onClose: () => void;
}

export function ArenaSynthesizeModal({
  open,
  teamId,
  topicId,
  topicTitle,
  deskEnabled,
  selectedPins,
  candidates,
  onSynthesized,
  onClose,
}: ArenaSynthesizeModalProps) {
  const queryClient = useQueryClient();
  const [label, setLabel] = useState("Hybrid Final");
  const [instructions, setInstructions] = useState("");
  const [harnessType, setHarnessType] =
    useState<SynthesisHarnessType>("claude_code");
  const [launchDesk, setLaunchDesk] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  useCloseFeatureModals(() => {
    onClose();
  });

  const candByID = new Map(candidates.map((c) => [c.id, c]));

  const synthesizeMutation = useMutation({
    mutationFn: async () => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/arena/topics/{topicId}/synthesize",
        {
          params: { path: { teamId, topicId } },
          body: {
            label: label.trim(),
            pinIds: selectedPins.map((p) => p.id),
            ...(instructions.trim() !== ""
              ? { instructions: instructions.trim() }
              : {}),
            harnessType,
            launchDesk: deskEnabled && launchDesk,
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to synthesize highlights"),
        );
      }
      return res.data;
    },
    onSuccess: (resp) => {
      setErrorMessage(null);
      void queryClient.invalidateQueries({
        queryKey: ["arena-topic", teamId, topicId],
      });
      void queryClient.invalidateQueries({
        queryKey: ["arena-topics", teamId],
      });
      void queryClient.invalidateQueries({
        queryKey: ["arena-syntheses", teamId, topicId],
      });
      if (resp.workspace !== undefined) {
        void queryClient.invalidateQueries({
          queryKey: ["team-workspaces", teamId],
        });
      }
      onSynthesized(resp);
      onClose();
    },
    onError: (err) => {
      setErrorMessage(
        extractApiErrorMessage(err, "Failed to synthesize highlights"),
      );
    },
  });

  if (!open) {
    return null;
  }

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Synthesize highlighted pins"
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
            <GitMergeIcon className="h-4 w-4 text-zinc-300" />
            <h2 className="text-[14px] font-semibold">
              Synthesize Selected Highlights · {topicTitle}
            </h2>
          </div>
          <button
            type="button"
            aria-label="Close synthesis modal"
            onClick={onClose}
            className="flex h-6 w-6 items-center justify-center text-zinc-400 hover:text-zinc-100"
          >
            <CloseIcon className="h-4 w-4" />
          </button>
        </div>

        <form
          className="space-y-3"
          onSubmit={(e: SubmitEvent<HTMLFormElement>) => {
            e.preventDefault();
            synthesizeMutation.mutate();
          }}
        >
          <div>
            <span className="block text-zinc-400">
              Selected highlights ({String(selectedPins.length)})
            </span>
            <ul className="mt-1 max-h-36 divide-y divide-zinc-900 overflow-y-auto border border-zinc-800/80 bg-zinc-900/20">
              {selectedPins.map((pin) => {
                const cand = candByID.get(pin.candidateId);
                return (
                  <li key={pin.id} className="space-y-0.5 px-2.5 py-1.5">
                    <div className="font-mono text-[10px] text-zinc-400">
                      {cand?.label ?? "Candidate"} ({cand?.branchName ?? ""}) · (
                      {String(pin.xPct)}%, {String(pin.yPct)}%)
                    </div>
                    <p className="text-zinc-200">{pin.body}</p>
                  </li>
                );
              })}
            </ul>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <label htmlFor="syn-label" className="block text-zinc-400">
                Synthesized branch label
              </label>
              <input
                id="syn-label"
                required
                value={label}
                onChange={(e) => {
                  setLabel(e.target.value);
                }}
                placeholder="Hybrid Final"
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/60 px-2.5 py-1.5 text-zinc-100"
              />
            </div>

            <div>
              <label htmlFor="syn-harness" className="block text-zinc-400">
                Agent harness
              </label>
              <select
                id="syn-harness"
                value={harnessType}
                onChange={(e) => {
                  const v = e.target.value;
                  if (v === "claude_code" || v === "codex" || v === "t3_code") {
                    setHarnessType(v);
                  }
                }}
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/60 px-2.5 py-1.5 font-mono text-zinc-100"
              >
                <option value="claude_code">claude_code</option>
                <option value="codex">codex</option>
                <option value="t3_code">t3_code</option>
              </select>
            </div>
          </div>

          <div>
            <label htmlFor="syn-instructions" className="block text-zinc-400">
              Merge instructions (optional)
            </label>
            <textarea
              id="syn-instructions"
              rows={2}
              value={instructions}
              onChange={(e) => {
                setInstructions(e.target.value);
              }}
              placeholder="Combine Variant A grid spacing with Variant B drawer motion"
              className="mt-1 w-full border border-zinc-800 bg-zinc-900/60 px-2.5 py-1.5 text-zinc-100"
            />
          </div>

          {deskEnabled && (
            <label className="flex items-center gap-2 text-zinc-300">
              <input
                type="checkbox"
                checked={launchDesk}
                onChange={(e) => {
                  setLaunchDesk(e.target.checked);
                }}
              />
              <span>Launch My Desk workspace on synthesized branch</span>
            </label>
          )}

          {errorMessage !== null && (
            <p
              role="alert"
              className="border border-red-900/70 bg-red-950/30 px-2.5 py-1.5 text-red-300"
            >
              {errorMessage}
            </p>
          )}

          <div className="flex justify-end gap-2 pt-1">
            <button
              type="button"
              onClick={onClose}
              className="border border-zinc-800 px-3 py-1.5 text-zinc-300 hover:bg-zinc-900"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={synthesizeMutation.isPending}
              className="border border-zinc-200 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
            >
              {synthesizeMutation.isPending
                ? "Synthesizing..."
                : "Create Hybrid Branch"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
