import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ChangeEvent,
  type ClipboardEvent,
  type MouseEvent,
  type SubmitEvent,
} from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type {
  BugAIFixHarnessType,
  BugAIFixStatus,
  BugReport,
  TaskPriority,
} from "../../api/types.ts";
import type { BugReportContext } from "../../shared/bugs.ts";
import {
  BugIcon,
  CloseIcon,
  CpuIcon,
  ExternalLinkIcon,
  GitBranchIcon,
} from "../../shared/ui/Icons.tsx";
import { ReplayPlayer } from "./ReplayPlayer.tsx";

type AnnotationTool = "rect" | "pen" | "text";

interface AnnotationEntry {
  type: AnnotationTool;
  x: number;
  y: number;
  w?: number;
  h?: number;
  text?: string;
  points?: Array<{ x: number; y: number }>;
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
  rrwebReplayEnabled?: boolean;
  onClose: () => void;
  onCreated?: (bug: BugReport) => void;
}

export function BugCaptureModal({
  open,
  teamId,
  initialContext,
  rrwebReplayEnabled = false,
  onClose,
  onCreated,
}: BugCaptureModalProps) {
  const queryClient = useQueryClient();
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const bgImageRef = useRef<HTMLImageElement | null>(null);
  const activePenRef = useRef<Array<{ x: number; y: number }> | null>(null);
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
  const [customBgUrl, setCustomBgUrl] = useState<string | null>(null);
  const [tool, setTool] = useState<AnnotationTool>("rect");
  const [noteText, setNoteText] = useState("Visual mismatch");
  const [annotations, setAnnotations] = useState<AnnotationEntry[]>([]);
  const [replayEventsJson, setReplayEventsJson] = useState("");
  const [drawing, setDrawing] = useState(false);
  const [startPt, setStartPt] = useState<{ x: number; y: number }>({
    x: 0,
    y: 0,
  });
  const [error, setError] = useState<string | null>(null);

  const bgSourceUrl = customBgUrl ?? initialContext?.screenshotUrl ?? "";

  const redrawCanvas = useCallback(
    (items: ReadonlyArray<AnnotationEntry>) => {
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

      const bgImg = bgImageRef.current;
      if (bgImg !== null) {
        try {
          ctx.drawImage(bgImg, 0, 0, canvas.width, canvas.height);
        } catch {
          // Fall back to backdrop if image cannot be drawn cleanly.
        }
      }

      ctx.strokeStyle = "#3f3f46";
      ctx.lineWidth = 1;
      ctx.strokeRect(0.5, 0.5, canvas.width - 1, canvas.height - 1);

      if (bgImg === null) {
        ctx.fillStyle = "#a1a1aa";
        ctx.font = "12px ui-monospace, monospace";
        const line1 =
          previewUrl !== ""
            ? `preview: ${previewUrl.slice(0, 72)}`
            : "preview annotation canvas (640x360)";
        ctx.fillText(line1, 12, 22);
        if (branchName !== "") {
          ctx.fillText(`branch: ${branchName.slice(0, 72)}`, 12, 40);
        }
      }

      for (const item of items) {
        if (item.type === "rect") {
          ctx.strokeStyle = "#f43f5e";
          ctx.lineWidth = 2;
          ctx.strokeRect(item.x, item.y, item.w ?? 0, item.h ?? 0);
        } else if (item.type === "text" && item.text !== undefined) {
          ctx.fillStyle = "#f43f5e";
          ctx.font = "13px system-ui, sans-serif";
          ctx.fillText(item.text, item.x, item.y);
        } else if (
          item.type === "pen" &&
          item.points !== undefined &&
          item.points.length > 0
        ) {
          ctx.strokeStyle = "#f43f5e";
          ctx.lineWidth = 2;
          ctx.beginPath();
          const first = item.points[0];
          if (first !== undefined) {
            ctx.moveTo(first.x, first.y);
            for (let i = 1; i < item.points.length; i += 1) {
              const pt = item.points[i];
              if (pt !== undefined) {
                ctx.lineTo(pt.x, pt.y);
              }
            }
            ctx.stroke();
          }
        }
      }
    },
    [branchName, previewUrl],
  );

  const annotationsRef = useRef<ReadonlyArray<AnnotationEntry>>(annotations);
  const redrawCanvasRef = useRef(redrawCanvas);

  useEffect(() => {
    annotationsRef.current = annotations;
    redrawCanvasRef.current = redrawCanvas;
    if (open) {
      redrawCanvas(annotations);
    }
  }, [annotations, open, redrawCanvas]);

  useEffect(() => {
    if (!open) {
      return;
    }
    const trimmed = bgSourceUrl.trim();
    if (trimmed === "") {
      bgImageRef.current = null;
      redrawCanvasRef.current(annotationsRef.current);
      return;
    }
    let cancelled = false;
    const img = new Image();
    img.crossOrigin = "anonymous";
    img.onload = () => {
      if (cancelled) {
        return;
      }
      bgImageRef.current = img;
      redrawCanvasRef.current(annotationsRef.current);
    };
    img.onerror = () => {
      if (cancelled) {
        return;
      }
      bgImageRef.current = null;
      redrawCanvasRef.current(annotationsRef.current);
    };
    img.src = trimmed;
    return () => {
      cancelled = true;
    };
  }, [bgSourceUrl, open]);

  useEffect(() => {
    if (!drawing) {
      return;
    }
    const handleWindowMouseUp = () => {
      setDrawing(false);
      activePenRef.current = null;
    };
    window.addEventListener("mouseup", handleWindowMouseUp);
    return () => {
      window.removeEventListener("mouseup", handleWindowMouseUp);
    };
  }, [drawing]);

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
          ...(rrwebReplayEnabled && replayEventsJson.trim() !== ""
            ? { replayEventsJson: replayEventsJson.trim() }
            : {}),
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
      void queryClient.invalidateQueries({ queryKey: ["team-triage", teamId] });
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
    if (tool === "text") {
      const label = noteText.trim() || "Bug";
      const next: AnnotationEntry[] = [
        ...annotations,
        { type: "text", x: pt.x, y: pt.y, text: label },
      ];
      setAnnotations(next);
      redrawCanvas(next);
      return;
    }
    setStartPt(pt);
    setDrawing(true);
    if (tool === "pen") {
      const stroke = [pt];
      activePenRef.current = stroke;
      const next: AnnotationEntry[] = [
        ...annotations,
        { type: "pen", x: pt.x, y: pt.y, points: stroke },
      ];
      setAnnotations(next);
      redrawCanvas(next);
    }
  };

  const handleMouseMove = (e: MouseEvent<HTMLCanvasElement>) => {
    if (!drawing || tool !== "pen") {
      return;
    }
    const pt = getCanvasPoint(e);
    if (activePenRef.current !== null) {
      activePenRef.current.push(pt);
    }
    const ctx = canvasRef.current?.getContext("2d") ?? null;
    if (ctx !== null && activePenRef.current !== null) {
      const pts = activePenRef.current;
      const prev = pts[pts.length - 2];
      if (prev !== undefined) {
        ctx.strokeStyle = "#f43f5e";
        ctx.lineWidth = 2;
        ctx.beginPath();
        ctx.moveTo(prev.x, prev.y);
        ctx.lineTo(pt.x, pt.y);
        ctx.stroke();
      }
    }
  };

  const handleMouseUp = (e: MouseEvent<HTMLCanvasElement>) => {
    if (!drawing) {
      return;
    }
    setDrawing(false);
    activePenRef.current = null;
    if (tool === "rect") {
      const pt = getCanvasPoint(e);
      const w = pt.x - startPt.x;
      const h = pt.y - startPt.y;
      const next: AnnotationEntry[] = [
        ...annotations,
        { type: "rect", x: startPt.x, y: startPt.y, w, h },
      ];
      setAnnotations(next);
      redrawCanvas(next);
    }
  };

  const handleMouseLeave = () => {
    if (drawing && tool === "pen") {
      setDrawing(false);
      activePenRef.current = null;
    }
  };

  const handleClearCanvas = () => {
    setAnnotations([]);
    redrawCanvas([]);
  };

  const loadImageFile = (file: File) => {
    if (!file.type.startsWith("image/")) {
      return;
    }
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === "string") {
        setCustomBgUrl(reader.result);
      }
    };
    reader.readAsDataURL(file);
  };

  const handleFileUpload = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (file !== undefined) {
      loadImageFile(file);
    }
    e.target.value = "";
  };

  const handlePaste = (e: ClipboardEvent<HTMLDivElement>) => {
    const items = e.clipboardData.items;
    for (let i = 0; i < items.length; i += 1) {
      const item = items[i];
      if (item?.type.startsWith("image/") === true) {
        const f = item.getAsFile();
        if (f !== null) {
          loadImageFile(f);
          break;
        }
      }
    }
  };

  const handleCaptureScreen = async () => {
    const mediaDevices = navigator.mediaDevices as
      | { getDisplayMedia?: (constraints: MediaStreamConstraints) => Promise<MediaStream> }
      | undefined;
    if (typeof mediaDevices?.getDisplayMedia !== "function") {
      setError("Screen capture is not supported in this browser");
      return;
    }
    let stream: MediaStream | null = null;
    try {
      stream = await mediaDevices.getDisplayMedia({ video: true });
      const video = document.createElement("video");
      video.srcObject = stream;
      video.muted = true;
      await new Promise<void>((resolve, reject) => {
        const timeoutId = window.setTimeout(() => {
          reject(new Error("Screen capture timed out"));
        }, 5000);
        video.onerror = () => {
          window.clearTimeout(timeoutId);
          reject(new Error("Failed to read screen capture stream"));
        };
        video.onloadedmetadata = () => {
          window.clearTimeout(timeoutId);
          void video.play().catch(() => {});
          window.setTimeout(() => {
            const tmp = document.createElement("canvas");
            tmp.width = 640;
            tmp.height = 360;
            const tCtx = tmp.getContext("2d");
            if (tCtx !== null) {
              tCtx.drawImage(video, 0, 0, tmp.width, tmp.height);
              try {
                setCustomBgUrl(tmp.toDataURL("image/png"));
              } catch {
                // Ignore toDataURL errors in restricted contexts.
              }
            }
            resolve();
          }, 80);
        };
      });
    } catch {
      // User dismissed screen picker, permission denied, or stream failed.
    } finally {
      if (stream !== null) {
        stream.getTracks().forEach((t) => {
          t.stop();
        });
      }
    }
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
        className="w-full max-w-2xl border border-zinc-800 bg-zinc-950 p-5 text-xs text-zinc-100"
        onPaste={handlePaste}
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
                <button
                  type="button"
                  onClick={() => {
                    fileInputRef.current?.click();
                  }}
                  className="border border-zinc-800 px-2 py-0.5 font-mono text-[11px] text-zinc-300 hover:bg-zinc-900"
                >
                  Upload Image
                </button>
                <button
                  type="button"
                  onClick={() => {
                    void handleCaptureScreen();
                  }}
                  className="border border-zinc-800 px-2 py-0.5 font-mono text-[11px] text-zinc-300 hover:bg-zinc-900"
                >
                  Capture Screen
                </button>
                <input
                  ref={fileInputRef}
                  type="file"
                  accept="image/*"
                  onChange={handleFileUpload}
                  className="hidden"
                />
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
              width={640}
              height={360}
              aria-label="Bug annotation canvas"
              onMouseDown={handleMouseDown}
              onMouseMove={handleMouseMove}
              onMouseUp={handleMouseUp}
              onMouseLeave={handleMouseLeave}
              className="aspect-video w-full cursor-crosshair border border-zinc-800 bg-zinc-900"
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

          {rrwebReplayEnabled && (
            <div>
              <label htmlFor="bug-replay-json" className="block text-zinc-400">
                Attach 60s Replay Events (JSON)
              </label>
              <textarea
                id="bug-replay-json"
                rows={2}
                value={replayEventsJson}
                onChange={(e) => {
                  setReplayEventsJson(e.target.value);
                }}
                placeholder='[{"type":"snapshot","timestamp":1000,"url":"/checkout"}]'
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-[11px] text-zinc-100 outline-none focus:border-zinc-500"
              />
            </div>
          )}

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

const AI_FIX_STATUS_DOT: Record<BugAIFixStatus, string> = {
  none: "bg-zinc-600",
  queued: "bg-zinc-400",
  running: "bg-amber-400",
  ready_for_retest: "bg-emerald-400",
  failed: "bg-red-400",
};

function isSafeHttpUrl(raw: string): boolean {
  return raw.startsWith("https://") || raw.startsWith("http://");
}

interface BugDetailDrawerProps {
  open: boolean;
  teamId: string;
  bugId: string | null;
  taskId: string | null;
  rrwebReplayEnabled?: boolean;
  bugToAiFixEnabled?: boolean;
  myDeskEnabled?: boolean;
  onOpenWorkspace?: (workspaceId: string) => void;
  onClose: () => void;
}

export function BugDetailDrawer({
  open,
  teamId,
  bugId,
  taskId,
  rrwebReplayEnabled = false,
  bugToAiFixEnabled = false,
  myDeskEnabled = true,
  onOpenWorkspace,
  onClose,
}: BugDetailDrawerProps) {
  const queryClient = useQueryClient();
  const [handoffOpen, setHandoffOpen] = useState(false);
  const [harnessType, setHarnessType] =
    useState<BugAIFixHarnessType>("claude_code");
  const [instructions, setInstructions] = useState("");
  const [launchDesk, setLaunchDesk] = useState(myDeskEnabled);
  const effectiveLaunchDesk = myDeskEnabled && launchDesk;
  const [retestPreviewUrl, setRetestPreviewUrl] = useState("");
  const [aiFixError, setAiFixError] = useState<string | null>(null);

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

  const resolvedBugId = bugId ?? bugByTaskQuery.data?.id ?? null;
  const [trackedBugId, setTrackedBugId] = useState<string | null>(
    resolvedBugId,
  );
  if (trackedBugId !== resolvedBugId) {
    setTrackedBugId(resolvedBugId);
    setHandoffOpen(false);
    setRetestPreviewUrl("");
    setInstructions("");
    setAiFixError(null);
  }

  const bugByIdQuery = useQuery({
    queryKey: ["bug-detail", teamId, resolvedBugId ?? ""],
    enabled: open && resolvedBugId !== null,
    queryFn: async () => {
      if (resolvedBugId === null) {
        throw new Error("no bug selected");
      }
      const res = await apiClient.GET("/api/v1/teams/{teamId}/bugs/{bugId}", {
        params: { path: { teamId, bugId: resolvedBugId } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load bug report"),
        );
      }
      return res.data;
    },
  });

  const bug = bugByIdQuery.data ?? bugByTaskQuery.data;
  const isPending =
    bugId !== null
      ? bugByIdQuery.isPending
      : bugByTaskQuery.isPending ||
        (bugByTaskQuery.data !== null &&
          bugByTaskQuery.data !== undefined &&
          bugByIdQuery.data === undefined &&
          bugByIdQuery.isPending);
  const loadError =
    bugId !== null
      ? bugByIdQuery.error
      : bugByTaskQuery.error ?? bugByIdQuery.error;

  const handoffMutation = useMutation({
    mutationFn: async (targetBugId: string) => {
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/bugs/{bugId}/ai-fix",
        {
          params: { path: { teamId, bugId: targetBugId } },
          body: {
            harnessType,
            launchDesk: effectiveLaunchDesk,
            ...(instructions.trim() !== ""
              ? { instructions: instructions.trim() }
              : {}),
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to hand off bug to AI fix"),
        );
      }
      return res.data;
    },
    onSuccess: (data) => {
      setAiFixError(null);
      setHandoffOpen(false);
      queryClient.setQueryData(["bug-detail", teamId, data.bug.id], data.bug);
      void queryClient.invalidateQueries({ queryKey: ["team-bugs", teamId] });
      void queryClient.invalidateQueries({ queryKey: ["bug-by-task", teamId] });
      void queryClient.invalidateQueries({ queryKey: ["team-tasks", teamId] });
      void queryClient.invalidateQueries({
        queryKey: ["team-workspaces", teamId],
      });
    },
    onError: (err) => {
      setAiFixError(
        err instanceof Error
          ? err.message
          : "Failed to hand off bug to AI fix",
      );
    },
  });

  const markRetestMutation = useMutation({
    mutationFn: async (targetBugId: string) => {
      const trimmedUrl = retestPreviewUrl.trim();
      if (trimmedUrl !== "" && !isSafeHttpUrl(trimmedUrl)) {
        throw new Error("Retest preview URL must start with http:// or https://");
      }
      const res = await apiClient.PATCH(
        "/api/v1/teams/{teamId}/bugs/{bugId}/ai-fix",
        {
          params: { path: { teamId, bugId: targetBugId } },
          body: {
            status: "ready_for_retest",
            ...(trimmedUrl !== "" ? { previewUrl: trimmedUrl } : {}),
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to update AI fix status"),
        );
      }
      return res.data;
    },
    onSuccess: (updatedBug) => {
      setAiFixError(null);
      queryClient.setQueryData(
        ["bug-detail", teamId, updatedBug.id],
        updatedBug,
      );
      void queryClient.invalidateQueries({ queryKey: ["team-bugs", teamId] });
      void queryClient.invalidateQueries({ queryKey: ["bug-by-task", teamId] });
    },
    onError: (err) => {
      setAiFixError(
        err instanceof Error ? err.message : "Failed to update AI fix status",
      );
    },
  });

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
        className={`flex h-full w-full flex-col border-l border-zinc-800 bg-zinc-950 p-5 text-xs text-zinc-100 ${
          rrwebReplayEnabled || bugToAiFixEnabled ? "max-w-lg" : "max-w-md"
        }`}
        onClick={(e) => {
          e.stopPropagation();
        }}
      >
        <div className="mb-4 flex items-center justify-between gap-2 border-b border-zinc-800/80 pb-3">
          <div className="flex items-center gap-2">
            <BugIcon className="h-4 w-4 text-zinc-300" />
            <h2 className="text-[14px] font-semibold">Bug Detail</h2>
          </div>
          <div className="flex items-center gap-2">
            {bugToAiFixEnabled && bug !== undefined && bug !== null && (
              <button
                type="button"
                onClick={() => {
                  setAiFixError(null);
                  setHandoffOpen((prev) => !prev);
                }}
                className="inline-flex items-center gap-1.5 border border-zinc-700 bg-zinc-100 px-2.5 py-1 text-[11px] font-medium text-zinc-950 hover:bg-white"
              >
                <CpuIcon className="h-3.5 w-3.5" />
                <span>Hand off to AI Fix</span>
              </button>
            )}
            <button
              type="button"
              aria-label="Close bug detail drawer"
              onClick={onClose}
              className="flex h-7 w-7 items-center justify-center text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100"
            >
              <CloseIcon className="h-4 w-4" />
            </button>
          </div>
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

              {bugToAiFixEnabled && (handoffOpen || bug.aiFixStatus !== "none") && (
                <section
                  aria-label="AI Fix handoff"
                  className="space-y-3 border border-zinc-800 bg-zinc-900/30 p-3"
                >
                  {bug.aiFixStatus !== "none" && (
                    <div className="space-y-2">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="flex items-center gap-2 font-mono text-[11px]">
                          <span
                            className={`h-1.5 w-1.5 shrink-0 rounded-full ${AI_FIX_STATUS_DOT[bug.aiFixStatus]}`}
                          />
                          <span className="text-zinc-200">
                            AI Fix · {bug.aiFixStatus}
                          </span>
                          {bug.aiFixHarness !== "" && (
                            <span className="text-zinc-500">
                              {bug.aiFixHarness}
                            </span>
                          )}
                        </div>
                        {bug.aiFixWorkspaceId !== undefined &&
                          onOpenWorkspace !== undefined && (
                            <button
                              type="button"
                              onClick={() => {
                                const wsId = bug.aiFixWorkspaceId;
                                if (wsId !== undefined) {
                                  onOpenWorkspace(wsId);
                                  onClose();
                                }
                              }}
                              className="border border-zinc-700 px-2 py-0.5 font-mono text-[11px] text-zinc-200 hover:bg-zinc-900"
                            >
                              Open Workspace
                            </button>
                          )}
                      </div>

                      {bug.aiFixBranch !== "" && (
                        <div className="flex items-center gap-1.5 font-mono text-[11px] text-zinc-300">
                          <GitBranchIcon className="h-3 w-3 text-zinc-500" />
                          <span>{bug.aiFixBranch}</span>
                        </div>
                      )}

                      {bug.aiFixPreviewUrl !== "" && (
                        <div className="flex items-center gap-2 font-mono text-[11px]">
                          <span className="text-zinc-500">Retest Preview</span>
                          {isSafeHttpUrl(bug.aiFixPreviewUrl) ? (
                            <a
                              href={bug.aiFixPreviewUrl}
                              target="_blank"
                              rel="noreferrer"
                              className="inline-flex max-w-[260px] items-center gap-1 truncate text-emerald-300 hover:text-emerald-200"
                            >
                              <span className="truncate">
                                {bug.aiFixPreviewUrl}
                              </span>
                              <ExternalLinkIcon className="h-3 w-3 shrink-0" />
                            </a>
                          ) : (
                            <span className="truncate text-zinc-400">
                              {bug.aiFixPreviewUrl}
                            </span>
                          )}
                        </div>
                      )}

                      {bug.aiFixStatus !== "ready_for_retest" && (
                        <div className="flex flex-wrap items-center gap-2 border-t border-zinc-800/70 pt-2">
                          <input
                            type="url"
                            aria-label="Retest preview URL"
                            value={retestPreviewUrl}
                            onChange={(e) => {
                              setRetestPreviewUrl(e.target.value);
                            }}
                            placeholder="https://fix-bug.preview.hymn.test (optional)"
                            className="min-w-0 flex-1 border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-[11px] text-zinc-100 placeholder:text-zinc-600"
                          />
                          <button
                            type="button"
                            disabled={markRetestMutation.isPending}
                            onClick={() => {
                              setAiFixError(null);
                              markRetestMutation.mutate(bug.id);
                            }}
                            className="border border-zinc-700 px-2 py-1 font-mono text-[11px] text-zinc-200 hover:bg-zinc-900 disabled:opacity-50"
                          >
                            {markRetestMutation.isPending
                              ? "Saving..."
                              : "Mark Ready for Retest"}
                          </button>
                        </div>
                      )}

                      {bug.aiFixPromptSummary !== "" && (
                        <details className="border-t border-zinc-800/70 pt-2">
                          <summary className="cursor-pointer font-mono text-[10px] uppercase tracking-wider text-zinc-500 hover:text-zinc-300">
                            AI Prompt Context
                          </summary>
                          <pre className="mt-1.5 max-h-40 overflow-y-auto whitespace-pre-wrap border border-zinc-800/80 bg-zinc-950 p-2 font-mono text-[11px] text-zinc-300">
                            {bug.aiFixPromptSummary}
                          </pre>
                        </details>
                      )}
                    </div>
                  )}

                  {handoffOpen && (
                    <form
                      onSubmit={(e) => {
                        e.preventDefault();
                        setAiFixError(null);
                        handoffMutation.mutate(bug.id);
                      }}
                      className="space-y-2.5 border-t border-zinc-800/70 pt-2.5"
                    >
                      <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                        <div>
                          <label
                            htmlFor="ai-fix-harness"
                            className="block text-[11px] text-zinc-400"
                          >
                            Harness
                          </label>
                          <select
                            id="ai-fix-harness"
                            aria-label="AI fix harness"
                            value={harnessType}
                            onChange={(e) => {
                              setHarnessType(
                                e.target.value as BugAIFixHarnessType,
                              );
                            }}
                            className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-[11px] text-zinc-100"
                          >
                            <option value="claude_code">Claude Code</option>
                            <option value="codex">Codex</option>
                            <option value="t3_code">T3 Code</option>
                          </select>
                        </div>
                        <label className="mt-4 flex items-center gap-2 text-[11px] text-zinc-300">
                          <input
                            type="checkbox"
                            disabled={!myDeskEnabled}
                            checked={effectiveLaunchDesk}
                            onChange={(e) => {
                              setLaunchDesk(e.target.checked);
                            }}
                          />
                          <span>
                            {myDeskEnabled
                              ? "Launch My Desk"
                              : "Launch My Desk (enable my_desk)"}
                          </span>
                        </label>
                      </div>

                      <div>
                        <label
                          htmlFor="ai-fix-instructions"
                          className="block text-[11px] text-zinc-400"
                        >
                          Additional instructions (optional)
                        </label>
                        <textarea
                          id="ai-fix-instructions"
                          aria-label="AI fix instructions"
                          rows={2}
                          value={instructions}
                          onChange={(e) => {
                            setInstructions(e.target.value);
                          }}
                          placeholder="Add regression test for 390px viewport"
                          className="mt-1 w-full border border-zinc-800 bg-zinc-950 px-2 py-1 text-[11px] text-zinc-100 placeholder:text-zinc-600"
                        />
                      </div>

                      <div className="flex justify-end gap-2">
                        <button
                          type="button"
                          onClick={() => {
                            setHandoffOpen(false);
                          }}
                          className="border border-zinc-800 px-2.5 py-1 text-[11px] text-zinc-400 hover:bg-zinc-900"
                        >
                          Cancel
                        </button>
                        <button
                          type="submit"
                          disabled={handoffMutation.isPending}
                          className="border border-zinc-700 bg-zinc-100 px-2.5 py-1 text-[11px] font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
                        >
                          {handoffMutation.isPending
                            ? "Dispatching..."
                            : "Dispatch AI Fix"}
                        </button>
                      </div>
                    </form>
                  )}

                  {aiFixError !== null && (
                    <p role="alert" className="text-red-400">
                      {aiFixError}
                    </p>
                  )}
                </section>
              )}

              {rrwebReplayEnabled && (
                <ReplayPlayer
                  key={bug.id}
                  replayEventsJson={bug.replayEventsJson}
                  replayDurationMs={bug.replayDurationMs}
                  replayEventCount={bug.replayEventCount}
                  replaySummary={bug.replaySummary}
                />
              )}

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
