import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type MouseEvent,
  type SubmitEvent,
} from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type { BugReport, TaskPriority } from "../../api/types.ts";
import type { BugReportContext } from "../../shared/bugs.ts";
import {
  BugIcon,
  CloseIcon,
  ExternalLinkIcon,
  GitBranchIcon,
} from "../../shared/ui/Icons.tsx";

type AnnotationTool = "rect" | "pen" | "text";

interface AnnotationEntry {
  type: AnnotationTool;
  x: number;
  y: number;
  w?: number;
  h?: number;
  text?: string;
}

interface ConsoleErrorEntry {
  message?: string;
  ts?: string;
}

interface NetworkErrorEntry {
  url?: string;
  status?: number;
  error?: string;
  ts?: string;
}

function parseArray<T>(raw: string): T[] {
  const trimmed = raw.trim();
  if (trimmed === "" || trimmed === "[]") {
    return [];
  }
  try {
    const parsed: unknown = JSON.parse(trimmed);
    return Array.isArray(parsed) ? (parsed as T[]) : [];
  } catch {
    return [];
  }
}

interface BugCaptureModalProps {
  open: boolean;
  teamId: string;
  initialContext: BugReportContext | null;
  onClose: () => void;
  onCreated?: (bug: BugReport) => void;
}

export function BugCaptureModal({
  open,
  teamId,
  initialContext,
  onClose,
  onCreated,
}: BugCaptureModalProps) {
  const queryClient = useQueryClient();
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const [title, setTitle] = useState(initialContext?.defaultTitle ?? "");
  const [priority, setPriority] = useState<TaskPriority>("high");
  const [reproSteps, setReproSteps] = useState("");
  const [previewUrl, setPreviewUrl] = useState(
    initialContext?.previewUrl ?? "",
  );
  const [branchName, setBranchName] = useState(
    initialContext?.branchName ?? "",
  );
  const [commitSha, setCommitSha] = useState(initialContext?.commitSha ?? "");
  const [tool, setTool] = useState<AnnotationTool>("rect");
  const [noteText, setNoteText] = useState("Visual mismatch");
  const [annotations, setAnnotations] = useState<AnnotationEntry[]>([]);
  const [drawing, setDrawing] = useState(false);
  const [startPt, setStartPt] = useState<{ x: number; y: number }>({
    x: 0,
    y: 0,
  });
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!open) {
      return;
    }
    const canvas = canvasRef.current;
    if (canvas === null) {
      return;
    }
    const ctx = canvas.getContext("2d");
    if (ctx === null) {
      return;
    }
    ctx.fillStyle = "#18181b";
    ctx.fillRect(0, 0, canvas.width, canvas.height);
    ctx.strokeStyle = "#3f3f46";
    ctx.strokeRect(0.5, 0.5, canvas.width - 1, canvas.height - 1);
    ctx.fillStyle = "#a1a1aa";
    ctx.font = "11px ui-monospace, monospace";
    const line1 =
      previewUrl !== ""
        ? `preview: ${previewUrl.slice(0, 56)}`
        : "preview annotation canvas";
    ctx.fillText(line1, 10, 20);
    if (branchName !== "") {
      ctx.fillText(`branch: ${branchName.slice(0, 56)}`, 10, 36);
    }
  }, [branchName, open, previewUrl]);

  const createMutation = useMutation({
    mutationFn: async () => {
      let screenshotDataUrl = "";
      if (canvasRef.current !== null) {
        try {
          const rawUrl: unknown = canvasRef.current.toDataURL("image/png");
          if (typeof rawUrl === "string") {
            screenshotDataUrl = rawUrl;
          }
        } catch {
          screenshotDataUrl = "";
        }
      }
      const viewport = `${String(window.innerWidth)}x${String(window.innerHeight)}`;
      const res = await apiClient.POST("/api/v1/teams/{teamId}/bugs", {
        params: { path: { teamId } },
        body: {
          title: title.trim(),
          priority,
          reproSteps: reproSteps.trim(),
          ...(initialContext?.repoId !== undefined &&
          initialContext.repoId !== ""
            ? { repoId: initialContext.repoId }
            : {}),
          ...(initialContext?.candidateId !== undefined &&
          initialContext.candidateId !== ""
            ? { candidateId: initialContext.candidateId }
            : {}),
          ...(previewUrl.trim() !== ""
            ? { previewUrl: previewUrl.trim() }
            : {}),
          ...(branchName.trim() !== ""
            ? { branchName: branchName.trim() }
            : {}),
          ...(commitSha.trim() !== "" ? { commitSha: commitSha.trim() } : {}),
          viewport,
          userAgent: navigator.userAgent,
          ...(screenshotDataUrl.startsWith("data:image/")
            ? { screenshotDataUrl }
            : {}),
          annotationsJson: JSON.stringify(annotations),
          consoleErrorsJson: "[]",
          networkErrorsJson: "[]",
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to submit bug report"),
        );
      }
      return res.data;
    },
    onSuccess: (created) => {
      void queryClient.invalidateQueries({ queryKey: ["team-bugs", teamId] });
      void queryClient.invalidateQueries({ queryKey: ["team-tasks", teamId] });
      void queryClient.invalidateQueries({ queryKey: ["qa-previews", teamId] });
      onCreated?.(created);
      onClose();
    },
    onError: (err) => {
      setError(
        err instanceof Error ? err.message : "Failed to submit bug report",
      );
    },
  });

  if (!open) {
    return null;
  }

  const getCanvasPoint = (e: MouseEvent<HTMLCanvasElement>) => {
    const canvas = canvasRef.current;
    if (canvas === null) {
      return { x: 0, y: 0 };
    }
    const rect = canvas.getBoundingClientRect();
    const scaleX = rect.width > 0 ? canvas.width / rect.width : 1;
    const scaleY = rect.height > 0 ? canvas.height / rect.height : 1;
    return {
      x: Math.round((e.clientX - rect.left) * scaleX),
      y: Math.round((e.clientY - rect.top) * scaleY),
    };
  };

  const handleMouseDown = (e: MouseEvent<HTMLCanvasElement>) => {
    const pt = getCanvasPoint(e);
    const ctx = canvasRef.current?.getContext("2d") ?? null;
    if (tool === "text") {
      const label = noteText.trim() || "Bug";
      if (ctx !== null) {
        ctx.fillStyle = "#f43f5e";
        ctx.font = "12px system-ui, sans-serif";
        ctx.fillText(label, pt.x, pt.y);
      }
      setAnnotations((prev) => [
        ...prev,
        { type: "text", x: pt.x, y: pt.y, text: label },
      ]);
      return;
    }
    setStartPt(pt);
    setDrawing(true);
    if (tool === "pen") {
      if (ctx !== null) {
        ctx.strokeStyle = "#f43f5e";
        ctx.lineWidth = 2;
        ctx.beginPath();
        ctx.moveTo(pt.x, pt.y);
      }
      setAnnotations((prev) => [...prev, { type: "pen", x: pt.x, y: pt.y }]);
    }
  };

  const handleMouseMove = (e: MouseEvent<HTMLCanvasElement>) => {
    if (!drawing || tool !== "pen") {
      return;
    }
    const pt = getCanvasPoint(e);
    const ctx = canvasRef.current?.getContext("2d") ?? null;
    if (ctx !== null) {
      ctx.lineTo(pt.x, pt.y);
      ctx.stroke();
    }
  };

  const handleMouseUp = (e: MouseEvent<HTMLCanvasElement>) => {
    if (!drawing) {
      return;
    }
    setDrawing(false);
    if (tool === "rect") {
      const pt = getCanvasPoint(e);
      const w = pt.x - startPt.x;
      const h = pt.y - startPt.y;
      const ctx = canvasRef.current?.getContext("2d") ?? null;
      if (ctx !== null) {
        ctx.strokeStyle = "#f43f5e";
        ctx.lineWidth = 2;
        ctx.strokeRect(startPt.x, startPt.y, w, h);
      }
      setAnnotations((prev) => [
        ...prev,
        { type: "rect", x: startPt.x, y: startPt.y, w, h },
      ]);
    }
  };

  const handleClearCanvas = () => {
    const canvas = canvasRef.current;
    const ctx = canvas?.getContext("2d") ?? null;
    if (canvas !== null && ctx !== null) {
      ctx.fillStyle = "#18181b";
      ctx.fillRect(0, 0, canvas.width, canvas.height);
    }
    setAnnotations([]);
  };

  const handleSubmit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (title.trim() === "") {
      setError("Bug summary is required");
      return;
    }
    setError(null);
    createMutation.mutate();
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Report bug with annotation"
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 px-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-lg border border-zinc-800 bg-zinc-950 p-5 text-xs text-zinc-100"
        onClick={(e) => {
          e.stopPropagation();
        }}
      >
        <div className="mb-3 flex items-center justify-between border-b border-zinc-800/80 pb-2.5">
          <div className="flex items-center gap-2">
            <BugIcon className="h-4 w-4 text-zinc-300" />
            <h2 className="text-[14px] font-semibold">
              Capture Bug Report (F5.2)
            </h2>
          </div>
          <button
            type="button"
            aria-label="Close bug report modal"
            onClick={onClose}
            className="flex h-7 w-7 items-center justify-center text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100"
          >
            <CloseIcon className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="space-y-3">
          <div className="space-y-1.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-1.5">
                {(["rect", "pen", "text"] as const).map((mode) => (
                  <button
                    key={mode}
                    type="button"
                    aria-pressed={tool === mode}
                    onClick={() => {
                      setTool(mode);
                    }}
                    className={`border px-2 py-0.5 font-mono text-[11px] uppercase ${
                      tool === mode
                        ? "border-zinc-500 bg-zinc-800 text-zinc-100"
                        : "border-zinc-800 bg-zinc-950 text-zinc-400 hover:text-zinc-200"
                    }`}
                  >
                    {mode}
                  </button>
                ))}
                <button
                  type="button"
                  onClick={handleClearCanvas}
                  className="border border-zinc-800 px-2 py-0.5 font-mono text-[11px] text-zinc-400 hover:text-zinc-200"
                >
                  Clear
                </button>
              </div>
              <span className="font-mono text-[11px] text-zinc-500">
                {String(annotations.length)} annotation(s)
              </span>
            </div>

            {tool === "text" && (
              <input
                aria-label="Canvas annotation text"
                value={noteText}
                onChange={(e) => {
                  setNoteText(e.target.value);
                }}
                placeholder="Annotation label to stamp on click"
                className="w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-[11px] text-zinc-100"
              />
            )}

            <canvas
              ref={canvasRef}
              width={460}
              height={160}
              aria-label="Bug annotation canvas"
              onMouseDown={handleMouseDown}
              onMouseMove={handleMouseMove}
              onMouseUp={handleMouseUp}
              className="w-full cursor-crosshair border border-zinc-800 bg-zinc-900"
            />
          </div>

          <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
            <div className="sm:col-span-2">
              <label htmlFor="bug-summary" className="block text-zinc-400">
                Summary
              </label>
              <input
                id="bug-summary"
                required
                autoFocus
                value={title}
                onChange={(e) => {
                  setTitle(e.target.value);
                }}
                placeholder="Checkout button clips on 390px mobile viewport"
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 text-zinc-100 outline-none focus:border-zinc-500"
              />
            </div>
            <div>
              <label htmlFor="bug-priority" className="block text-zinc-400">
                Priority
              </label>
              <select
                id="bug-priority"
                value={priority}
                onChange={(e) => {
                  setPriority(e.target.value as TaskPriority);
                }}
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1.5 text-zinc-100"
              >
                <option value="low">low</option>
                <option value="medium">medium</option>
                <option value="high">high</option>
                <option value="urgent">urgent</option>
              </select>
            </div>
          </div>

          <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
            <div>
              <label htmlFor="bug-branch" className="block text-zinc-400">
                Branch
              </label>
              <input
                id="bug-branch"
                value={branchName}
                onChange={(e) => {
                  setBranchName(e.target.value);
                }}
                placeholder="arena/option-a"
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-zinc-100"
              />
            </div>
            <div>
              <label htmlFor="bug-commit" className="block text-zinc-400">
                Commit SHA
              </label>
              <input
                id="bug-commit"
                value={commitSha}
                onChange={(e) => {
                  setCommitSha(e.target.value);
                }}
                placeholder="abc1234"
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-zinc-100"
              />
            </div>
            <div>
              <label htmlFor="bug-preview-url" className="block text-zinc-400">
                Preview URL
              </label>
              <input
                id="bug-preview-url"
                value={previewUrl}
                onChange={(e) => {
                  setPreviewUrl(e.target.value);
                }}
                placeholder="https://arena-abc.preview.localhost"
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2 py-1 font-mono text-zinc-100"
              />
            </div>
          </div>

          <div>
            <label htmlFor="bug-repro" className="block text-zinc-400">
              Repro steps
            </label>
            <textarea
              id="bug-repro"
              rows={2}
              value={reproSteps}
              onChange={(e) => {
                setReproSteps(e.target.value);
              }}
              placeholder="1. Open /checkout on mobile preview&#10;2. Tap Pay button"
              className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 text-zinc-100 outline-none focus:border-zinc-500"
            />
          </div>

          {error !== null && (
            <p role="alert" className="text-red-400">
              {error}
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
              disabled={createMutation.isPending}
              className="border border-zinc-700 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
            >
              {createMutation.isPending ? "Submitting..." : "Submit Bug"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}

interface BugDetailDrawerProps {
  open: boolean;
  teamId: string;
  bugId: string | null;
  taskId: string | null;
  onClose: () => void;
}

export function BugDetailDrawer({
  open,
  teamId,
  bugId,
  taskId,
  onClose,
}: BugDetailDrawerProps) {
  const bugByIdQuery = useQuery({
    queryKey: ["bug-detail", teamId, bugId ?? ""],
    enabled: open && bugId !== null,
    queryFn: async () => {
      if (bugId === null) {
        throw new Error("no bug selected");
      }
      const res = await apiClient.GET("/api/v1/teams/{teamId}/bugs/{bugId}", {
        params: { path: { teamId, bugId } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load bug report"),
        );
      }
      return res.data;
    },
  });

  const bugByTaskQuery = useQuery({
    queryKey: ["bug-by-task", teamId, taskId ?? ""],
    enabled: open && bugId === null && taskId !== null,
    queryFn: async () => {
      if (taskId === null) {
        return null;
      }
      const res = await apiClient.GET("/api/v1/teams/{teamId}/bugs", {
        params: {
          path: { teamId },
          query: { taskId },
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load bug report"),
        );
      }
      return res.data.items[0] ?? null;
    },
  });

  const bug = bugId !== null ? bugByIdQuery.data : bugByTaskQuery.data;
  const isPending =
    bugId !== null ? bugByIdQuery.isPending : bugByTaskQuery.isPending;
  const loadError =
    bugId !== null ? bugByIdQuery.error : bugByTaskQuery.error;

  const annotations = useMemo(
    () =>
      bug === undefined || bug === null
        ? []
        : parseArray<AnnotationEntry>(bug.annotationsJson),
    [bug],
  );
  const consoleErrors = useMemo(
    () =>
      bug === undefined || bug === null
        ? []
        : parseArray<ConsoleErrorEntry>(bug.consoleErrorsJson),
    [bug],
  );
  const networkErrors = useMemo(
    () =>
      bug === undefined || bug === null
        ? []
        : parseArray<NetworkErrorEntry>(bug.networkErrorsJson),
    [bug],
  );

  if (!open) {
    return null;
  }

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Bug report detail"
      className="fixed inset-0 z-50 flex justify-end bg-black/60"
      onClick={onClose}
    >
      <aside
        className="flex h-full w-full max-w-md flex-col border-l border-zinc-800 bg-zinc-950 p-5 text-xs text-zinc-100"
        onClick={(e) => {
          e.stopPropagation();
        }}
      >
        <div className="mb-4 flex items-center justify-between border-b border-zinc-800/80 pb-3">
          <div className="flex items-center gap-2">
            <BugIcon className="h-4 w-4 text-zinc-300" />
            <h2 className="text-[14px] font-semibold">Bug Detail</h2>
          </div>
          <button
            type="button"
            aria-label="Close bug detail drawer"
            onClick={onClose}
            className="flex h-7 w-7 items-center justify-center text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100"
          >
            <CloseIcon className="h-4 w-4" />
          </button>
        </div>

        <div className="flex-1 space-y-4 overflow-y-auto pr-1">
          {isPending ? (
            <p className="text-zinc-500">Loading bug report...</p>
          ) : loadError !== null ? (
            <p role="alert" className="text-red-400">
              {loadError instanceof Error
                ? loadError.message
                : "Failed to load bug report"}
            </p>
          ) : bug === undefined || bug === null ? (
            <p className="text-zinc-500">
              No detailed BugReport payload attached to this bug task card.
            </p>
          ) : (
            <>
              <div className="space-y-1">
                <div className="flex flex-wrap items-center gap-2 font-mono text-[11px] text-zinc-400">
                  <span>#{String(bug.taskSeqNumber)}</span>
                  <span className="border border-zinc-800 px-1.5 py-0.5 uppercase text-zinc-300">
                    {bug.taskStatus}
                  </span>
                  <span className="border border-zinc-800 px-1.5 py-0.5 uppercase text-zinc-300">
                    {bug.taskPriority}
                  </span>
                </div>
                <h3 className="text-sm font-medium text-zinc-100">
                  {bug.taskTitle}
                </h3>
                <p className="text-[11px] text-zinc-500">
                  Reported by {bug.reporterDisplayName || "teammate"}
                </p>
              </div>

              {bug.screenshotDataUrl !== "" && (
                <div className="space-y-1">
                  <p className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                    Annotated Screenshot ({String(annotations.length)}{" "}
                    annotations)
                  </p>
                  <img
                    src={bug.screenshotDataUrl}
                    alt={`Bug #${String(bug.taskSeqNumber)} screenshot`}
                    className="max-h-56 w-full border border-zinc-800 object-contain bg-zinc-900"
                  />
                </div>
              )}

              <div className="space-y-1.5 border border-zinc-800/80 bg-zinc-900/20 p-3 font-mono text-[11px]">
                {bug.branchName !== "" && (
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-zinc-500">Branch</span>
                    <span className="inline-flex items-center gap-1 text-zinc-200">
                      <GitBranchIcon className="h-3 w-3" />
                      {bug.branchName}
                    </span>
                  </div>
                )}
                {bug.commitSha !== "" && (
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-zinc-500">Commit</span>
                    <span className="text-zinc-200">
                      {bug.commitSha.slice(0, 12)}
                    </span>
                  </div>
                )}
                {bug.viewport !== "" && (
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-zinc-500">Viewport</span>
                    <span className="text-zinc-200">{bug.viewport}</span>
                  </div>
                )}
                {bug.previewUrl !== "" && (
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-zinc-500">Preview</span>
                    {bug.previewUrl.startsWith("https://") ||
                    bug.previewUrl.startsWith("http://") ? (
                      <a
                        href={bug.previewUrl}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex max-w-[240px] items-center gap-1 truncate text-zinc-200 hover:text-white"
                      >
                        <span className="truncate">{bug.previewUrl}</span>
                        <ExternalLinkIcon className="h-3 w-3 shrink-0" />
                      </a>
                    ) : (
                      <span className="max-w-[240px] truncate text-zinc-400">
                        {bug.previewUrl}
                      </span>
                    )}
                  </div>
                )}
                {bug.userAgent !== "" && (
                  <div className="pt-1 text-[10px] text-zinc-500">
                    UA: {bug.userAgent}
                  </div>
                )}
              </div>

              {bug.reproSteps !== "" && (
                <div className="space-y-1">
                  <p className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                    Repro Steps
                  </p>
                  <pre className="whitespace-pre-wrap border border-zinc-800/80 bg-zinc-900/20 p-2.5 font-mono text-[11px] text-zinc-300">
                    {bug.reproSteps}
                  </pre>
                </div>
              )}

              <div className="space-y-1">
                <p className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                  Console Errors ({String(consoleErrors.length)})
                </p>
                {consoleErrors.length === 0 ? (
                  <p className="text-zinc-600">None captured</p>
                ) : (
                  <ul className="space-y-1 border border-zinc-800/80 bg-zinc-900/20 p-2 font-mono text-[11px] text-red-300">
                    {consoleErrors.map((ce, idx) => (
                      <li key={idx}>{ce.message ?? JSON.stringify(ce)}</li>
                    ))}
                  </ul>
                )}
              </div>

              <div className="space-y-1">
                <p className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                  Network Errors ({String(networkErrors.length)})
                </p>
                {networkErrors.length === 0 ? (
                  <p className="text-zinc-600">None captured</p>
                ) : (
                  <ul className="space-y-1 border border-zinc-800/80 bg-zinc-900/20 p-2 font-mono text-[11px] text-amber-300">
                    {networkErrors.map((ne, idx) => (
                      <li key={idx}>
                        {String(ne.status ?? 0)} · {ne.url ?? "unknown"}
                        {ne.error !== undefined ? ` (${ne.error})` : ""}
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            </>
          )}
        </div>
      </aside>
    </div>
  );
}
