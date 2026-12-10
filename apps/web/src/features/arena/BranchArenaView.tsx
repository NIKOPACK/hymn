import { safeHttpUrl } from "../../shared/url.ts";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState, type MouseEvent, type SubmitEvent } from "react";
import { apiClient, extractApiErrorMessage } from "../../api/client.ts";
import {
  hasCapability,
  type AdoptArenaCandidateResponse,
  type ArenaCandidate,
  type ArenaPinComment,
  type ArenaSynthesis,
  type ArenaTopicDetail,
  type ArenaTopicSummary,
  type ArenaVoteResponse,
  type BuilderEngine,
  type GitRepository,
  type PersonalWorkspace,
  type PreviewArtifact,
  type PreviewArtifactStatus,
  type PreviewArtifactType,
  type TaskCard,
  type Team,
} from "../../api/types.ts";
import {
  BugIcon,
  CheckIcon,
  CloseIcon,
  CodeIcon,
  ColumnsIcon,
  DownloadIcon,
  ExternalLinkIcon,
  FileCheckIcon,
  GitBranchIcon,
  GitMergeIcon,
  GlobeIcon,
  LinkIcon,
  MonitorIcon,
  PinIcon,
  PlayIcon,
  PlusIcon,
  RefreshIcon,
  SmartphoneIcon,
  SparkIcon,
  ThumbsUpIcon,
  VideoIcon,
  ZapIcon,
} from "../../shared/ui/Icons.tsx";
import type { BugReportContext } from "../../shared/bugs.ts";
import { useCloseFeatureModals } from "../../shared/hooks/useCloseFeatureModals.ts";
import { QrCodeSvg } from "../../shared/ui/QrCodeSvg.tsx";
import { TrustProofCard } from "../../shared/ui/TrustProofCard.tsx";
import { ArenaShareLinksModal } from "./ArenaShareLinksModal.tsx";
import { ArenaSynthesizeModal } from "./ArenaSynthesizeModal.tsx";

interface BranchArenaViewProps {
  team: Team;
  onOpenDeskForWorkspace: (workspaceId: string) => void;
  onOpenReportBug?: (ctx: BugReportContext) => void;
  onOpenPipelines?: (() => void) | undefined;
}

class AdoptError extends Error {
  readonly isDcoBlocked: boolean;

  constructor(message: string, isDcoBlocked: boolean) {
    super(message);
    this.isDcoBlocked = isDcoBlocked;
  }
}

const TOPIC_STATUS_STYLE: Record<ArenaTopicSummary["status"], string> = {
  open: "border-emerald-900/70 bg-emerald-950/30 text-emerald-300",
  adopting: "border-amber-800/70 bg-amber-950/30 text-amber-300",
  adopted: "border-zinc-700 bg-zinc-900 text-zinc-200",
  archived: "border-zinc-800 bg-zinc-950 text-zinc-500",
};

const ARTIFACT_STATUS_STYLE: Record<PreviewArtifactStatus, string> = {
  ready: "text-emerald-300",
  building: "text-amber-300",
  failed: "text-red-300",
  destroyed: "text-zinc-500 line-through",
};

function latestArtifact(
  candidate: ArenaCandidate,
  kind?: PreviewArtifactType,
): PreviewArtifact | undefined {
  const items =
    kind === undefined
      ? candidate.artifacts
      : candidate.artifacts.filter((a) => a.artifactType === kind);
  const artifact = items[0];
  if (artifact === undefined) return undefined;
  return {
    ...artifact,
    previewUrl: safeHttpUrl(artifact.previewUrl) ?? "",
    installBinaryUrl: safeHttpUrl(artifact.installBinaryUrl) ?? "",
    recordingUrl: safeHttpUrl(artifact.recordingUrl) ?? "",
    pixelDiffHeatmapUrl: safeHttpUrl(artifact.pixelDiffHeatmapUrl) ?? "",
    screenshotUrl: safeHttpUrl(artifact.screenshotUrl) ?? "",
    screenshots: Array.isArray(artifact.screenshots)
      ? artifact.screenshots.map(safeHttpUrl).filter((url) => url !== null)
      : [],
  };
}

function formatJsonPreview(raw: string): string {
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

function PreviewCardStage({
  candidate,
  pins,
  interactive,
  onStageClick,
}: {
  candidate: ArenaCandidate;
  pins: ReadonlyArray<ArenaPinComment>;
  interactive: boolean;
  onStageClick?: (xPct: number, yPct: number) => void;
}) {
  const [showHeatmap, setShowHeatmap] = useState(false);
  const [slideIdx, setSlideIdx] = useState(0);
  const [desktopMediaMode, setDesktopMediaMode] = useState<
    "recording" | "screenshots"
  >("recording");

  const mobileArt = latestArtifact(candidate, "mobile");
  const desktopArt = latestArtifact(candidate, "desktop");
  const webArt = latestArtifact(candidate, "web");
  const apiArt = latestArtifact(candidate, "api");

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
          pin.resolved
            ? "border-zinc-600 bg-zinc-900/90 text-zinc-400"
            : "border-emerald-400 bg-emerald-950/90 text-emerald-200"
        }`}
      >
        {String(idx + 1)}
      </span>
    ));

  if (mobileArt !== undefined) {
    const mobileShots =
      mobileArt.screenshots.length > 0
        ? mobileArt.screenshots
        : mobileArt.screenshotUrl !== ""
          ? [mobileArt.screenshotUrl]
          : [];
    const activeShot =
      showHeatmap && mobileArt.pixelDiffHeatmapUrl !== ""
        ? mobileArt.pixelDiffHeatmapUrl
        : (mobileShots[0] ?? "");
    return (
      <div className="space-y-2.5 border-t border-zinc-800/70 pt-2.5 text-xs">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="inline-flex items-center gap-1.5 font-mono text-[11px] text-zinc-300">
            <SmartphoneIcon className="h-3.5 w-3.5 text-zinc-400" />
            <span>
              Mobile {mobileArt.platform !== "" ? `(${mobileArt.platform})` : ""}
            </span>
          </span>
          <div className="flex items-center gap-2">
            {mobileArt.pixelDiffHeatmapUrl !== "" && (
              <button
                type="button"
                onClick={() => {
                  setShowHeatmap((prev) => !prev);
                }}
                className={`border px-2 py-0.5 font-mono text-[10px] ${
                  showHeatmap
                    ? "border-emerald-700 bg-emerald-950/30 text-emerald-300"
                    : "border-zinc-800 text-zinc-300 hover:bg-zinc-900"
                }`}
              >
                {showHeatmap ? "Hide Pixel Diff" : "Show Pixel Diff"}
              </button>
            )}
            <span className={ARTIFACT_STATUS_STYLE[mobileArt.status]}>
              {mobileArt.status}
            </span>
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-center gap-4">
          <div
            onClick={handleClick}
            role={interactive ? "button" : undefined}
            tabIndex={interactive ? 0 : undefined}
            aria-label={
              interactive
                ? `Click mobile preview frame for ${candidate.label} to place review pin`
                : undefined
            }
            onKeyDown={(e) => {
              if (interactive && (e.key === "Enter" || e.key === " ")) {
                e.preventDefault();
                onStageClick?.(50, 50);
              }
            }}
            className={`relative w-44 rounded-2xl border-2 border-zinc-700 bg-zinc-950 p-2 ${
              interactive ? "cursor-crosshair" : ""
            }`}
          >
            <div className="mx-auto mb-1.5 h-1.5 w-10 rounded-full bg-zinc-700" />
            <div className="relative h-56 overflow-hidden rounded-lg border border-zinc-800 bg-zinc-900/50">
              {activeShot !== "" ? (
                <img
                  src={activeShot}
                  alt={
                    showHeatmap
                      ? `${candidate.label} pixel diff heatmap`
                      : `${candidate.label} mobile preview`
                  }
                  className="h-full w-full object-cover"
                />
              ) : (
                <div className="flex h-full flex-col items-center justify-center p-2 text-center font-mono text-[10px] text-zinc-500">
                  <SmartphoneIcon className="mb-1.5 h-5 w-5 text-zinc-500" />
                  <span>{mobileArt.platform || "mobile"} build</span>
                  {mobileArt.commitSha !== "" && (
                    <span className="mt-1 text-zinc-600">
                      {mobileArt.commitSha.slice(0, 7)}
                    </span>
                  )}
                </div>
              )}
              {renderPins()}
            </div>
            <div className="mx-auto mt-1.5 h-1 w-8 rounded-full bg-zinc-800" />
          </div>

          {mobileArt.installBinaryUrl !== "" && (
            <div className="flex flex-col items-start gap-2 border border-zinc-800 bg-zinc-950 p-2.5">
              <div className="flex items-center gap-2.5">
                <QrCodeSvg
                  value={mobileArt.installBinaryUrl}
                  label="Binary install QR code"
                  className="h-14 w-14 shrink-0 border border-zinc-700 bg-white"
                />
                <div className="space-y-1">
                  <p className="font-mono text-[10px] uppercase text-zinc-500">
                    Mobile Build
                  </p>
                  <a
                    href={mobileArt.installBinaryUrl}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center gap-1 border border-zinc-700 px-2 py-0.5 font-mono text-[11px] text-zinc-200 hover:bg-zinc-900"
                  >
                    <DownloadIcon className="h-3 w-3" />
                    <span>Install Build</span>
                  </a>
                </div>
              </div>
              {mobileArt.commitSha !== "" && (
                <span className="font-mono text-[10px] text-zinc-500">
                  commit: {mobileArt.commitSha.slice(0, 10)}
                </span>
              )}
            </div>
          )}
        </div>
      </div>
    );
  }

  if (desktopArt !== undefined) {
    const desktopShots =
      desktopArt.screenshots.length > 0
        ? desktopArt.screenshots
        : desktopArt.screenshotUrl !== ""
          ? [desktopArt.screenshotUrl]
          : [];
    const safeIdx =
      desktopShots.length > 0 ? slideIdx % desktopShots.length : 0;
    const activeDesktopShot = desktopShots[safeIdx] ?? "";
    const hasRecording = desktopArt.recordingUrl !== "";
    const hasScreenshots = desktopShots.length > 0;
    const showingRecording =
      hasRecording && (desktopMediaMode === "recording" || !hasScreenshots);
    return (
      <div className="space-y-2.5 border-t border-zinc-800/70 pt-2.5 text-xs">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="inline-flex items-center gap-1.5 font-mono text-[11px] text-zinc-300">
            <MonitorIcon className="h-3.5 w-3.5 text-zinc-400" />
            <span>
              Desktop{" "}
              {desktopArt.platform !== "" ? `(${desktopArt.platform})` : ""}
            </span>
          </span>
          <div className="flex items-center gap-2">
            {hasRecording && hasScreenshots && (
              <div
                role="group"
                aria-label={`Desktop media view for ${candidate.label}`}
                className="inline-flex border border-zinc-800 font-mono text-[10px]"
              >
                <button
                  type="button"
                  aria-pressed={showingRecording}
                  onClick={() => {
                    setDesktopMediaMode("recording");
                  }}
                  className={`px-2 py-0.5 ${
                    showingRecording
                      ? "bg-zinc-800 text-zinc-100"
                      : "bg-zinc-950 text-zinc-400 hover:text-zinc-200"
                  }`}
                >
                  Recording
                </button>
                <button
                  type="button"
                  aria-pressed={!showingRecording}
                  onClick={() => {
                    setDesktopMediaMode("screenshots");
                  }}
                  className={`border-l border-zinc-800 px-2 py-0.5 ${
                    !showingRecording
                      ? "bg-zinc-800 text-zinc-100"
                      : "bg-zinc-950 text-zinc-400 hover:text-zinc-200"
                  }`}
                >
                  Screenshots
                </button>
              </div>
            )}
            {desktopArt.installBinaryUrl !== "" && (
              <a
                href={desktopArt.installBinaryUrl}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 border border-zinc-700 px-2 py-0.5 font-mono text-[10px] text-zinc-200 hover:bg-zinc-900"
              >
                <DownloadIcon className="h-3 w-3" />
                <span>Download Binary</span>
              </a>
            )}
            <span className={ARTIFACT_STATUS_STYLE[desktopArt.status]}>
              {desktopArt.status}
            </span>
          </div>
        </div>

        <div
          onClick={handleClick}
          role={interactive ? "button" : undefined}
          tabIndex={interactive ? 0 : undefined}
          className={`relative min-h-[180px] border border-zinc-800 bg-zinc-950 ${
            interactive ? "cursor-crosshair" : ""
          }`}
        >
          {showingRecording ? (
            <div className="space-y-1 p-2">
              <div className="flex items-center gap-1.5 font-mono text-[10px] text-zinc-400">
                <VideoIcon className="h-3 w-3" />
                <span>Desktop Recording</span>
              </div>
              <video
                controls
                src={desktopArt.recordingUrl}
                className="max-h-48 w-full bg-black"
              />
            </div>
          ) : activeDesktopShot !== "" ? (
            <img
              src={activeDesktopShot}
              alt={`${candidate.label} desktop screenshot ${String(safeIdx + 1)}`}
              className="h-48 w-full object-cover"
            />
          ) : (
            <div className="flex h-44 flex-col items-center justify-center font-mono text-[11px] text-zinc-500">
              <MonitorIcon className="mb-1.5 h-5 w-5" />
              <span>{desktopArt.platform || "desktop"} package ready</span>
            </div>
          )}
          {renderPins()}
        </div>

        {!showingRecording && desktopShots.length > 1 && (
          <div className="flex items-center justify-between font-mono text-[11px] text-zinc-400">
            <span>
              Screenshot {String(safeIdx + 1)} / {String(desktopShots.length)}
            </span>
            <input
              type="range"
              aria-label={`Desktop screenshot slider for ${candidate.label}`}
              min={0}
              max={desktopShots.length - 1}
              value={safeIdx}
              onChange={(e) => {
                setSlideIdx(Number(e.target.value));
              }}
              className="w-36 accent-zinc-200"
            />
          </div>
        )}
      </div>
    );
  }

  if (webArt !== undefined) {
    return (
      <div
        onClick={handleClick}
        role={interactive ? "button" : undefined}
        tabIndex={interactive ? 0 : undefined}
        aria-label={
          interactive
            ? `Click preview stage for ${candidate.label} to place review pin`
            : undefined
        }
        onKeyDown={(e) => {
          if (interactive && (e.key === "Enter" || e.key === " ")) {
            e.preventDefault();
            onStageClick?.(50, 50);
          }
        }}
        className={`relative min-h-[220px] w-full overflow-hidden border-t border-zinc-800/70 bg-zinc-950 ${
          interactive ? "cursor-crosshair" : ""
        }`}
      >
        {webArt.screenshotUrl !== "" ? (
          <img
            src={webArt.screenshotUrl}
            alt={`${candidate.label} web preview`}
            className="h-56 w-full object-cover"
          />
        ) : (
          <div className="flex min-h-[220px] flex-col justify-between py-2.5 text-xs">
            <div className="flex items-center justify-between gap-2 text-zinc-400">
              <span className="inline-flex min-w-0 items-center gap-1.5 truncate font-mono text-[11px] text-zinc-300">
                <GlobeIcon className="h-3.5 w-3.5 shrink-0" />
                <span className="truncate">{candidate.canonicalPreviewHost}</span>
              </span>
              <div className="flex shrink-0 items-center gap-2">
                {webArt.status !== "ready" && (
                  <span className={ARTIFACT_STATUS_STYLE[webArt.status]}>
                    {webArt.status}
                  </span>
                )}
                {webArt.previewUrl !== "" && webArt.status !== "destroyed" && (
                  <a
                    href={webArt.previewUrl}
                    target="_blank"
                    rel="noreferrer"
                    onClick={(e) => {
                      e.stopPropagation();
                    }}
                    className="inline-flex items-center gap-1 text-[11px] text-zinc-300 hover:text-zinc-100"
                  >
                    Open
                    <ExternalLinkIcon className="h-3 w-3" />
                  </a>
                )}
              </div>
            </div>

            {webArt.status === "destroyed" && (
              <p className="font-mono text-[11px] text-zinc-500">
                Preview container destroyed after sibling adoption.
              </p>
            )}

            <div className="flex items-center justify-between text-[11px] text-zinc-500">
              <span className="font-mono">slug: {candidate.previewRouteSlug}</span>
              {interactive && <span>Click stage to drop review pin</span>}
            </div>
          </div>
        )}

        {pins.map((pin, idx) => (
          <span
            key={pin.id}
            style={{
              left: `${String(pin.xPct)}%`,
              top: `${String(pin.yPct)}%`,
            }}
            title={`${pin.authorDisplayName}: ${pin.body}`}
            className={`absolute -translate-x-1/2 -translate-y-1/2 flex h-5 w-5 items-center justify-center border font-mono text-[10px] font-medium ${
              pin.resolved
                ? "border-zinc-600 bg-zinc-900/90 text-zinc-400"
                : "border-emerald-400 bg-emerald-950/90 text-emerald-200"
            }`}
          >
            {String(idx + 1)}
          </span>
        ))}
      </div>
    );
  }

  if (apiArt !== undefined) {
    return (
      <div className="min-h-[220px] space-y-2 border-t border-zinc-800/70 pt-2.5 text-xs">
        <div className="flex items-center justify-between">
          <span className="inline-flex items-center gap-1.5 font-mono text-[11px] text-zinc-300">
            <CodeIcon className="h-3.5 w-3.5 text-zinc-400" />
            API Preview Artifact
          </span>
          {apiArt.status !== "ready" && (
            <span className={`font-mono text-[11px] ${ARTIFACT_STATUS_STYLE[apiArt.status]}`}>
              {apiArt.status}
            </span>
          )}
        </div>
        <div className="grid gap-2 md:grid-cols-2">
          <div>
            <p className="mb-1 font-mono text-[10px] uppercase tracking-wider text-zinc-500">
              Perf Metrics
            </p>
            <pre className="max-h-24 overflow-auto bg-zinc-900/40 p-2 font-mono text-[11px] text-zinc-300">
              {formatJsonPreview(apiArt.perfMetricsJson)}
            </pre>
          </div>
          <div>
            <p className="mb-1 font-mono text-[10px] uppercase tracking-wider text-zinc-500">
              Sample Response
            </p>
            <pre className="max-h-24 overflow-auto bg-zinc-900/40 p-2 font-mono text-[11px] text-zinc-300">
              {formatJsonPreview(apiArt.sampleResponseJson)}
            </pre>
          </div>
        </div>
        {apiArt.openapiDiffJson !== "" && apiArt.openapiDiffJson !== "{}" && (
          <div>
            <p className="mb-1 font-mono text-[10px] uppercase tracking-wider text-zinc-500">
              OpenAPI Diff
            </p>
            <pre className="max-h-24 overflow-auto bg-zinc-900/40 p-2 font-mono text-[11px] text-zinc-300">
              {formatJsonPreview(apiArt.openapiDiffJson)}
            </pre>
          </div>
        )}
      </div>
    );
  }

  return (
    <div className="flex h-24 items-center justify-between border border-dashed border-zinc-800 bg-zinc-950/60 px-3 text-xs text-zinc-500">
      <span>No preview artifact reported yet</span>
      <span className="font-mono text-[11px]">{candidate.canonicalPreviewHost}</span>
    </div>
  );
}

export function BranchArenaView({
  team,
  onOpenDeskForWorkspace,
  onOpenReportBug,
  onOpenPipelines,
}: BranchArenaViewProps) {
  const queryClient = useQueryClient();
  const arenaEnabled = hasCapability(team, "branch_arena_core");
  const deskEnabled = hasCapability(team, "my_desk_cli");
  const artifactsEnabled = hasCapability(team, "preview_artifacts");
  const comparePinsEnabled = hasCapability(team, "arena_compare_pins");
  const adoptCleanupEnabled = hasCapability(team, "arena_adopt_cleanup");
  const taskBoardEnabled = hasCapability(team, "simple_task_board");
  const bugBallEnabled = hasCapability(team, "bug_floating_ball");
  const fileLaneGuardEnabled = hasCapability(team, "file_lane_guard");
  const hybridSynthesisEnabled = hasCapability(team, "hybrid_synthesis");
  const shareLinksEnabled = hasCapability(team, "shareable_review_link");
  const trustProofEnabled = hasCapability(team, "trust_proof_card");

  const [selectedSynthesisPinIds, setSelectedSynthesisPinIds] = useState<
    string[]
  >([]);
  const [synthesizeModalOpen, setSynthesizeModalOpen] = useState(false);
  const [shareModalOpen, setShareModalOpen] = useState(false);

  useCloseFeatureModals(() => {
    setSynthesizeModalOpen(false);
    setShareModalOpen(false);
  });

  const [selectedTopicId, setSelectedTopicId] = useState<string | null>(null);
  const [newTopicOpen, setNewTopicOpen] = useState(false);
  const [topicTitle, setTopicTitle] = useState("");
  const [topicDescription, setTopicDescription] = useState("");
  const [topicRepoId, setTopicRepoId] = useState("");
  const [topicTaskId, setTopicTaskId] = useState("");
  const [topicBaseBranch, setTopicBaseBranch] = useState("main");

  const [joinOpen, setJoinOpen] = useState(false);
  const [joinLabel, setJoinLabel] = useState("");
  const [joinBranchName, setJoinBranchName] = useState("");
  const [joinLaunchDesk, setJoinLaunchDesk] = useState(false);

  const [artifactCandidateId, setArtifactCandidateId] = useState<string | null>(
    null,
  );
  const [artifactType, setArtifactType] = useState<PreviewArtifactType>("web");
  const [artifactStatus, setArtifactStatus] =
    useState<PreviewArtifactStatus>("ready");
  const [artifactPreviewUrl, setArtifactPreviewUrl] = useState("");
  const [artifactScreenshotUrl, setArtifactScreenshotUrl] = useState("");
  const [artifactPlatform, setArtifactPlatform] = useState("");
  const [artifactCommitSha, setArtifactCommitSha] = useState("");
  const [artifactScreenshotsRaw, setArtifactScreenshotsRaw] = useState("");
  const [artifactHeatmapUrl, setArtifactHeatmapUrl] = useState("");
  const [artifactRecordingUrl, setArtifactRecordingUrl] = useState("");
  const [artifactInstallUrl, setArtifactInstallUrl] = useState("");
  const [artifactContainerId, setArtifactContainerId] = useState("");
  const [artifactOpenapiDiff, setArtifactOpenapiDiff] = useState("{}");
  const [artifactPerfMetrics, setArtifactPerfMetrics] = useState("{}");
  const [artifactSampleResp, setArtifactSampleResp] = useState("{}");

  const [compareIds, setCompareIds] = useState<string[]>([]);
  const [compareMode, setCompareMode] = useState<"split" | "slider">("split");
  const [sliderPct, setSliderPct] = useState(50);

  const [pinCandidateId, setPinCandidateId] = useState<string | null>(null);
  const [pinXPct, setPinXPct] = useState(50);
  const [pinYPct, setPinYPct] = useState(50);
  const [pinAnchorPath, setPinAnchorPath] = useState("");
  const [pinBody, setPinBody] = useState("");

  const [adoptCandidateId, setAdoptCandidateId] = useState<string | null>(null);
  const [adoptCommitTitle, setAdoptCommitTitle] = useState("");
  const [adoptCleanupWorkspaces, setAdoptCleanupWorkspaces] = useState(true);
  const [adoptResult, setAdoptResult] =
    useState<AdoptArenaCandidateResponse | null>(null);

  const [bannerError, setBannerError] = useState<string | null>(null);
  const [dcoAdoptBlocked, setDcoAdoptBlocked] = useState(false);
  const [bannerNotice, setBannerNotice] = useState<string | null>(null);
  const [proofBuilderEngine, setProofBuilderEngine] =
    useState<BuilderEngine>("claude_code");

  const topicsQuery = useQuery({
    queryKey: ["arena-topics", team.id],
    enabled: arenaEnabled,
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/arena/topics", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load Branch Arena topics"),
        );
      }
      return res.data.items;
    },
  });

  const reposQuery = useQuery({
    queryKey: ["team-repos", team.id],
    enabled: newTopicOpen && taskBoardEnabled,
    queryFn: async (): Promise<GitRepository[]> => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/repos", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load repositories"),
        );
      }
      return res.data.items;
    },
  });

  const tasksQuery = useQuery({
    queryKey: ["team-tasks", team.id],
    enabled: newTopicOpen && taskBoardEnabled,
    queryFn: async (): Promise<TaskCard[]> => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/tasks", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load team tasks"),
        );
      }
      return res.data.items;
    },
  });

  const workspacesQuery = useQuery({
    queryKey: ["team-workspaces", team.id],
    enabled: artifactCandidateId !== null && deskEnabled,
    queryFn: async (): Promise<PersonalWorkspace[]> => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/workspaces", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load team workspaces"),
        );
      }
      return res.data.items;
    },
  });

  const topics = useMemo(() => topicsQuery.data ?? [], [topicsQuery.data]);
  const activeTopicId = useMemo(() => {
    if (
      selectedTopicId !== null &&
      topics.some((t) => t.id === selectedTopicId)
    ) {
      return selectedTopicId;
    }
    return topics[0]?.id ?? null;
  }, [selectedTopicId, topics]);

  const detailQuery = useQuery({
    queryKey: ["arena-topic", team.id, activeTopicId ?? ""],
    enabled: arenaEnabled && activeTopicId !== null,
    queryFn: async () => {
      if (activeTopicId === null) {
        throw new Error("no topic selected");
      }
      const res = await apiClient.GET(
        "/api/v1/teams/{teamId}/arena/topics/{topicId}",
        {
          params: { path: { teamId: team.id, topicId: activeTopicId } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load topic detail"),
        );
      }
      return res.data;
    },
  });

  const detail = detailQuery.data;

  const fileLanesQuery = useQuery({
    queryKey: ["file-lanes", team.id],
    enabled: arenaEnabled && fileLaneGuardEnabled,
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/file-lanes", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load file lanes"),
        );
      }
      return res.data;
    },
  });

  const synthesesQuery = useQuery({
    queryKey: ["arena-syntheses", team.id, activeTopicId ?? ""],
    enabled: arenaEnabled && hybridSynthesisEnabled && activeTopicId !== null,
    queryFn: async () => {
      if (activeTopicId === null) {
        return [];
      }
      const res = await apiClient.GET(
        "/api/v1/teams/{teamId}/arena/topics/{topicId}/syntheses",
        {
          params: { path: { teamId: team.id, topicId: activeTopicId } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load hybrid syntheses"),
        );
      }
      return res.data.items;
    },
  });

  const guestFeedbackQuery = useQuery({
    queryKey: ["arena-guest-feedback", team.id, activeTopicId ?? ""],
    enabled: arenaEnabled && shareLinksEnabled && activeTopicId !== null,
    queryFn: async () => {
      if (activeTopicId === null) {
        return { pins: [], voteTotals: [] };
      }
      const res = await apiClient.GET(
        "/api/v1/teams/{teamId}/arena/topics/{topicId}/guest-feedback",
        {
          params: { path: { teamId: team.id, topicId: activeTopicId } },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load guest feedback"),
        );
      }
      return res.data;
    },
  });

  const proofCardsQuery = useQuery({
    queryKey: ["proof-cards", team.id, activeTopicId ?? ""],
    enabled: arenaEnabled && trustProofEnabled && activeTopicId !== null,
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/teams/{teamId}/proof-cards", {
        params: { path: { teamId: team.id } },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to load Trust Proof Cards"),
        );
      }
      return res.data.items;
    },
  });

  const generateProofCardMutation = useMutation({
    mutationFn: async (cand: ArenaCandidate) => {
      const latestArt = latestArtifact(cand);
      const res = await apiClient.POST("/api/v1/teams/{teamId}/proof-cards", {
        params: { path: { teamId: team.id } },
        body: {
          candidateId: cand.id,
          ...(detail?.topic.id !== undefined
            ? { topicId: detail.topic.id }
            : {}),
          ...(detail?.topic.repoId !== undefined && detail.topic.repoId !== ""
            ? { repoId: detail.topic.repoId }
            : {}),
          branchName: cand.branchName,
          baseBranch: detail?.topic.baseBranch ?? "main",
          ...(latestArt?.commitSha !== undefined && latestArt.commitSha !== ""
            ? { commitSha: latestArt.commitSha }
            : {}),
          builderEngine: proofBuilderEngine,
          acceptanceCriteria: [
            {
              name: "Preview & build checks",
              status: latestArt?.status === "ready" ? "passed" : "unverified",
              detail: latestArt?.status ?? "no artifact",
            },
          ],
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(
            res.error,
            "Failed to generate Trust Proof Card",
          ),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setBannerError(null);
      setBannerNotice("Generated heterogeneous Trust Proof Card");
      void queryClient.invalidateQueries({ queryKey: ["proof-cards", team.id] });
    },
    onError: (err) => {
      setBannerError(
        err instanceof Error
          ? err.message
          : "Failed to generate Trust Proof Card",
      );
    },
  });

  const createTopicMutation = useMutation({
    mutationFn: async () => {
      const res = await apiClient.POST("/api/v1/teams/{teamId}/arena/topics", {
        params: { path: { teamId: team.id } },
        body: {
          title: topicTitle.trim(),
          description: topicDescription.trim(),
          baseBranch: topicBaseBranch.trim() || "main",
          ...(topicRepoId !== "" ? { repoId: topicRepoId } : {}),
          ...(topicTaskId !== "" ? { taskId: topicTaskId } : {}),
        },
      });
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to create exploration topic"),
        );
      }
      return res.data;
    },
    onSuccess: (created) => {
      setBannerError(null);
      setBannerNotice(`Created exploration topic "${created.title}"`);
      setTopicTitle("");
      setTopicDescription("");
      setTopicRepoId("");
      setTopicTaskId("");
      setNewTopicOpen(false);
      setSelectedTopicId(created.id);
      setAdoptResult(null);
      void queryClient.invalidateQueries({ queryKey: ["arena-topics", team.id] });
    },
    onError: (err) => {
      setBannerError(
        err instanceof Error ? err.message : "Failed to create topic",
      );
    },
  });

  const joinTopicMutation = useMutation({
    mutationFn: async () => {
      if (activeTopicId === null) {
        throw new Error("Select an exploration topic first");
      }
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/arena/topics/{topicId}/candidates",
        {
          params: { path: { teamId: team.id, topicId: activeTopicId } },
          body: {
            label: joinLabel.trim(),
            ...(joinBranchName.trim() !== ""
              ? { branchName: joinBranchName.trim() }
              : {}),
            launchDesk: deskEnabled && joinLaunchDesk,
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to join Branch Arena"),
        );
      }
      return res.data;
    },
    onSuccess: (candidate) => {
      setBannerError(null);
      setBannerNotice(
        `Joined exploration with branch ${candidate.branchName}`,
      );
      setJoinLabel("");
      setJoinBranchName("");
      setJoinLaunchDesk(false);
      setJoinOpen(false);
      void queryClient.invalidateQueries({
        queryKey: ["arena-topic", team.id, activeTopicId ?? ""],
      });
      void queryClient.invalidateQueries({ queryKey: ["arena-topics", team.id] });
      if (candidate.workspaceId !== undefined && candidate.workspaceId !== "") {
        void queryClient.invalidateQueries({
          queryKey: ["team-workspaces", team.id],
        });
      }
    },
    onError: (err) => {
      setBannerError(
        err instanceof Error ? err.message : "Failed to join exploration",
      );
    },
  });

  const reportArtifactMutation = useMutation({
    mutationFn: async () => {
      if (artifactCandidateId === null) {
        throw new Error("Select a candidate first");
      }
      const screenshots = artifactScreenshotsRaw
        .split(/[\n,]/)
        .map((s) => s.trim())
        .filter((s) => s !== "");
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/arena/candidates/{candidateId}/artifacts",
        {
          params: {
            path: { teamId: team.id, candidateId: artifactCandidateId },
          },
          body: {
            artifactType,
            status: artifactStatus,
            ...(artifactPreviewUrl.trim() !== ""
              ? { previewUrl: artifactPreviewUrl.trim() }
              : {}),
            ...(artifactScreenshotUrl.trim() !== ""
              ? { screenshotUrl: artifactScreenshotUrl.trim() }
              : {}),
            ...(artifactPlatform.trim() !== ""
              ? { platform: artifactPlatform.trim() }
              : {}),
            ...(artifactCommitSha.trim() !== ""
              ? { commitSha: artifactCommitSha.trim() }
              : {}),
            ...(screenshots.length > 0 ? { screenshots } : {}),
            ...(artifactHeatmapUrl.trim() !== ""
              ? { pixelDiffHeatmapUrl: artifactHeatmapUrl.trim() }
              : {}),
            ...(artifactRecordingUrl.trim() !== ""
              ? { recordingUrl: artifactRecordingUrl.trim() }
              : {}),
            ...(artifactInstallUrl.trim() !== ""
              ? { installBinaryUrl: artifactInstallUrl.trim() }
              : {}),
            ...(artifactContainerId.trim() !== ""
              ? { previewContainerId: artifactContainerId.trim() }
              : {}),
            ...(artifactType === "api"
              ? {
                  openapiDiffJson: artifactOpenapiDiff.trim() || "{}",
                  perfMetricsJson: artifactPerfMetrics.trim() || "{}",
                  sampleResponseJson: artifactSampleResp.trim() || "{}",
                }
              : {}),
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to report preview artifact"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setBannerError(null);
      setBannerNotice("Preview artifact updated");
      setArtifactCandidateId(null);
      setArtifactPreviewUrl("");
      setArtifactScreenshotUrl("");
      setArtifactPlatform("");
      setArtifactCommitSha("");
      setArtifactScreenshotsRaw("");
      setArtifactHeatmapUrl("");
      setArtifactRecordingUrl("");
      setArtifactInstallUrl("");
      setArtifactContainerId("");
      void queryClient.invalidateQueries({
        queryKey: ["arena-topic", team.id, activeTopicId ?? ""],
      });
    },
    onError: (err) => {
      setBannerError(
        err instanceof Error ? err.message : "Failed to report artifact",
      );
    },
  });

  const voteMutation = useMutation({
    mutationFn: async ({
      candidateId,
      voted,
    }: {
      candidateId: string;
      voted: boolean;
    }): Promise<ArenaVoteResponse> => {
      const res = await apiClient.PUT(
        "/api/v1/teams/{teamId}/arena/candidates/{candidateId}/vote",
        {
          params: { path: { teamId: team.id, candidateId } },
          body: { voted },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to update vote"),
        );
      }
      return res.data;
    },
    onMutate: async ({ candidateId, voted }) => {
      if (activeTopicId === null) {
        return { previous: undefined };
      }
      const queryKey = ["arena-topic", team.id, activeTopicId];
      await queryClient.cancelQueries({ queryKey });
      const previous = queryClient.getQueryData<ArenaTopicDetail>(queryKey);
      if (previous !== undefined) {
        let deltaTotal = 0;
        const nextCandidates = previous.candidates.map((cand) => {
          if (cand.id !== candidateId) {
            return cand;
          }
          if (cand.callerVoted === voted) {
            return cand;
          }
          deltaTotal = voted ? 1 : -1;
          return {
            ...cand,
            callerVoted: voted,
            voteCount: Math.max(0, cand.voteCount + deltaTotal),
          };
        });
        queryClient.setQueryData<ArenaTopicDetail>(queryKey, {
          ...previous,
          topic: {
            ...previous.topic,
            voteCount: Math.max(0, previous.topic.voteCount + deltaTotal),
          },
          candidates: nextCandidates,
        });
      }
      return { previous };
    },
    onError: (err, _vars, context) => {
      if (activeTopicId !== null && context?.previous !== undefined) {
        queryClient.setQueryData(
          ["arena-topic", team.id, activeTopicId],
          context.previous,
        );
      }
      setBannerError(
        err instanceof Error ? err.message : "Failed to update vote",
      );
    },
    onSettled: () => {
      if (activeTopicId !== null) {
        void queryClient.invalidateQueries({
          queryKey: ["arena-topic", team.id, activeTopicId],
        });
        void queryClient.invalidateQueries({
          queryKey: ["arena-topics", team.id],
        });
      }
    },
  });

  const createPinMutation = useMutation({
    mutationFn: async () => {
      if (pinCandidateId === null) {
        throw new Error("Select a candidate preview first");
      }
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/arena/candidates/{candidateId}/pins",
        {
          params: { path: { teamId: team.id, candidateId: pinCandidateId } },
          body: {
            xPct: pinXPct,
            yPct: pinYPct,
            ...(pinAnchorPath.trim() !== ""
              ? { anchorPath: pinAnchorPath.trim() }
              : {}),
            body: pinBody.trim(),
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to create review pin"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setBannerError(null);
      setBannerNotice("Added coordinate review pin");
      setPinBody("");
      setPinAnchorPath("");
      setPinCandidateId(null);
      void queryClient.invalidateQueries({
        queryKey: ["arena-topic", team.id, activeTopicId ?? ""],
      });
    },
    onError: (err) => {
      setBannerError(
        err instanceof Error ? err.message : "Failed to create pin",
      );
    },
  });

  const togglePinResolvedMutation = useMutation({
    mutationFn: async ({
      pinId,
      resolved,
    }: {
      pinId: string;
      resolved: boolean;
    }) => {
      const res = await apiClient.PATCH(
        "/api/v1/teams/{teamId}/arena/pins/{pinId}",
        {
          params: { path: { teamId: team.id, pinId } },
          body: { resolved },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        throw new Error(
          extractApiErrorMessage(res.error, "Failed to update pin status"),
        );
      }
      return res.data;
    },
    onSuccess: () => {
      setBannerError(null);
      void queryClient.invalidateQueries({
        queryKey: ["arena-topic", team.id, activeTopicId ?? ""],
      });
    },
    onError: (err) => {
      setBannerError(
        err instanceof Error ? err.message : "Failed to update pin",
      );
    },
  });

  const adoptMutation = useMutation({
    mutationFn: async () => {
      if (activeTopicId === null || adoptCandidateId === null) {
        throw new Error("Select a winning candidate first");
      }
      const res = await apiClient.POST(
        "/api/v1/teams/{teamId}/arena/topics/{topicId}/adopt",
        {
          params: { path: { teamId: team.id, topicId: activeTopicId } },
          body: {
            candidateId: adoptCandidateId,
            ...(adoptCommitTitle.trim() !== ""
              ? { commitTitle: adoptCommitTitle.trim() }
              : {}),
            cleanupWorkspaces: adoptCleanupWorkspaces,
          },
        },
      );
      if (!res.response.ok || res.data === undefined) {
        const msg = extractApiErrorMessage(
          res.error,
          "Failed to adopt candidate branch",
        );
        const errCode = res.error?.code ?? "";
        const isGateBlocked =
          errCode === "DCO_CHECK_FAILED" ||
          errCode === "DOC_CHECK_FAILED" ||
          msg.includes("DCO_CHECK_FAILED") ||
          msg.includes("DOC_CHECK_FAILED") ||
          msg.toLowerCase().includes("signed-off-by") ||
          msg.toLowerCase().includes("doc check") ||
          msg.toLowerCase().includes("dco");
        throw new AdoptError(msg, isGateBlocked);
      }
      return res.data;
    },
    onSuccess: (resp) => {
      setBannerError(null);
      setDcoAdoptBlocked(false);
      setAdoptResult(resp);
      setAdoptCandidateId(null);
      setAdoptCommitTitle("");
      if (activeTopicId !== null) {
        queryClient.setQueryData(
          ["arena-topic", team.id, activeTopicId],
          resp.detail,
        );
      }
      void queryClient.invalidateQueries({ queryKey: ["arena-topics", team.id] });
      void queryClient.invalidateQueries({ queryKey: ["team-tasks", team.id] });
      void queryClient.invalidateQueries({
        queryKey: ["team-workspaces", team.id],
      });
    },
    onError: (err) => {
      const isDco = err instanceof AdoptError && err.isDcoBlocked;
      setDcoAdoptBlocked(isDco);
      if (isDco) {
        void queryClient.invalidateQueries({
          queryKey: ["dco-checks", team.id],
        });
      }
      setBannerError(
        err instanceof Error ? err.message : "Failed to adopt branch",
      );
    },
  });

  const comparedCandidates = useMemo(() => {
    if (detail === undefined || compareIds.length === 0) {
      return [];
    }
    return detail.candidates.filter((c) => compareIds.includes(c.id));
  }, [compareIds, detail]);

  const openCollisionBranchSet = useMemo(() => {
    const set = new Set<string>();
    if (!fileLaneGuardEnabled || fileLanesQuery.data === undefined) {
      return set;
    }
    for (const col of fileLanesQuery.data.collisions) {
      if (col.status !== "open") {
        continue;
      }
      if (col.activeBranchName !== "") {
        set.add(col.activeBranchName);
      }
      if (col.collidingBranchName !== "") {
        set.add(col.collidingBranchName);
      }
    }
    return set;
  }, [fileLaneGuardEnabled, fileLanesQuery.data]);

  const synthesisByResultCandidateId = useMemo(() => {
    const map = new Map<string, ArenaSynthesis>();
    for (const syn of synthesesQuery.data ?? []) {
      map.set(syn.resultCandidateId, syn);
    }
    return map;
  }, [synthesesQuery.data]);

  const selectedSynthesisPins = useMemo(() => {
    if (detail === undefined || !hybridSynthesisEnabled) {
      return [];
    }
    const idSet = new Set(selectedSynthesisPinIds);
    return detail.pins.filter((p) => idSet.has(p.id));
  }, [detail, hybridSynthesisEnabled, selectedSynthesisPinIds]);

  const distinctSynthesisCandidateCount = useMemo(() => {
    const cands = new Set<string>();
    for (const p of selectedSynthesisPins) {
      cands.add(p.candidateId);
    }
    return cands.size;
  }, [selectedSynthesisPins]);

  const toggleSynthesisPin = (pinId: string) => {
    setSelectedSynthesisPinIds((prev) =>
      prev.includes(pinId) ? prev.filter((id) => id !== pinId) : [...prev, pinId],
    );
  };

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

  if (!arenaEnabled) {
    return (
      <div className="border border-zinc-800/80 bg-zinc-900/20 p-5 text-xs text-zinc-400">
        Enable <code className="font-mono text-zinc-200">branch_arena_core</code>{" "}
        in Capability Blocks Settings to launch multi-branch comparisons.
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3 border border-zinc-800/80 bg-zinc-900/20 px-4 py-2.5">
        <div className="flex flex-wrap items-center gap-2">
          <label className="text-xs text-zinc-400">
            Exploration
            <select
              aria-label="Exploration topic"
              value={activeTopicId ?? ""}
              onChange={(e) => {
                setSelectedTopicId(e.target.value || null);
                setCompareIds([]);
                setSelectedSynthesisPinIds([]);
                setAdoptResult(null);
              }}
              className="ml-2 border border-zinc-800 bg-zinc-950 px-2.5 py-1 text-xs text-zinc-100 focus:border-zinc-500 focus:outline-none"
            >
              {topics.length === 0 ? (
                <option value="">No explorations yet</option>
              ) : (
                topics.map((t) => (
                  <option key={t.id} value={t.id}>
                    {t.title} ({t.status} · {String(t.candidateCount)} branches)
                  </option>
                ))
              )}
            </select>
          </label>

          {detail !== undefined && (
            <span
              className={`border px-2 py-0.5 font-mono text-[11px] uppercase ${TOPIC_STATUS_STYLE[detail.topic.status]}`}
            >
              {detail.topic.status}
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => {
              void topicsQuery.refetch();
              if (activeTopicId !== null) {
                void detailQuery.refetch();
              }
            }}
            className="inline-flex items-center gap-1.5 border border-zinc-800 bg-zinc-950 px-2.5 py-1 text-xs text-zinc-300 hover:bg-zinc-900"
          >
            <RefreshIcon className="h-3.5 w-3.5" />
            Refresh
          </button>

          {detail !== undefined && detail.topic.status === "open" && (
            <button
              type="button"
              onClick={() => {
                setJoinOpen((prev) => !prev);
              }}
              className="inline-flex items-center gap-1.5 border border-zinc-700 bg-zinc-900 px-2.5 py-1 text-xs text-zinc-100 hover:bg-zinc-800"
            >
              <GitBranchIcon className="h-3.5 w-3.5" />
              Join Branch
            </button>
          )}

          {hybridSynthesisEnabled &&
            detail !== undefined &&
            detail.topic.status === "open" && (
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  disabled={distinctSynthesisCandidateCount < 2}
                  onClick={() => {
                    setSynthesizeModalOpen(true);
                  }}
                  className="inline-flex items-center gap-1.5 border border-zinc-700 bg-zinc-900 px-2.5 py-1 text-xs text-zinc-100 hover:bg-zinc-800 disabled:cursor-not-allowed disabled:opacity-40"
                >
                  <GitMergeIcon className="h-3.5 w-3.5" />
                  <span>
                    Synthesize Selected ({String(selectedSynthesisPins.length)})
                  </span>
                </button>
                {selectedSynthesisPins.length > 0 &&
                  distinctSynthesisCandidateCount < 2 && (
                    <span className="font-mono text-[10px] text-amber-300">
                      Select pins from 2+ branches
                    </span>
                  )}
              </div>
            )}

          {shareLinksEnabled && detail !== undefined && (
            <button
              type="button"
              onClick={() => {
                setShareModalOpen(true);
              }}
              className="inline-flex items-center gap-1.5 border border-zinc-800 bg-zinc-950 px-2.5 py-1 text-xs text-zinc-200 hover:bg-zinc-900"
            >
              <LinkIcon className="h-3.5 w-3.5" />
              <span>Share Link</span>
            </button>
          )}

          <button
            type="button"
            onClick={() => {
              setNewTopicOpen((prev) => !prev);
            }}
            className="inline-flex items-center gap-1.5 border border-zinc-700 bg-zinc-100 px-2.5 py-1 text-xs font-medium text-zinc-950 hover:bg-zinc-200"
          >
            <PlusIcon className="h-3.5 w-3.5" />
            New Exploration
          </button>
        </div>
      </div>

      {bannerError !== null && (
        <div
          role="alert"
          className="flex flex-wrap items-center justify-between gap-2 border border-red-900/70 bg-red-950/30 px-3 py-2 text-xs text-red-200"
        >
          <span>{bannerError}</span>
          <div className="flex items-center gap-2">
            {dcoAdoptBlocked && onOpenPipelines !== undefined && (
              <button
                type="button"
                onClick={() => {
                  onOpenPipelines();
                }}
                className="border border-red-800/80 bg-red-950/60 px-2 py-0.5 font-mono text-[11px] text-red-100 hover:bg-red-900/60"
              >
                Open Pipelines &amp; Checks
              </button>
            )}
            <button
              type="button"
              aria-label="Dismiss error"
              onClick={() => {
                setBannerError(null);
                setDcoAdoptBlocked(false);
              }}
              className="text-red-300 hover:text-red-100"
            >
              <CloseIcon className="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      )}

      {bannerNotice !== null && (
        <div className="flex items-center justify-between border border-zinc-800 bg-zinc-900/60 px-3 py-2 text-xs text-zinc-200">
          <span>{bannerNotice}</span>
          <button
            type="button"
            aria-label="Dismiss notice"
            onClick={() => {
              setBannerNotice(null);
            }}
            className="text-zinc-400 hover:text-zinc-100"
          >
            <CloseIcon className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {adoptResult !== null && (
        <section
          aria-label="Adoption and cleanup summary"
          className="space-y-2 border border-zinc-700 bg-zinc-950 p-4 text-xs"
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="font-medium text-zinc-100">
              Adopted onto {adoptResult.detail.topic.baseBranch}
              {adoptResult.mergeCommitSha !== "" ? (
                <>
                  {" "}
                  · commit{" "}
                  <code className="font-mono text-emerald-300">
                    {adoptResult.mergeCommitSha}
                  </code>
                </>
              ) : null}
            </span>
            <button
              type="button"
              onClick={() => {
                setAdoptResult(null);
              }}
              className="text-zinc-400 hover:text-zinc-200"
            >
              Dismiss
            </button>
          </div>
          {adoptResult.cleanupResults.length > 0 && (
            <ul className="space-y-1 border-t border-zinc-800 pt-2">
              {adoptResult.cleanupResults.map((cr) => (
                <li
                  key={cr.candidateId}
                  className="flex flex-wrap items-center justify-between gap-2 font-mono text-[11px]"
                >
                  <span className="text-zinc-300">{cr.branchName}</span>
                  <span
                    className={
                      cr.cleanupStatus === "cleanup_failed"
                        ? "text-amber-300"
                        : "text-emerald-300"
                    }
                  >
                    {cr.cleanupStatus}
                    {cr.previewDestroyed ? " · preview destroyed" : ""}
                    {cr.workspaceSlept ? " · desk slept" : ""}
                    {cr.cleanupError !== "" ? ` · ${cr.cleanupError}` : ""}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </section>
      )}

      {newTopicOpen && (
        <form
          onSubmit={(e: SubmitEvent<HTMLFormElement>) => {
            e.preventDefault();
            createTopicMutation.mutate();
          }}
          className="space-y-3 border border-zinc-800 bg-zinc-950 p-4 text-xs"
        >
          <div className="flex items-center justify-between">
            <h2 className="font-medium text-zinc-100">New Exploration Topic</h2>
            <button
              type="button"
              onClick={() => {
                setNewTopicOpen(false);
              }}
              className="text-zinc-400 hover:text-zinc-200"
            >
              <CloseIcon className="h-3.5 w-3.5" />
            </button>
          </div>

          <div className="grid gap-3 md:grid-cols-2">
            <label className="space-y-1">
              <span className="text-zinc-400">Title</span>
              <input
                required
                value={topicTitle}
                onChange={(e) => {
                  setTopicTitle(e.target.value);
                }}
                placeholder="Checkout hero exploration"
                className="w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 text-zinc-100 focus:border-zinc-500 focus:outline-none"
              />
            </label>
            <label className="space-y-1">
              <span className="text-zinc-400">Base branch</span>
              <input
                value={topicBaseBranch}
                onChange={(e) => {
                  setTopicBaseBranch(e.target.value);
                }}
                placeholder="main"
                className="w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100 focus:border-zinc-500 focus:outline-none"
              />
            </label>
          </div>

          <label className="block space-y-1">
            <span className="text-zinc-400">Exploration brief</span>
            <input
              value={topicDescription}
              onChange={(e) => {
                setTopicDescription(e.target.value);
              }}
              placeholder="Compare parallel UX / API directions from same base commit"
              className="w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 text-zinc-100 focus:border-zinc-500 focus:outline-none"
            />
          </label>

          {taskBoardEnabled && (
            <div className="grid gap-3 md:grid-cols-2">
              <label className="space-y-1">
                <span className="text-zinc-400">Repository (optional)</span>
                <select
                  value={topicRepoId}
                  onChange={(e) => {
                    setTopicRepoId(e.target.value);
                  }}
                  className="w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 text-zinc-100 focus:border-zinc-500 focus:outline-none"
                >
                  <option value="">No bound repository</option>
                  {(reposQuery.data ?? []).map((repo) => (
                    <option key={repo.id} value={repo.id}>
                      {repo.owner}/{repo.repoName}
                    </option>
                  ))}
                </select>
              </label>

              <label className="space-y-1">
                <span className="text-zinc-400">Linked task (optional)</span>
                <select
                  value={topicTaskId}
                  onChange={(e) => {
                    setTopicTaskId(e.target.value);
                  }}
                  className="w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 text-zinc-100 focus:border-zinc-500 focus:outline-none"
                >
                  <option value="">Standalone exploration</option>
                  {(tasksQuery.data ?? []).map((task) => (
                    <option key={task.id} value={task.id}>
                      #{String(task.seqNumber)} · {task.title}
                    </option>
                  ))}
                </select>
              </label>
            </div>
          )}

          <div className="flex justify-end gap-2">
            <button
              type="button"
              onClick={() => {
                setNewTopicOpen(false);
              }}
              className="border border-zinc-800 px-3 py-1.5 text-zinc-300 hover:bg-zinc-900"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={createTopicMutation.isPending}
              className="border border-zinc-100 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-zinc-200 disabled:opacity-50"
            >
              {createTopicMutation.isPending ? "Creating..." : "Create Topic"}
            </button>
          </div>
        </form>
      )}

      {joinOpen && detail !== undefined && (
        <form
          onSubmit={(e: SubmitEvent<HTMLFormElement>) => {
            e.preventDefault();
            joinTopicMutation.mutate();
          }}
          className="space-y-3 border border-zinc-800 bg-zinc-950 p-4 text-xs"
        >
          <div className="flex items-center justify-between">
            <h2 className="font-medium text-zinc-100">
              Join Same-Origin Exploration ({detail.topic.baseBranch})
            </h2>
            <button
              type="button"
              onClick={() => {
                setJoinOpen(false);
              }}
              className="text-zinc-400 hover:text-zinc-200"
            >
              <CloseIcon className="h-3.5 w-3.5" />
            </button>
          </div>
          <div className="grid gap-3 md:grid-cols-2">
            <label className="space-y-1">
              <span className="text-zinc-400">Variant label</span>
              <input
                required
                value={joinLabel}
                onChange={(e) => {
                  setJoinLabel(e.target.value);
                }}
                placeholder="Option B · Minimal Grid"
                className="w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 text-zinc-100 focus:border-zinc-500 focus:outline-none"
              />
            </label>
            <label className="space-y-1">
              <span className="text-zinc-400">Branch name (optional)</span>
              <input
                value={joinBranchName}
                onChange={(e) => {
                  setJoinBranchName(e.target.value);
                }}
                placeholder="Auto-generated arena/... branch"
                className="w-full border border-zinc-800 bg-zinc-900/50 px-2.5 py-1.5 font-mono text-zinc-100 focus:border-zinc-500 focus:outline-none"
              />
            </label>
          </div>
          {deskEnabled && (
            <label className="flex items-center gap-2 text-zinc-300">
              <input
                type="checkbox"
                checked={joinLaunchDesk}
                onChange={(e) => {
                  setJoinLaunchDesk(e.target.checked);
                }}
              />
              Launch personal My Desk workspace on this candidate branch
            </label>
          )}
          <div className="flex justify-end gap-2">
            <button
              type="button"
              onClick={() => {
                setJoinOpen(false);
              }}
              className="border border-zinc-800 px-3 py-1.5 text-zinc-300 hover:bg-zinc-900"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={joinTopicMutation.isPending}
              className="border border-zinc-100 bg-zinc-100 px-3 py-1.5 font-medium text-zinc-950 hover:bg-zinc-200 disabled:opacity-50"
            >
              {joinTopicMutation.isPending ? "Joining..." : "Create Branch"}
            </button>
          </div>
        </form>
      )}

      {topicsQuery.isError && (
        <div
          role="alert"
          className="border border-red-900/70 bg-red-950/30 p-3 text-xs text-red-200"
        >
          {topicsQuery.error.message}
        </div>
      )}

      {detailQuery.isError && (
        <div
          role="alert"
          className="border border-red-900/70 bg-red-950/30 p-3 text-xs text-red-200"
        >
          {detailQuery.error.message}
        </div>
      )}

      {fileLaneGuardEnabled && fileLanesQuery.isError && (
        <div
          role="alert"
          className="border border-red-900/70 bg-red-950/30 p-3 text-xs text-red-200"
        >
          {extractApiErrorMessage(
            fileLanesQuery.error,
            "Failed to load file lanes",
          )}
        </div>
      )}

      {hybridSynthesisEnabled && synthesesQuery.isError && (
        <div
          role="alert"
          className="border border-red-900/70 bg-red-950/30 p-3 text-xs text-red-200"
        >
          {extractApiErrorMessage(
            synthesesQuery.error,
            "Failed to load hybrid syntheses",
          )}
        </div>
      )}

      {shareLinksEnabled && guestFeedbackQuery.isError && (
        <div
          role="alert"
          className="border border-red-900/70 bg-red-950/30 p-3 text-xs text-red-200"
        >
          {extractApiErrorMessage(
            guestFeedbackQuery.error,
            "Failed to load guest feedback",
          )}
        </div>
      )}

      {trustProofEnabled && proofCardsQuery.isError && (
        <div
          role="alert"
          className="border border-red-900/70 bg-red-950/30 p-3 text-xs text-red-200"
        >
          {extractApiErrorMessage(
            proofCardsQuery.error,
            "Failed to load Trust Proof Cards",
          )}
        </div>
      )}

      {!topicsQuery.isLoading && topics.length === 0 && (
        <div className="border border-zinc-800/80 bg-zinc-900/20 p-6 text-xs text-zinc-400">
          No multi-branch explorations started yet. Create a topic above so team
          members can branch from the same base commit and compare Web/API
          previews side by side.
        </div>
      )}

      {detail !== undefined && (
        <div className="space-y-4">
          <section
            aria-label="Origin branch tree summary"
            className="flex flex-wrap items-center justify-between gap-2 border border-zinc-800/80 bg-zinc-900/20 px-4 py-2.5 text-xs"
          >
            <div className="flex flex-wrap items-center gap-3">
              <span className="font-mono text-zinc-400">
                base:{" "}
                <strong className="font-normal text-zinc-100">
                  {detail.topic.baseBranch}
                </strong>
                {detail.topic.baseCommitSha !== ""
                  ? ` @ ${detail.topic.baseCommitSha.slice(0, 7)}`
                  : ""}
              </span>
              <span className="text-zinc-600">|</span>
              <span className="text-zinc-300">
                {String(detail.candidates.length)} branches ·{" "}
                {String(detail.topic.voteCount)} total votes ·{" "}
                {String(detail.pins.length)} review pins
              </span>
            </div>
            {detail.topic.description !== "" && (
              <span className="text-zinc-400">{detail.topic.description}</span>
            )}
          </section>

          {detail.topic.status === "adopting" && (
            <div
              role="status"
              className="border border-amber-800/70 bg-amber-950/20 px-3 py-2 text-xs text-amber-200"
            >
              Adoption is locked in progress for the selected winning branch.
              Other branches cannot be merged; you can resume finalization on
              that candidate if an interruption occurred.
            </div>
          )}

          {comparePinsEnabled && comparedCandidates.length === 2 && (
            <section
              aria-label="Side-by-side preview comparison"
              className="space-y-3 border border-zinc-700 bg-zinc-950 p-4 text-xs"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2 font-medium text-zinc-100">
                  <ColumnsIcon className="h-3.5 w-3.5" />
                  Comparator: {comparedCandidates[0]?.label} vs{" "}
                  {comparedCandidates[1]?.label}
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
                    Clear Compare
                  </button>
                </div>
              </div>

              {compareMode === "slider" ? (
                <div className="space-y-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <label className="flex items-center gap-3 text-zinc-400">
                      <span className="tabular-nums">
                        Reveal balance ({String(sliderPct)}%)
                      </span>
                      <input
                        type="range"
                        aria-label="Compare slider balance"
                        min={0}
                        max={100}
                        value={sliderPct}
                        onChange={(e) => {
                          setSliderPct(Number(e.target.value));
                        }}
                        className="w-48 accent-zinc-200"
                      />
                    </label>
                    {comparedCandidates[0] !== undefined &&
                      comparedCandidates[1] !== undefined &&
                      latestArtifact(comparedCandidates[0])?.artifactType !==
                        latestArtifact(comparedCandidates[1])?.artifactType && (
                        <span className="font-mono text-[11px] text-zinc-400">
                          Mixed Web / API — Split recommended
                        </span>
                      )}
                  </div>

                  {comparedCandidates[0] !== undefined &&
                    comparedCandidates[1] !== undefined && (
                      <div
                        aria-label="Clip-path visual comparison stage"
                        className="relative overflow-hidden border-t border-zinc-800/80 bg-zinc-950 pt-3"
                      >
                        <div className="mb-2 flex items-center justify-between font-mono text-[11px] text-zinc-400">
                          <span>Left: {comparedCandidates[0].label}</span>
                          <span>Right: {comparedCandidates[1].label}</span>
                        </div>

                        <div className="relative min-h-[220px]">
                          <div className="w-full">
                            <PreviewCardStage
                              key={comparedCandidates[1].id}
                              candidate={comparedCandidates[1]}
                              pins={detail.pins.filter(
                                (p) =>
                                  p.candidateId === comparedCandidates[1]?.id,
                              )}
                              interactive={
                                comparedCandidates[1].status !== "eliminated"
                              }
                              onStageClick={(xPct, yPct) => {
                                const right = comparedCandidates[1];
                                if (right !== undefined) {
                                  setPinCandidateId(right.id);
                                  setPinXPct(xPct);
                                  setPinYPct(yPct);
                                }
                              }}
                            />
                          </div>

                          <div
                            style={{
                              clipPath: `inset(0 ${String(100 - sliderPct)}% 0 0)`,
                            }}
                            className="absolute inset-0 bg-zinc-950"
                          >
                            <PreviewCardStage
                              key={comparedCandidates[0].id}
                              candidate={comparedCandidates[0]}
                              pins={detail.pins.filter(
                                (p) =>
                                  p.candidateId === comparedCandidates[0]?.id,
                              )}
                              interactive={
                                comparedCandidates[0].status !== "eliminated"
                              }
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

                          <div
                            aria-hidden="true"
                            style={{ left: `${String(sliderPct)}%` }}
                            className="pointer-events-none absolute inset-y-0 w-px bg-emerald-400"
                          />
                        </div>
                      </div>
                    )}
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
                      <PreviewCardStage
                        candidate={cand}
                        pins={detail.pins.filter((p) => p.candidateId === cand.id)}
                        interactive={cand.status !== "eliminated"}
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
              const isSelectedForCompare = compareIds.includes(cand.id);
              const isEliminated = cand.status === "eliminated";
              const topicOpen = detail.topic.status === "open";
              return (
                <article
                  key={cand.id}
                  className={`space-y-3 border p-4 text-xs ${
                    cand.status === "adopted"
                      ? "border-emerald-700/70 bg-emerald-950/10"
                      : isEliminated
                        ? "border-zinc-900 bg-zinc-950/40 opacity-75"
                        : "border-zinc-800/80 bg-zinc-900/20"
                  }`}
                >
                  <div className="flex flex-wrap items-start justify-between gap-2">
                    <div>
                      <div className="flex flex-wrap items-center gap-2">
                        <h3 className="text-sm font-medium text-zinc-100">
                          {cand.label}
                        </h3>
                        <span className="border border-zinc-800 px-1.5 py-0.5 font-mono text-[10px] uppercase text-zinc-300">
                          {cand.status}
                        </span>
                        {fileLaneGuardEnabled &&
                          openCollisionBranchSet.has(cand.branchName) && (
                            <span className="inline-flex items-center gap-1 border border-amber-800/70 bg-amber-950/30 px-1.5 py-0.5 font-mono text-[10px] text-amber-300">
                              <ZapIcon className="h-3 w-3" />
                              <span>Lane collision</span>
                            </span>
                          )}
                        {hybridSynthesisEnabled &&
                          synthesisByResultCandidateId.has(cand.id) && (
                            <span className="inline-flex items-center gap-1 border border-zinc-700 bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] text-zinc-200">
                              <SparkIcon className="h-3 w-3" />
                              <span>
                                Hybrid (
                                {String(
                                  synthesisByResultCandidateId.get(cand.id)
                                    ?.sourceCandidateIds.length ?? 0,
                                )}
                                )
                              </span>
                            </span>
                          )}
                      </div>
                      <p className="mt-0.5 font-mono text-[11px] text-zinc-400">
                        {cand.branchName} · by {cand.memberDisplayName}
                      </p>
                    </div>

                    <div className="flex flex-wrap items-center gap-1.5">
                      {comparePinsEnabled && (
                        <button
                          type="button"
                          disabled={isEliminated || !topicOpen}
                          onClick={() => {
                            voteMutation.mutate({
                              candidateId: cand.id,
                              voted: !cand.callerVoted,
                            });
                          }}
                          className={`inline-flex items-center gap-1 border px-2 py-1 font-mono text-[11px] disabled:opacity-40 ${
                            cand.callerVoted
                              ? "border-emerald-700 bg-emerald-950/40 text-emerald-200"
                              : "border-zinc-800 bg-zinc-950 text-zinc-300 hover:bg-zinc-900"
                          }`}
                        >
                          <ThumbsUpIcon className="h-3 w-3" />
                          <span>{String(cand.voteCount)}</span>
                        </button>
                      )}

                      {comparePinsEnabled && (
                        <button
                          type="button"
                          onClick={() => {
                            handleToggleCompare(cand.id);
                          }}
                          className={`inline-flex items-center gap-1 border px-2 py-1 text-[11px] ${
                            isSelectedForCompare
                              ? "border-zinc-400 bg-zinc-800 text-zinc-100"
                              : "border-zinc-800 bg-zinc-950 text-zinc-300 hover:bg-zinc-900"
                          }`}
                        >
                          <ColumnsIcon className="h-3 w-3" />
                          {isSelectedForCompare ? "Comparing" : "Compare"}
                        </button>
                      )}
                    </div>
                  </div>

                  {comparePinsEnabled &&
                  comparedCandidates.length === 2 &&
                  isSelectedForCompare ? (
                    <div className="border-t border-zinc-800/70 pt-2.5 text-[11px] text-zinc-500">
                      Preview active in Comparator above
                    </div>
                  ) : (
                    <PreviewCardStage
                      candidate={cand}
                      pins={candPins}
                      interactive={comparePinsEnabled && !isEliminated}
                      onStageClick={(xPct, yPct) => {
                        setPinCandidateId(cand.id);
                        setPinXPct(xPct);
                        setPinYPct(yPct);
                      }}
                    />
                  )}

                  <div className="flex flex-wrap items-center justify-between gap-2 border-t border-zinc-800/70 pt-2.5">
                    <div className="flex flex-wrap items-center gap-2">
                      {deskEnabled &&
                        cand.workspaceId !== undefined &&
                        cand.workspaceId !== "" && (
                          <button
                            type="button"
                            onClick={() => {
                              if (cand.workspaceId !== undefined) {
                                onOpenDeskForWorkspace(cand.workspaceId);
                              }
                            }}
                            className="inline-flex items-center gap-1 border border-zinc-800 bg-zinc-950 px-2 py-1 text-[11px] text-zinc-300 hover:bg-zinc-900"
                          >
                            <PlayIcon className="h-3 w-3" />
                            Open Desk
                          </button>
                        )}

                      {artifactsEnabled && !isEliminated && (
                        <button
                          type="button"
                          onClick={() => {
                            setArtifactCandidateId(
                              artifactCandidateId === cand.id ? null : cand.id,
                            );
                          }}
                          className="border border-zinc-800 bg-zinc-950 px-2 py-1 text-[11px] text-zinc-300 hover:bg-zinc-900"
                        >
                          Report Artifact
                        </button>
                      )}

                      {comparePinsEnabled && !isEliminated && (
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
                          Add Pin
                        </button>
                      )}

                      {bugBallEnabled && onOpenReportBug !== undefined && (
                        <button
                          type="button"
                          onClick={() => {
                            const latestArt = latestArtifact(cand);
                            onOpenReportBug({
                              candidateId: cand.id,
                              branchName: cand.branchName,
                              ...(detail.topic.repoId !== undefined
                                ? { repoId: detail.topic.repoId }
                                : {}),
                              ...(latestArt?.commitSha !== undefined &&
                              latestArt.commitSha !== ""
                                ? { commitSha: latestArt.commitSha }
                                : {}),
                              ...(latestArt?.previewUrl !== undefined &&
                              latestArt.previewUrl !== ""
                                ? { previewUrl: latestArt.previewUrl }
                                : {}),
                              ...(latestArt?.screenshotUrl !== undefined &&
                              latestArt.screenshotUrl !== ""
                                ? { screenshotUrl: latestArt.screenshotUrl }
                                : {}),
                              defaultTitle: `Issue on ${cand.label}`,
                            });
                          }}
                          className="inline-flex items-center gap-1 border border-zinc-800 bg-zinc-950 px-2 py-1 text-[11px] text-zinc-300 hover:bg-zinc-900"
                        >
                          <BugIcon className="h-3 w-3" />
                          Report Bug
                        </button>
                      )}

                      {trustProofEnabled && (
                        <div className="inline-flex items-center gap-1">
                          <select
                            aria-label="Proof builder engine"
                            value={proofBuilderEngine}
                            onChange={(e) => {
                              setProofBuilderEngine(
                                e.target.value as BuilderEngine,
                              );
                            }}
                            className="border border-zinc-800 bg-zinc-950 px-1.5 py-1 font-mono text-[11px] text-zinc-300"
                          >
                            <option value="claude_code">claude_code</option>
                            <option value="codex">codex</option>
                            <option value="local_llm">local_llm</option>
                            <option value="human">human</option>
                          </select>
                          <button
                            type="button"
                            disabled={generateProofCardMutation.isPending}
                            onClick={() => {
                              generateProofCardMutation.mutate(cand);
                            }}
                            className="inline-flex items-center gap-1 border border-zinc-800 bg-zinc-950 px-2 py-1 text-[11px] text-zinc-300 hover:bg-zinc-900 disabled:opacity-50"
                          >
                            <FileCheckIcon className="h-3 w-3" />
                            <span>Generate Proof Card</span>
                          </button>
                        </div>
                      )}
                    </div>

                    {adoptCleanupEnabled &&
                      (cand.status === "exploring" || cand.status === "ready") &&
                      (detail.topic.status === "open" ||
                        (detail.topic.status === "adopting" &&
                          detail.topic.adoptedCandidateId === cand.id)) && (
                        <button
                          type="button"
                          onClick={() => {
                            setAdoptCandidateId(
                              adoptCandidateId === cand.id ? null : cand.id,
                            );
                          }}
                          className="inline-flex items-center gap-1 border border-zinc-300 bg-zinc-100 px-2.5 py-1 text-[11px] font-medium text-zinc-950 hover:bg-zinc-200"
                        >
                          <CheckIcon className="h-3 w-3" />
                          {detail.topic.status === "adopting"
                            ? "Resume Adopt"
                            : "Adopt & Merge"}
                        </button>
                      )}
                  </div>

                  {cand.cleanupStatus !== "none" && (
                    <p
                      className={`font-mono text-[11px] ${
                        cand.cleanupStatus === "cleanup_failed"
                          ? "text-amber-300"
                          : "text-zinc-500"
                      }`}
                    >
                      cleanup: {cand.cleanupStatus}
                      {cand.cleanupError !== "" ? ` · ${cand.cleanupError}` : ""}
                    </p>
                  )}

                  {trustProofEnabled &&
                    (() => {
                      const cards = proofCardsQuery.data ?? [];
                      const candCard =
                        cards.find((pc) => pc.candidateId === cand.id) ??
                        cards.find(
                          (pc) =>
                            (pc.candidateId === undefined ||
                              pc.candidateId === "") &&
                            pc.branchName === cand.branchName &&
                            (detail.topic.repoId === undefined ||
                              detail.topic.repoId === "" ||
                              pc.repoId === detail.topic.repoId),
                        );
                      return candCard !== undefined ? (
                        <TrustProofCard card={candCard} />
                      ) : null;
                    })()}

                  {artifactCandidateId === cand.id && (
                    <form
                      onSubmit={(e: SubmitEvent<HTMLFormElement>) => {
                        e.preventDefault();
                        reportArtifactMutation.mutate();
                      }}
                      className="space-y-2 border border-zinc-800 bg-zinc-950 p-3"
                    >
                      <div className="grid grid-cols-2 gap-2">
                        <label className="space-y-1">
                          <span className="text-zinc-400">Artifact type</span>
                          <select
                            value={artifactType}
                            onChange={(e) => {
                              const v = e.target.value;
                              if (
                                v === "web" ||
                                v === "api" ||
                                v === "mobile" ||
                                v === "desktop"
                              ) {
                                setArtifactType(v);
                              }
                            }}
                            className="w-full border border-zinc-800 bg-zinc-900 px-2 py-1 text-zinc-100"
                          >
                            <option value="web">web</option>
                            <option value="api">api</option>
                            <option value="mobile">mobile</option>
                            <option value="desktop">desktop</option>
                          </select>
                        </label>
                        <label className="space-y-1">
                          <span className="text-zinc-400">Status</span>
                          <select
                            value={artifactStatus}
                            onChange={(e) => {
                              const v = e.target.value;
                              if (
                                v === "building" ||
                                v === "ready" ||
                                v === "failed" ||
                                v === "destroyed"
                              ) {
                                setArtifactStatus(v);
                              }
                            }}
                            className="w-full border border-zinc-800 bg-zinc-900 px-2 py-1 text-zinc-100"
                          >
                            <option value="ready">ready</option>
                            <option value="building">building</option>
                            <option value="failed">failed</option>
                          </select>
                        </label>
                      </div>

                      {artifactType === "api" ? (
                        <div className="space-y-2">
                          <textarea
                            rows={2}
                            value={artifactPerfMetrics}
                            onChange={(e) => {
                              setArtifactPerfMetrics(e.target.value);
                            }}
                            placeholder='Perf metrics JSON e.g. {"p95Ms": 42}'
                            className="w-full border border-zinc-800 bg-zinc-900 px-2 py-1 font-mono text-zinc-100"
                          />
                          <textarea
                            rows={2}
                            value={artifactSampleResp}
                            onChange={(e) => {
                              setArtifactSampleResp(e.target.value);
                            }}
                            placeholder='Sample response JSON e.g. {"ok": true}'
                            className="w-full border border-zinc-800 bg-zinc-900 px-2 py-1 font-mono text-zinc-100"
                          />
                          <textarea
                            rows={2}
                            value={artifactOpenapiDiff}
                            onChange={(e) => {
                              setArtifactOpenapiDiff(e.target.value);
                            }}
                            placeholder="OpenAPI diff JSON"
                            className="w-full border border-zinc-800 bg-zinc-900 px-2 py-1 font-mono text-zinc-100"
                          />
                        </div>
                      ) : artifactType === "mobile" ||
                        artifactType === "desktop" ? (
                        <div className="space-y-2">
                          <div className="grid grid-cols-2 gap-2">
                            <input
                              value={artifactPlatform}
                              onChange={(e) => {
                                setArtifactPlatform(e.target.value);
                              }}
                              placeholder={
                                artifactType === "mobile"
                                  ? "Platform (ios / android)"
                                  : "Platform (macos / windows / linux)"
                              }
                              className="w-full border border-zinc-800 bg-zinc-900 px-2 py-1 font-mono text-zinc-100"
                            />
                            <input
                              value={artifactCommitSha}
                              onChange={(e) => {
                                setArtifactCommitSha(e.target.value);
                              }}
                              placeholder="Commit SHA (optional)"
                              className="w-full border border-zinc-800 bg-zinc-900 px-2 py-1 font-mono text-zinc-100"
                            />
                          </div>
                          <input
                            value={artifactInstallUrl}
                            onChange={(e) => {
                              setArtifactInstallUrl(e.target.value);
                            }}
                            placeholder="Install binary URL (https://...)"
                            className="w-full border border-zinc-800 bg-zinc-900 px-2 py-1 font-mono text-zinc-100"
                          />
                          <input
                            value={artifactScreenshotsRaw}
                            onChange={(e) => {
                              setArtifactScreenshotsRaw(e.target.value);
                            }}
                            placeholder="Screenshots URLs (comma-separated)"
                            className="w-full border border-zinc-800 bg-zinc-900 px-2 py-1 font-mono text-zinc-100"
                          />
                          {artifactType === "mobile" ? (
                            <input
                              value={artifactHeatmapUrl}
                              onChange={(e) => {
                                setArtifactHeatmapUrl(e.target.value);
                              }}
                              placeholder="Pixel diff heatmap URL (optional)"
                              className="w-full border border-zinc-800 bg-zinc-900 px-2 py-1 font-mono text-zinc-100"
                            />
                          ) : (
                            <input
                              value={artifactRecordingUrl}
                              onChange={(e) => {
                                setArtifactRecordingUrl(e.target.value);
                              }}
                              placeholder="Recording video URL (optional)"
                              className="w-full border border-zinc-800 bg-zinc-900 px-2 py-1 font-mono text-zinc-100"
                            />
                          )}
                        </div>
                      ) : (
                        <div className="space-y-2">
                          <input
                            value={artifactPreviewUrl}
                            onChange={(e) => {
                              setArtifactPreviewUrl(e.target.value);
                            }}
                            placeholder={`https://${cand.canonicalPreviewHost}`}
                            className="w-full border border-zinc-800 bg-zinc-900 px-2 py-1 font-mono text-zinc-100"
                          />
                          <input
                            value={artifactScreenshotUrl}
                            onChange={(e) => {
                              setArtifactScreenshotUrl(e.target.value);
                            }}
                            placeholder="Screenshot URL (optional)"
                            className="w-full border border-zinc-800 bg-zinc-900 px-2 py-1 font-mono text-zinc-100"
                          />
                          {deskEnabled && (
                            <select
                              aria-label="Managed preview workspace"
                              value={artifactContainerId}
                              onChange={(e) => {
                                setArtifactContainerId(e.target.value);
                              }}
                              className="w-full border border-zinc-800 bg-zinc-900 px-2 py-1 font-mono text-zinc-100"
                            >
                              <option value="">
                                No managed preview workspace (optional)
                              </option>
                              {(workspacesQuery.data ?? [])
                                .filter((ws) => ws.memberId === cand.memberId)
                                .map((ws) => (
                                  <option key={ws.id} value={ws.id}>
                                    {ws.name} ({ws.branchName} · {ws.status})
                                  </option>
                                ))}
                            </select>
                          )}
                        </div>
                      )}

                      <div className="flex justify-end gap-2">
                        <button
                          type="button"
                          onClick={() => {
                            setArtifactCandidateId(null);
                          }}
                          className="border border-zinc-800 px-2.5 py-1 text-zinc-300"
                        >
                          Cancel
                        </button>
                        <button
                          type="submit"
                          disabled={reportArtifactMutation.isPending}
                          className="border border-zinc-200 bg-zinc-100 px-2.5 py-1 font-medium text-zinc-950"
                        >
                          Save Artifact
                        </button>
                      </div>
                    </form>
                  )}

                  {pinCandidateId === cand.id && (
                    <form
                      onSubmit={(e: SubmitEvent<HTMLFormElement>) => {
                        e.preventDefault();
                        createPinMutation.mutate();
                      }}
                      className="space-y-2 border border-zinc-800 bg-zinc-950 p-3"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-zinc-400">
                        <span>
                          Pin coordinates: ({String(pinXPct)}%,{" "}
                          {String(pinYPct)}%)
                        </span>
                        <input
                          value={pinAnchorPath}
                          onChange={(e) => {
                            setPinAnchorPath(e.target.value);
                          }}
                          placeholder="DOM/JSON anchor path (optional)"
                          className="border border-zinc-800 bg-zinc-900 px-2 py-0.5 font-mono text-zinc-100"
                        />
                      </div>
                      <input
                        required
                        aria-label="Review pin comment"
                        value={pinBody}
                        onChange={(e) => {
                          setPinBody(e.target.value);
                        }}
                        placeholder="Leave coordinate review feedback..."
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
                          disabled={createPinMutation.isPending}
                          className="border border-zinc-200 bg-zinc-100 px-2.5 py-1 font-medium text-zinc-950"
                        >
                          Save Pin
                        </button>
                      </div>
                    </form>
                  )}

                  {adoptCandidateId === cand.id && (
                    <form
                      onSubmit={(e: SubmitEvent<HTMLFormElement>) => {
                        e.preventDefault();
                        adoptMutation.mutate();
                      }}
                      className="space-y-2 border border-emerald-900/70 bg-zinc-950 p-3"
                    >
                      <p className="text-zinc-200">
                        Merge{" "}
                        <code className="font-mono">{cand.branchName}</code>{" "}
                        into{" "}
                        <code className="font-mono">
                          {detail.topic.baseBranch}
                        </code>{" "}
                        and eliminate sibling explorations?
                      </p>
                      <input
                        value={adoptCommitTitle}
                        onChange={(e) => {
                          setAdoptCommitTitle(e.target.value);
                        }}
                        placeholder="Merge commit title (optional)"
                        className="w-full border border-zinc-800 bg-zinc-900 px-2.5 py-1 text-zinc-100"
                      />
                      <label className="flex items-center gap-2 text-zinc-300">
                        <input
                          type="checkbox"
                          checked={adoptCleanupWorkspaces}
                          onChange={(e) => {
                            setAdoptCleanupWorkspaces(e.target.checked);
                          }}
                        />
                        Auto-sleep sibling desks & destroy sibling preview
                        containers
                      </label>
                      <div className="flex justify-end gap-2">
                        <button
                          type="button"
                          onClick={() => {
                            setAdoptCandidateId(null);
                          }}
                          className="border border-zinc-800 px-2.5 py-1 text-zinc-300"
                        >
                          Cancel
                        </button>
                        <button
                          type="submit"
                          disabled={adoptMutation.isPending}
                          className="border border-emerald-400 bg-emerald-300 px-2.5 py-1 font-medium text-zinc-950"
                        >
                          {adoptMutation.isPending
                            ? "Merging..."
                            : "Confirm Adopt & Cleanup"}
                        </button>
                      </div>
                    </form>
                  )}

                  {candPins.length > 0 && (
                    <ul className="space-y-1.5 border-t border-zinc-800/70 pt-2">
                      {candPins.map((pin, idx) => (
                        <li
                          key={pin.id}
                          className="flex items-start justify-between gap-2 bg-zinc-950/70 px-2.5 py-1.5"
                        >
                          <div className="flex items-start gap-2">
                            {hybridSynthesisEnabled &&
                              detail.topic.status === "open" &&
                              !isEliminated && (
                                <input
                                  type="checkbox"
                                  aria-label={`Highlight pin ${pin.body} for synthesis`}
                                  checked={selectedSynthesisPinIds.includes(
                                    pin.id,
                                  )}
                                  onChange={() => {
                                    toggleSynthesisPin(pin.id);
                                  }}
                                  className="mt-0.5"
                                />
                              )}
                            <div className="space-y-0.5">
                              <p
                                className={
                                  pin.resolved
                                    ? "text-zinc-500 line-through"
                                    : "text-zinc-200"
                                }
                              >
                                <span className="mr-1.5 font-mono text-[11px] text-zinc-400">
                                  #{String(idx + 1)} ({String(pin.xPct)}%,{" "}
                                  {String(pin.yPct)}%)
                                </span>
                                {pin.body}
                              </p>
                              <p className="font-mono text-[10px] text-zinc-500">
                                {pin.authorDisplayName}
                                {pin.anchorPath !== ""
                                  ? ` · ${pin.anchorPath}`
                                  : ""}
                              </p>
                            </div>
                          </div>
                          <button
                            type="button"
                            onClick={() => {
                              togglePinResolvedMutation.mutate({
                                pinId: pin.id,
                                resolved: !pin.resolved,
                              });
                            }}
                            className="shrink-0 border border-zinc-800 px-2 py-0.5 text-[10px] text-zinc-300 hover:bg-zinc-900"
                          >
                            {pin.resolved ? "Reopen" : "Resolve"}
                          </button>
                        </li>
                      ))}
                    </ul>
                  )}
                </article>
              );
            })}
          </div>

          {shareLinksEnabled &&
            guestFeedbackQuery.data !== undefined &&
            (guestFeedbackQuery.data.pins.length > 0 ||
              guestFeedbackQuery.data.voteTotals.length > 0) && (
              <section
                aria-label="External guest review feedback"
                className="space-y-2 border border-zinc-800/80 bg-zinc-900/20 p-4 text-xs"
              >
                <div className="flex items-center justify-between border-b border-zinc-800/70 pb-2">
                  <div className="flex items-center gap-2 font-medium text-zinc-100">
                    <LinkIcon className="h-3.5 w-3.5 text-zinc-400" />
                    <span>External Guest Feedback (F4.7)</span>
                  </div>
                  <span className="font-mono text-[11px] tabular-nums text-zinc-400">
                    {String(guestFeedbackQuery.data.pins.length)} guest pin(s)
                  </span>
                </div>

                {guestFeedbackQuery.data.voteTotals.length > 0 && (
                  <div className="flex flex-wrap gap-2">
                    {guestFeedbackQuery.data.voteTotals.map((vt) => {
                      const cand = detail.candidates.find(
                        (c) => c.id === vt.candidateId,
                      );
                      return (
                        <span
                          key={vt.candidateId}
                          className="border border-zinc-800 bg-zinc-950 px-2 py-0.5 font-mono text-[11px] tabular-nums text-zinc-200"
                        >
                          {cand?.label ?? vt.candidateId}:{" "}
                          {String(vt.guestVoteCount)} guest vote(s)
                        </span>
                      );
                    })}
                  </div>
                )}

                {guestFeedbackQuery.data.pins.length > 0 && (
                  <ul className="divide-y divide-zinc-900 border border-zinc-800/80">
                    {guestFeedbackQuery.data.pins.map((gp) => {
                      const cand = detail.candidates.find(
                        (c) => c.id === gp.candidateId,
                      );
                      return (
                        <li
                          key={gp.id}
                          className="flex items-center justify-between gap-2 px-3 py-2"
                        >
                          <div className="space-y-0.5">
                            <p className="text-zinc-200">{gp.body}</p>
                            <p className="font-mono text-[10px] text-zinc-500">
                              {gp.guestName} · {cand?.label ?? gp.candidateId} · (
                              {String(gp.xPct)}%, {String(gp.yPct)}%)
                            </p>
                          </div>
                        </li>
                      );
                    })}
                  </ul>
                )}
              </section>
            )}
        </div>
      )}

      {hybridSynthesisEnabled && detail !== undefined && (
        <ArenaSynthesizeModal
          open={synthesizeModalOpen}
          teamId={team.id}
          topicId={detail.topic.id}
          topicTitle={detail.topic.title}
          deskEnabled={deskEnabled}
          selectedPins={selectedSynthesisPins}
          candidates={detail.candidates}
          onSynthesized={(resp) => {
            setSelectedSynthesisPinIds([]);
            setBannerError(null);
            setBannerNotice(
              `Synthesized hybrid branch ${resp.candidate.branchName}`,
            );
          }}
          onClose={() => {
            setSynthesizeModalOpen(false);
          }}
        />
      )}

      {shareLinksEnabled && shareModalOpen && detail !== undefined && (
        <ArenaShareLinksModal
          key={`${team.id}:${detail.topic.id}`}
          open={shareModalOpen}
          teamId={team.id}
          topicId={detail.topic.id}
          topicTitle={detail.topic.title}
          onClose={() => {
            setShareModalOpen(false);
          }}
        />
      )}
    </div>
  );
}
