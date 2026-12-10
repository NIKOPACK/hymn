import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState, type MouseEvent, type SubmitEvent } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import type {
  PublicReviewArtifact,
  PublicReviewCandidate,
  PublicReviewPin,
  PublicReviewTopicResponse,
  VerifyPublicReviewResponse,
} from "../../api/types.ts";
import {
  ArenaIcon,
  ClockIcon,
  CodeIcon,
  ColumnsIcon,
  ExternalLinkIcon,
  GlobeIcon,
  LockIcon,
  MonitorIcon,
  PinIcon,
  SmartphoneIcon,
  ThumbsUpIcon,
} from "../../shared/ui/Icons.tsx";

interface PublicReviewViewProps {
  shareToken: string;
}

function latestPublicArtifact(
  candidate: PublicReviewCandidate,
): PublicReviewArtifact | undefined {
  return candidate.artifacts[0];
}

function isSafeHttpUrl(raw: string): boolean {
  const trimmed = raw.trim();
  if (trimmed === "") {
    return false;
  }
  try {
    const parsed = new URL(trimmed);
    return parsed.protocol === "http:" || parsed.protocol === "https:";
  } catch {
    return false;
  }
}

function formatJson(raw: string): string {
  const trimmed = raw.trim();
  if (trimmed === "" || trimmed === "{}") {
    return "{}";
  }
  try {
    return JSON.stringify(JSON.parse(trimmed), null, 2);
  } catch {
    return trimmed;
  }
}

function PublicCandidateStage({
  candidate,
  pins,
  interactive,
  onStageClick,
}: {
  candidate: PublicReviewCandidate;
  pins: ReadonlyArray<PublicReviewPin>;
  interactive: boolean;
  onStageClick?: (xPct: number, yPct: number) => void;
}) {
  const art = latestPublicArtifact(candidate);

  const handleClick = (e: MouseEvent<HTMLDivElement>) => {
    if (!interactive || onStageClick === undefined) {
      return;
    }
    const rect = e.currentTarget.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) {
      return;
    }
    const xPct = Math.min(
      100,
      Math.max(
        0,
        Math.round(((e.clientX - rect.left) / rect.width) * 1000) / 10,
      ),
    );
    const yPct = Math.min(
      100,
      Math.max(
        0,
        Math.round(((e.clientY - rect.top) / rect.height) * 1000) / 10,
      ),
    );
    onStageClick(xPct, yPct);
  };

  const renderPins = () =>
    pins.map((pin, idx) => (
      <span
        key={pin.id}
        style={{
          left: `${String(pin.xPct)}%`,
          top: `${String(pin.yPct)}%`,
        }}
        title={`${pin.authorDisplayName}: ${pin.body}`}
        className={`absolute -translate-x-1/2 -translate-y-1/2 flex h-5 w-5 items-center justify-center border font-mono text-[10px] font-medium ${
          pin.isGuest
            ? "border-amber-400 bg-amber-950/90 text-amber-200"
            : "border-emerald-400 bg-emerald-950/90 text-emerald-200"
        }`}
      >
        {String(idx + 1)}
      </span>
    ));

  if (art === undefined) {
    return (
      <div className="flex h-36 items-center justify-between border-t border-zinc-800/70 px-2 text-xs text-zinc-500">
        <span>No preview artifact reported yet</span>
        <span className="font-mono text-[11px]">{candidate.branchName}</span>
      </div>
    );
  }

  if (art.artifactType === "api") {
    return (
      <div className="min-h-[180px] space-y-2 border-t border-zinc-800/70 pt-2.5 text-xs">
        <div className="flex items-center justify-between">
          <span className="inline-flex items-center gap-1.5 font-mono text-[11px] text-zinc-300">
            <CodeIcon className="h-3.5 w-3.5 text-zinc-400" />
            <span>API Preview</span>
          </span>
          <span className="font-mono text-[11px] text-zinc-400">
            {art.status}
          </span>
        </div>
        <pre className="max-h-28 overflow-auto bg-zinc-900/50 p-2 font-mono text-[11px] text-zinc-300">
          {formatJson(art.perfMetricsJson)}
        </pre>
        <pre className="max-h-28 overflow-auto bg-zinc-900/50 p-2 font-mono text-[11px] text-zinc-300">
          {formatJson(art.sampleResponseJson)}
        </pre>
      </div>
    );
  }

  const rawShotUrl = art.screenshots[0] ?? art.screenshotUrl;
  const safeShotUrl = isSafeHttpUrl(rawShotUrl) ? rawShotUrl.trim() : "";
  const safePreviewUrl = isSafeHttpUrl(art.previewUrl)
    ? art.previewUrl.trim()
    : "";
  const safeRecordingUrl = isSafeHttpUrl(art.recordingUrl)
    ? art.recordingUrl.trim()
    : "";
  const safeInstallUrl = isSafeHttpUrl(art.installBinaryUrl)
    ? art.installBinaryUrl.trim()
    : "";

  return (
    <div
      onClick={handleClick}
      role={interactive ? "button" : undefined}
      tabIndex={interactive ? 0 : undefined}
      aria-label={
        interactive
          ? `Click preview stage for ${candidate.label} to place guest pin`
          : undefined
      }
      onKeyDown={(e) => {
        if (interactive && (e.key === "Enter" || e.key === " ")) {
          e.preventDefault();
          onStageClick?.(50, 50);
        }
      }}
      className={`relative min-h-[180px] border-t border-zinc-800/70 bg-zinc-950 pt-2.5 text-xs ${
        interactive ? "cursor-crosshair" : ""
      }`}
    >
      {safeRecordingUrl !== "" ? (
        <video
          controls
          src={safeRecordingUrl}
          className="max-h-48 w-full bg-black"
        />
      ) : safeShotUrl !== "" ? (
        <img
          src={safeShotUrl}
          alt={`${candidate.label} preview`}
          className="h-48 w-full object-cover"
        />
      ) : (
        <div className="flex min-h-[170px] flex-col justify-between p-2">
          <div className="flex items-center justify-between gap-2 text-zinc-400">
            <span className="inline-flex items-center gap-1.5 font-mono text-[11px] text-zinc-300">
              {art.artifactType === "mobile" ? (
                <SmartphoneIcon className="h-3.5 w-3.5" />
              ) : art.artifactType === "desktop" ? (
                <MonitorIcon className="h-3.5 w-3.5" />
              ) : (
                <GlobeIcon className="h-3.5 w-3.5" />
              )}
              <span>{art.artifactType} preview</span>
            </span>
            <div className="flex items-center gap-2">
              {safePreviewUrl !== "" && (
                <a
                  href={safePreviewUrl}
                  target="_blank"
                  rel="noreferrer"
                  onClick={(e) => {
                    e.stopPropagation();
                  }}
                  className="inline-flex items-center gap-1 text-[11px] text-zinc-300 hover:text-zinc-100"
                >
                  <span>Open</span>
                  <ExternalLinkIcon className="h-3 w-3" />
                </a>
              )}
              {safeInstallUrl !== "" && (
                <a
                  href={safeInstallUrl}
                  target="_blank"
                  rel="noreferrer"
                  onClick={(e) => {
                    e.stopPropagation();
                  }}
                  className="inline-flex items-center gap-1 text-[11px] text-zinc-300 hover:text-zinc-100"
                >
                  <span>Install Build</span>
                  <ExternalLinkIcon className="h-3 w-3" />
                </a>
              )}
            </div>
          </div>
          <div className="flex items-center justify-between font-mono text-[11px] text-zinc-500">
            <span>{candidate.previewRouteSlug}</span>
            {interactive && <span>Click stage to drop pin</span>}
          </div>
        </div>
      )}
      {renderPins()}
    </div>
  );
}

function earliestIsoTimestamp(a: string, b?: string): string {
  if (b === undefined || b === "") {
    return a;
  }
  const aMs = Date.parse(a);
  const bMs = Date.parse(b);
  if (Number.isFinite(aMs) && Number.isFinite(bMs)) {
    return bMs < aMs ? b : a;
  }
  return b;
}

export function PublicReviewView({ shareToken }: PublicReviewViewProps) {
  const queryClient = useQueryClient();
  // Hold guestToken strictly in memory (never localStorage) per F4.7 security rules.
  const [guestSession, setGuestSession] =
    useState<VerifyPublicReviewResponse | null>(null);
  const [guestName, setGuestName] = useState("");
  const [accessCode, setAccessCode] = useState("");
  const [gateError, setGateError] = useState<string | null>(null);

  const [compareIds, setCompareIds] = useState<string[]>([]);
  const [compareMode, setCompareMode] = useState<"split" | "slider">("split");
  const [sliderPct, setSliderPct] = useState(50);

  const [pinCandidateId, setPinCandidateId] = useState<string | null>(null);
  const [pinXPct, setPinXPct] = useState(50);
  const [pinYPct, setPinYPct] = useState(50);
  const [pinBody, setPinBody] = useState("");
  const [actionError, setActionError] = useState<string | null>(null);

  const verifyMutation = useMutation({
    mutationFn: async () => {
      const res = await apiClient.POST("/api/v1/public/review/{token}/verify", {
        params: { path: { token: shareToken } },
        body: {
          guestName: guestName.trim(),
          accessCode: accessCode.trim(),
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Unable to unlock review link"),
        );
      }
      return res.data;
    },
    onSuccess: (data) => {
      setGateError(null);
      setAccessCode("");
      setGuestSession(data);
    },
    onError: (err) => {
      setGateError(
        extractApiErrorMessage(err, "Unable to unlock review link"),
      );
    },
  });

  const topicQuery = useQuery({
    queryKey: ["public-review-topic", shareToken, guestSession?.guestToken ?? ""],
    enabled: guestSession !== null,
    queryFn: async () => {
      if (guestSession === null) {
        throw new Error("Guest session not verified");
      }
      const res = await apiClient.GET("/api/v1/public/review/{token}", {
        params: { path: { token: shareToken } },
        headers: {
          Authorization: `Bearer ${guestSession.guestToken}`,
        },
      });
      if (!res.response.ok || res.data === undefined) {
        const message = extractApiErrorMessage(
          res.error,
          "Review link unavailable",
        );
        const status = res.response.status;
        if (
          status === 401 ||
          status === 403 ||
          status === 404 ||
          status === 410
        ) {
          setGateError(message);
          setGuestSession(null);
          queryClient.removeQueries({
            queryKey: ["public-review-topic", shareToken],
          });
        }
        throw new Error(message);
      }
      return res.data;
    },
  });

  const voteMutation = useMutation({
    mutationFn: async ({
      candidateId,
      voted,
    }: {
      candidateId: string;
      voted: boolean;
    }) => {
      if (guestSession === null) {
        throw new Error("Guest session not verified");
      }
      const res = await apiClient.PUT("/api/v1/public/review/{token}/vote", {
        params: { path: { token: shareToken } },
        headers: {
          Authorization: `Bearer ${guestSession.guestToken}`,
        },
        body: { candidateId, voted },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to update guest vote"),
        );
      }
      return res.data;
    },
    onSuccess: (resp) => {
      setActionError(null);
      queryClient.setQueryData<PublicReviewTopicResponse>(
        ["public-review-topic", shareToken, guestSession?.guestToken ?? ""],
        (prev) => {
          if (prev === undefined) {
            return prev;
          }
          return {
            ...prev,
            candidates: prev.candidates.map((c) =>
              c.id === resp.candidateId
                ? {
                    ...c,
                    guestVoteCount: resp.guestVoteCount,
                    callerVoted: resp.callerVoted,
                  }
                : c,
            ),
          };
        },
      );
    },
    onError: (err) => {
      setActionError(
        extractApiErrorMessage(err, "Failed to update guest vote"),
      );
    },
  });

  const pinMutation = useMutation({
    mutationFn: async () => {
      if (guestSession === null || pinCandidateId === null) {
        throw new Error("Select a candidate first");
      }
      const res = await apiClient.POST("/api/v1/public/review/{token}/pins", {
        params: { path: { token: shareToken } },
        headers: {
          Authorization: `Bearer ${guestSession.guestToken}`,
        },
        body: {
          candidateId: pinCandidateId,
          xPct: pinXPct,
          yPct: pinYPct,
          body: pinBody.trim(),
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to submit guest pin"),
        );
      }
      return res.data;
    },
    onSuccess: (createdPin) => {
      setActionError(null);
      setPinBody("");
      setPinCandidateId(null);
      queryClient.setQueryData<PublicReviewTopicResponse>(
        ["public-review-topic", shareToken, guestSession?.guestToken ?? ""],
        (prev) => {
          if (prev === undefined) {
            return prev;
          }
          return {
            ...prev,
            pins: [...prev.pins, createdPin],
          };
        },
      );
    },
    onError: (err) => {
      setActionError(
        extractApiErrorMessage(err, "Failed to submit guest pin"),
      );
    },
  });

  const detail = topicQuery.data;

  const comparedCandidates = useMemo(() => {
    if (detail === undefined || compareIds.length === 0) {
      return [];
    }
    return detail.candidates.filter((c) => compareIds.includes(c.id));
  }, [compareIds, detail]);

  const handleToggleCompare = (candidateId: string) => {
    setCompareIds((prev) => {
      if (prev.includes(candidateId)) {
        return prev.filter((id) => id !== candidateId);
      }
      if (prev.length >= 2) {
        return [prev[1], candidateId].filter(
          (id): id is string => id !== undefined,
        );
      }
      return [...prev, candidateId];
    });
  };

  if (guestSession === null) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-zinc-950 px-4 text-zinc-100">
        <div className="w-full max-w-sm border border-zinc-800 bg-zinc-950 p-6 text-xs">
          <div className="mb-4 flex items-center gap-2 border-b border-zinc-800/80 pb-3">
            <LockIcon className="h-4 w-4 text-zinc-300" />
            <div>
              <h1 className="text-[15px] font-semibold tracking-tight text-zinc-100">
                External Branch Review
              </h1>
              <p className="text-zinc-500">
                Enter your name and 4-digit access code
              </p>
            </div>
          </div>

          <form
            className="space-y-3"
            onSubmit={(e: SubmitEvent<HTMLFormElement>) => {
              e.preventDefault();
              verifyMutation.mutate();
            }}
          >
            <div>
              <label htmlFor="guest-name" className="block text-zinc-400">
                Your name
              </label>
              <input
                id="guest-name"
                required
                value={guestName}
                onChange={(e) => {
                  setGuestName(e.target.value);
                }}
                placeholder="Alex Designer"
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 text-zinc-100"
              />
            </div>

            <div>
              <label htmlFor="guest-code" className="block text-zinc-400">
                4-digit access code
              </label>
              <input
                id="guest-code"
                type="password"
                autoComplete="one-time-code"
                required
                inputMode="numeric"
                maxLength={4}
                value={accessCode}
                onChange={(e) => {
                  setAccessCode(e.target.value);
                }}
                placeholder="4242"
                className="mt-1 w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-sm tracking-widest tabular-nums text-zinc-100"
              />
            </div>

            {gateError !== null && (
              <p
                role="alert"
                className="border border-red-900/70 bg-red-950/30 px-2.5 py-1.5 text-red-300"
              >
                {gateError}
              </p>
            )}

            <button
              type="submit"
              disabled={verifyMutation.isPending}
              className="w-full border border-zinc-200 bg-zinc-100 px-3 py-2 font-medium text-zinc-950 hover:bg-white disabled:opacity-50"
            >
              {verifyMutation.isPending ? "Verifying..." : "Unlock Review"}
            </button>
          </form>
        </div>
      </div>
    );
  }

  return (
    <div className="min-h-screen bg-zinc-950 text-zinc-100">
      <header className="flex flex-wrap items-center justify-between gap-3 border-b border-zinc-800/80 px-6 py-3">
        <div className="flex items-center gap-2.5">
          <ArenaIcon className="h-4 w-4 text-zinc-300" />
          <div>
            <h1 className="text-[15px] font-semibold tracking-tight text-zinc-100">
              {detail?.topic.title ?? guestSession.topicTitle}
            </h1>
            <p className="font-mono text-[11px] text-zinc-400">
              Read-only guest review · {guestSession.guestName}
            </p>
          </div>
        </div>

        <div className="flex items-center gap-3 text-xs">
          <span className="inline-flex items-center gap-1.5 border border-zinc-800 px-2.5 py-1 font-mono text-[11px] tabular-nums text-zinc-400">
            <ClockIcon className="h-3.5 w-3.5" />
            <span>
              Expires{" "}
              {new Date(
                earliestIsoTimestamp(guestSession.expiresAt, detail?.expiresAt),
              ).toLocaleString()}
            </span>
          </span>
          <button
            type="button"
            onClick={() => {
              setAccessCode("");
              setGuestSession(null);
              queryClient.removeQueries({
                queryKey: ["public-review-topic", shareToken],
              });
            }}
            className="border border-zinc-800 px-2.5 py-1 text-zinc-300 hover:bg-zinc-900"
          >
            Lock View
          </button>
        </div>
      </header>

      <main className="mx-auto max-w-6xl space-y-4 p-6 text-xs">
        {topicQuery.isError && (
          <div
            role="alert"
            className="border border-red-900/70 bg-red-950/30 p-3 text-red-200"
          >
            {extractApiErrorMessage(topicQuery.error, "Review link unavailable")}
          </div>
        )}

        {actionError !== null && (
          <div
            role="alert"
            className="border border-red-900/70 bg-red-950/30 p-3 text-red-200"
          >
            {actionError}
          </div>
        )}

        {topicQuery.isPending && (
          <p className="text-zinc-500">Loading branch comparisons...</p>
        )}

        {!topicQuery.isError && detail !== undefined && (
          <>
            {comparedCandidates.length === 2 && (
              <section
                aria-label="Guest side-by-side comparison"
                className="space-y-3 border border-zinc-700 bg-zinc-950 p-4"
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2 font-medium text-zinc-100">
                    <ColumnsIcon className="h-3.5 w-3.5" />
                    <span>
                      {comparedCandidates[0]?.label} vs{" "}
                      {comparedCandidates[1]?.label}
                    </span>
                  </div>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={() => {
                        setCompareMode("split");
                      }}
                      className={`border px-2 py-0.5 ${
                        compareMode === "split"
                          ? "border-zinc-500 bg-zinc-800 text-zinc-100"
                          : "border-zinc-800 text-zinc-400"
                      }`}
                    >
                      Split
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        setCompareMode("slider");
                      }}
                      className={`border px-2 py-0.5 ${
                        compareMode === "slider"
                          ? "border-zinc-500 bg-zinc-800 text-zinc-100"
                          : "border-zinc-800 text-zinc-400"
                      }`}
                    >
                      Slider
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        setCompareIds([]);
                      }}
                      className="border border-zinc-800 px-2 py-0.5 text-zinc-400 hover:text-zinc-200"
                    >
                      Clear
                    </button>
                  </div>
                </div>

                {compareMode === "slider" &&
                comparedCandidates[0] !== undefined &&
                comparedCandidates[1] !== undefined ? (
                  <div className="space-y-2">
                    <label className="flex items-center gap-3 text-zinc-400">
                      <span className="tabular-nums">
                        Reveal balance ({String(sliderPct)}%)
                      </span>
                      <input
                        type="range"
                        min={0}
                        max={100}
                        value={sliderPct}
                        onChange={(e) => {
                          setSliderPct(Number(e.target.value));
                        }}
                        className="w-48 accent-zinc-200"
                      />
                    </label>
                    <div className="relative min-h-[200px] overflow-hidden border-t border-zinc-800/80 pt-2">
                      <PublicCandidateStage
                        candidate={comparedCandidates[1]}
                        pins={detail.pins.filter(
                          (p) => p.candidateId === comparedCandidates[1]?.id,
                        )}
                        interactive={detail.allowPins}
                        onStageClick={(xPct, yPct) => {
                          const right = comparedCandidates[1];
                          if (right !== undefined) {
                            setPinCandidateId(right.id);
                            setPinXPct(xPct);
                            setPinYPct(yPct);
                          }
                        }}
                      />
                      <div
                        style={{
                          clipPath: `inset(0 ${String(100 - sliderPct)}% 0 0)`,
                        }}
                        className="absolute inset-0 bg-zinc-950"
                      >
                        <PublicCandidateStage
                          candidate={comparedCandidates[0]}
                          pins={detail.pins.filter(
                            (p) => p.candidateId === comparedCandidates[0]?.id,
                          )}
                          interactive={detail.allowPins}
                          onStageClick={(xPct, yPct) => {
                            const left = comparedCandidates[0];
                            if (left !== undefined) {
                              setPinCandidateId(left.id);
                              setPinXPct(xPct);
                              setPinYPct(yPct);
                            }
                          }}
                        />
                      </div>
                    </div>
                  </div>
                ) : (
                  <div className="grid gap-4 border-t border-zinc-800/80 pt-3 md:grid-cols-2">
                    {comparedCandidates.map((cand) => (
                      <div key={cand.id} className="space-y-2">
                        <div className="flex items-center justify-between">
                          <span className="font-medium text-zinc-100">
                            {cand.label}
                          </span>
                          <span className="font-mono text-[11px] text-zinc-400">
                            {cand.branchName}
                          </span>
                        </div>
                        <PublicCandidateStage
                          candidate={cand}
                          pins={detail.pins.filter(
                            (p) => p.candidateId === cand.id,
                          )}
                          interactive={detail.allowPins}
                          onStageClick={(xPct, yPct) => {
                            setPinCandidateId(cand.id);
                            setPinXPct(xPct);
                            setPinYPct(yPct);
                          }}
                        />
                      </div>
                    ))}
                  </div>
                )}
              </section>
            )}

            <div className="grid gap-4 lg:grid-cols-2">
              {detail.candidates.map((cand) => {
                const candPins = detail.pins.filter(
                  (p) => p.candidateId === cand.id,
                );
                const isComparing = compareIds.includes(cand.id);
                return (
                  <article
                    key={cand.id}
                    className="space-y-3 border border-zinc-800/80 bg-zinc-900/20 p-4"
                  >
                    <div className="flex flex-wrap items-start justify-between gap-2">
                      <div>
                        <h2 className="text-sm font-medium text-zinc-100">
                          {cand.label}
                        </h2>
                        <p className="font-mono text-[11px] text-zinc-400">
                          {cand.branchName} · {cand.memberDisplayName}
                        </p>
                      </div>

                      <div className="flex items-center gap-1.5">
                        {detail.allowVotes && (
                          <button
                            type="button"
                            disabled={
                              cand.status === "eliminated" ||
                              detail.topic.status !== "open"
                            }
                            onClick={() => {
                              voteMutation.mutate({
                                candidateId: cand.id,
                                voted: !cand.callerVoted,
                              });
                            }}
                            className={`inline-flex items-center gap-1 border px-2 py-1 font-mono text-[11px] ${
                              cand.callerVoted
                                ? "border-emerald-700 bg-emerald-950/40 text-emerald-200"
                                : "border-zinc-800 bg-zinc-950 text-zinc-300 hover:bg-zinc-900"
                            }`}
                          >
                            <ThumbsUpIcon className="h-3 w-3" />
                            <span className="tabular-nums">
                              {String(cand.voteCount + cand.guestVoteCount)}
                            </span>
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={() => {
                            handleToggleCompare(cand.id);
                          }}
                          className={`inline-flex items-center gap-1 border px-2 py-1 text-[11px] ${
                            isComparing
                              ? "border-zinc-400 bg-zinc-800 text-zinc-100"
                              : "border-zinc-800 bg-zinc-950 text-zinc-300 hover:bg-zinc-900"
                          }`}
                        >
                          <ColumnsIcon className="h-3 w-3" />
                          <span>{isComparing ? "Comparing" : "Compare"}</span>
                        </button>
                      </div>
                    </div>

                    <PublicCandidateStage
                      candidate={cand}
                      pins={candPins}
                      interactive={detail.allowPins && cand.status !== "eliminated"}
                      onStageClick={(xPct, yPct) => {
                        setPinCandidateId(cand.id);
                        setPinXPct(xPct);
                        setPinYPct(yPct);
                      }}
                    />

                    {detail.allowPins && cand.status !== "eliminated" && (
                      <div className="border-t border-zinc-800/70 pt-2">
                        <button
                          type="button"
                          onClick={() => {
                            setPinCandidateId(cand.id);
                            setPinXPct(50);
                            setPinYPct(50);
                          }}
                          className="inline-flex items-center gap-1 border border-zinc-800 bg-zinc-950 px-2 py-1 text-[11px] text-zinc-300 hover:bg-zinc-900"
                        >
                          <PinIcon className="h-3 w-3" />
                          <span>Add Pin</span>
                        </button>
                      </div>
                    )}

                    {pinCandidateId === cand.id && (
                      <form
                        className="space-y-2 border border-zinc-800 bg-zinc-950 p-3"
                        onSubmit={(e: SubmitEvent<HTMLFormElement>) => {
                          e.preventDefault();
                          pinMutation.mutate();
                        }}
                      >
                        <div className="font-mono text-[11px] text-zinc-400">
                          Pin coordinates: ({String(pinXPct)}%,{" "}
                          {String(pinYPct)}%)
                        </div>
                        <input
                          required
                          aria-label="Guest pin comment"
                          value={pinBody}
                          onChange={(e) => {
                            setPinBody(e.target.value);
                          }}
                          placeholder="Leave review feedback..."
                          className="w-full border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 text-zinc-100"
                        />
                        <div className="flex justify-end gap-2">
                          <button
                            type="button"
                            onClick={() => {
                              setPinCandidateId(null);
                            }}
                            className="border border-zinc-800 px-2.5 py-1 text-zinc-300"
                          >
                            Cancel
                          </button>
                          <button
                            type="submit"
                            disabled={pinMutation.isPending}
                            className="border border-zinc-200 bg-zinc-100 px-2.5 py-1 font-medium text-zinc-950"
                          >
                            Submit Pin
                          </button>
                        </div>
                      </form>
                    )}

                    {candPins.length > 0 && (
                      <ul className="space-y-1.5 border-t border-zinc-800/70 pt-2">
                        {candPins.map((pin, idx) => (
                          <li
                            key={pin.id}
                            className="bg-zinc-950/70 px-2.5 py-1.5"
                          >
                            <p className="text-zinc-200">
                              <span className="mr-1.5 font-mono text-[11px] text-zinc-400">
                                #{String(idx + 1)} ({String(pin.xPct)}%,{" "}
                                {String(pin.yPct)}%)
                              </span>
                              {pin.body}
                            </p>
                            <p className="font-mono text-[10px] text-zinc-500">
                              {pin.authorDisplayName}
                              {pin.isGuest ? " · guest" : ""}
                            </p>
                          </li>
                        ))}
                      </ul>
                    )}
                  </article>
                );
              })}
            </div>
          </>
        )}
      </main>
    </div>
  );
}
