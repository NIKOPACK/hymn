import { useEffect, useMemo, useState } from "react";
import { PauseIcon, PlayIcon, RotateCcwIcon } from "../../shared/ui/Icons.tsx";

type ReplayFilter = "all" | "ui" | "console" | "network";

interface ParsedReplayEvent {
  index: number;
  timestamp: number;
  offsetMs: number;
  kind: string;
  category: Exclude<ReplayFilter, "all">;
  summary: string;
  url: string;
  viewport: string;
  x: number | null;
  y: number | null;
  status: number | null;
}

interface ReplayPlayerProps {
  replayEventsJson: string;
  replayDurationMs: number;
  replayEventCount: number;
  replaySummary: string;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function readString(
  obj: Record<string, unknown>,
  nested: Record<string, unknown> | null,
  ...keys: string[]
): string {
  for (const key of keys) {
    const top = obj[key];
    if (typeof top === "string" && top.trim() !== "") {
      return top.trim();
    }
    if (nested !== null) {
      const inner = nested[key];
      if (typeof inner === "string" && inner.trim() !== "") {
        return inner.trim();
      }
    }
  }
  return "";
}

function readNumber(
  obj: Record<string, unknown>,
  nested: Record<string, unknown> | null,
  ...keys: string[]
): number | null {
  for (const key of keys) {
    const top = obj[key];
    if (typeof top === "number" && Number.isFinite(top)) {
      return top;
    }
    if (nested !== null) {
      const inner = nested[key];
      if (typeof inner === "number" && Number.isFinite(inner)) {
        return inner;
      }
    }
  }
  return null;
}

function normalizeEventKind(rawType: unknown): string {
  if (typeof rawType === "string" && rawType.trim() !== "") {
    return rawType.trim();
  }
  if (typeof rawType === "number") {
    switch (rawType) {
      case 2:
        return "snapshot";
      case 3:
        return "mutation";
      case 4:
        return "viewport";
      default:
        return `rrweb_${String(rawType)}`;
    }
  }
  return "event";
}

function classifyCategory(kind: string): Exclude<ReplayFilter, "all"> {
  if (kind === "console") {
    return "console";
  }
  if (kind === "network") {
    return "network";
  }
  return "ui";
}

function parseViewportDimensions(vp: string): { width: number; height: number } {
  const match = vp.match(/^(\d+)x(\d+)$/);
  if (match === null) {
    return { width: 1280, height: 720 };
  }
  const w = Number.parseInt(match[1] ?? "1280", 10);
  const h = Number.parseInt(match[2] ?? "720", 10);
  return {
    width: w > 0 ? w : 1280,
    height: h > 0 ? h : 720,
  };
}

function formatOffsetMs(ms: number): string {
  const clamped = Math.max(0, ms);
  return `${(clamped / 1000).toFixed(1)}s`;
}

function parseReplayEvents(rawJson: string): ParsedReplayEvent[] {
  const trimmed = rawJson.trim();
  if (trimmed === "" || trimmed === "[]") {
    return [];
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(trimmed);
  } catch {
    return [];
  }
  if (!Array.isArray(parsed) || parsed.length === 0) {
    return [];
  }

  const rawRecords: Array<{
    ts: number;
    obj: Record<string, unknown>;
  }> = [];
  for (const item of parsed) {
    if (!isRecord(item)) {
      continue;
    }
    const ts = item["timestamp"];
    if (typeof ts !== "number" || !Number.isFinite(ts) || ts < 0) {
      continue;
    }
    rawRecords.push({ ts, obj: item });
  }
  if (rawRecords.length === 0) {
    return [];
  }

  const baseTs = rawRecords[0]?.ts ?? 0;
  return rawRecords.map(({ ts, obj }, index) => {
    const nested = isRecord(obj["data"]) ? obj["data"] : null;
    const kind = normalizeEventKind(obj["type"]);
    const category = classifyCategory(kind);
    const url = readString(obj, nested, "url", "href", "path");
    const viewport = readString(obj, nested, "viewport");
    const target = readString(obj, nested, "target", "selector", "label", "tag");
    const x = readNumber(obj, nested, "x");
    const y = readNumber(obj, nested, "y");
    const status = readNumber(obj, nested, "status");
    const method = readString(obj, nested, "method").toUpperCase();
    const message = readString(obj, nested, "message", "text", "value");

    let summary = kind;
    if (kind === "snapshot" || kind === "navigation") {
      summary = url !== "" ? `${kind} ${url}` : kind;
    } else if (kind === "click") {
      const coords =
        x !== null && y !== null ? ` @(${String(x)},${String(y)})` : "";
      summary = `click ${target !== "" ? target : "element"}${coords}`;
    } else if (kind === "input") {
      summary = `input ${target !== "" ? target : "field"}${message !== "" ? ` = ${message}` : ""}`;
    } else if (kind === "console") {
      summary = `console ${message !== "" ? message : "(log)"}`;
    } else if (kind === "network") {
      const prefix = [method, url].filter((p) => p !== "").join(" ");
      const statusText = status !== null ? ` -> ${String(status)}` : "";
      summary = `network ${prefix !== "" ? prefix : "request"}${statusText}`;
    } else if (kind === "mutation") {
      const count = readNumber(obj, nested, "addedOrChanged");
      summary =
        count !== null
          ? `DOM mutation (${String(count)} nodes)`
          : "DOM mutation";
    } else if (kind === "scroll") {
      summary =
        x !== null && y !== null
          ? `scroll (${String(x)}, ${String(y)})`
          : "scroll";
    } else if (message !== "" || url !== "") {
      summary = `${kind} ${message || url}`;
    }

    return {
      index,
      timestamp: ts,
      offsetMs: Math.max(0, ts - baseTs),
      kind,
      category,
      summary,
      url,
      viewport,
      x,
      y,
      status,
    };
  });
}

export function ReplayPlayer({
  replayEventsJson,
  replayDurationMs,
  replayEventCount,
  replaySummary,
}: ReplayPlayerProps) {
  const events = useMemo(
    () => parseReplayEvents(replayEventsJson),
    [replayEventsJson],
  );
  const maxEventOffset = useMemo(
    () =>
      events.length > 0 ? (events[events.length - 1]?.offsetMs ?? 0) : 0,
    [events],
  );
  const totalDurationMs = Math.max(replayDurationMs, maxEventOffset, 0);

  const [currentMs, setCurrentMs] = useState(0);
  const [playing, setPlaying] = useState(false);
  const [speed, setSpeed] = useState<1 | 2>(1);
  const [filter, setFilter] = useState<ReplayFilter>("all");

  useEffect(() => {
    if (!playing || totalDurationMs <= 0) {
      return;
    }
    const timer = window.setInterval(() => {
      setCurrentMs((prev) => {
        const next = prev + 50 * speed;
        if (next >= totalDurationMs) {
          setPlaying(false);
          return totalDurationMs;
        }
        return next;
      });
    }, 50);
    return () => {
      window.clearInterval(timer);
    };
  }, [playing, speed, totalDurationMs]);

  const activeIndex = useMemo(() => {
    if (events.length === 0) {
      return -1;
    }
    let idx = 0;
    for (let i = 0; i < events.length; i += 1) {
      const ev = events[i];
      if (ev !== undefined && ev.offsetMs <= currentMs) {
        idx = i;
      } else {
        break;
      }
    }
    return idx;
  }, [currentMs, events]);

  const activeEvent =
    activeIndex >= 0 ? (events[activeIndex] ?? null) : null;

  const stageContext = useMemo(() => {
    let route = "";
    let viewport = "1280x720";
    let clickPoint: { x: number; y: number } | null = null;
    for (let i = 0; i <= activeIndex && i < events.length; i += 1) {
      const ev = events[i];
      if (ev === undefined) {
        continue;
      }
      if (
        (ev.kind === "snapshot" ||
          ev.kind === "navigation" ||
          ev.kind === "route") &&
        ev.url !== ""
      ) {
        route = ev.url;
      }
      if (ev.viewport !== "") {
        viewport = ev.viewport;
      }
      if (ev.kind === "click" && ev.x !== null && ev.y !== null) {
        clickPoint = { x: ev.x, y: ev.y };
      }
    }
    return { route, viewport, clickPoint };
  }, [activeIndex, events]);

  const filteredEvents = useMemo(() => {
    if (filter === "all") {
      return events;
    }
    return events.filter((ev) => ev.category === filter);
  }, [events, filter]);

  if (events.length === 0) {
    return (
      <section
        aria-label="60s interaction replay"
        className="space-y-1.5 border border-zinc-800/80 bg-zinc-900/20 p-3"
      >
        <div className="flex items-center justify-between">
          <p className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
            60s Replay ({String(replayEventCount)} events)
          </p>
          <span className="font-mono text-[10px] tabular-nums text-zinc-500">
            {formatOffsetMs(replayDurationMs)}
          </span>
        </div>
        {replaySummary !== "" ? (
          <pre className="whitespace-pre-wrap font-mono text-[11px] text-zinc-300">
            {replaySummary}
          </pre>
        ) : (
          <p className="text-zinc-600">No 60s replay events captured</p>
        )}
      </section>
    );
  }

  const vp = parseViewportDimensions(stageContext.viewport);
  const clickXPct =
    stageContext.clickPoint !== null
      ? Math.min(100, Math.max(0, (stageContext.clickPoint.x / vp.width) * 100))
      : null;
  const clickYPct =
    stageContext.clickPoint !== null
      ? Math.min(100, Math.max(0, (stageContext.clickPoint.y / vp.height) * 100))
      : null;

  return (
    <section
      aria-label="60s interaction replay"
      className="space-y-2.5 border border-zinc-800/80 bg-zinc-900/20 p-3"
    >
      <div className="flex items-center justify-between">
        <p className="font-mono text-[10px] uppercase tracking-wider text-zinc-400">
          60s Replay ({String(events.length)} events)
        </p>
        <span className="font-mono text-[11px] tabular-nums text-zinc-300">
          {formatOffsetMs(currentMs)} / {formatOffsetMs(totalDurationMs)}
        </span>
      </div>

      <div className="relative aspect-video w-full overflow-hidden border border-zinc-800 bg-zinc-950 p-2.5 font-mono text-[11px]">
        <div className="flex items-center justify-between gap-2 border-b border-zinc-900 pb-1.5 text-[10px] text-zinc-500">
          <span className="truncate">
            {stageContext.route !== "" ? stageContext.route : "/"}
          </span>
          <span className="shrink-0 tabular-nums">{stageContext.viewport}</span>
        </div>

        <div className="mt-2 space-y-1 text-zinc-300">
          <div className="text-[10px] uppercase text-zinc-500">
            {activeEvent !== null ? activeEvent.kind : "ready"}
          </div>
          <p className="break-words text-[11px] text-zinc-200">
            {activeEvent !== null ? activeEvent.summary : "Ready to replay"}
          </p>
        </div>

        {clickXPct !== null && clickYPct !== null && (
          <div
            aria-label="Replay cursor position"
            style={{
              left: `${String(clickXPct)}%`,
              top: `${String(clickYPct)}%`,
            }}
            className="pointer-events-none absolute h-3 w-3 -translate-x-1/2 -translate-y-1/2 rounded-full border border-rose-400 bg-rose-500/40"
          />
        )}
      </div>

      <div className="flex items-center gap-2">
        <button
          type="button"
          aria-label={playing ? "Pause replay" : "Play replay"}
          onClick={() => {
            if (!playing && currentMs >= totalDurationMs) {
              setCurrentMs(0);
            }
            setPlaying((prev) => !prev);
          }}
          className="flex h-7 w-7 shrink-0 items-center justify-center border border-zinc-800 bg-zinc-950 text-zinc-200 hover:bg-zinc-900"
        >
          {playing ? (
            <PauseIcon className="h-3.5 w-3.5" />
          ) : (
            <PlayIcon className="h-3.5 w-3.5" />
          )}
        </button>
        <button
          type="button"
          aria-label="Reset replay"
          onClick={() => {
            setPlaying(false);
            setCurrentMs(0);
          }}
          className="flex h-7 w-7 shrink-0 items-center justify-center border border-zinc-800 bg-zinc-950 text-zinc-400 hover:bg-zinc-900 hover:text-zinc-200"
        >
          <RotateCcwIcon className="h-3.5 w-3.5" />
        </button>
        <input
          type="range"
          aria-label="Replay timeline scrubber"
          min={0}
          max={Math.max(totalDurationMs, 1)}
          value={Math.min(currentMs, Math.max(totalDurationMs, 1))}
          onChange={(e) => {
            setPlaying(false);
            setCurrentMs(Number.parseInt(e.target.value, 10) || 0);
          }}
          className="min-w-0 flex-1 accent-zinc-200"
        />
        <button
          type="button"
          aria-label="Toggle replay speed"
          onClick={() => {
            setSpeed((prev) => (prev === 1 ? 2 : 1));
          }}
          className="border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-[10px] tabular-nums text-zinc-300 hover:bg-zinc-900"
        >
          {String(speed)}x
        </button>
      </div>

      <div
        role="group"
        aria-label="Filter replay events"
        className="flex items-center gap-1"
      >
        {(
          [
            { id: "all", label: "All" },
            { id: "ui", label: "UI" },
            { id: "console", label: "Console" },
            { id: "network", label: "Network" },
          ] as const
        ).map((tab) => (
          <button
            key={tab.id}
            type="button"
            aria-pressed={filter === tab.id}
            onClick={() => {
              setFilter(tab.id);
            }}
            className={`border px-2 py-0.5 font-mono text-[10px] ${
              filter === tab.id
                ? "border-zinc-500 bg-zinc-800 text-zinc-100"
                : "border-zinc-800 bg-zinc-950 text-zinc-400 hover:text-zinc-200"
            }`}
          >
            {tab.label}
          </button>
        ))}
      </div>

      <ul className="max-h-40 divide-y divide-zinc-900 overflow-y-auto border border-zinc-800/80 bg-zinc-950 font-mono text-[11px]">
        {filteredEvents.length === 0 ? (
          <li className="px-2.5 py-2 text-zinc-600">
            No {filter} events in replay
          </li>
        ) : (
          filteredEvents.map((ev) => {
            const isActive = activeEvent?.index === ev.index;
            return (
              <li key={ev.index}>
                <button
                  type="button"
                  aria-current={isActive ? "true" : undefined}
                  onClick={() => {
                    setPlaying(false);
                    setCurrentMs(ev.offsetMs);
                  }}
                  className={`flex w-full items-start gap-2 px-2.5 py-1.5 text-left ${
                    isActive
                      ? "bg-zinc-900 text-zinc-100"
                      : "text-zinc-400 hover:bg-zinc-900/50 hover:text-zinc-200"
                  }`}
                >
                  <span className="shrink-0 text-zinc-500 tabular-nums">
                    +{formatOffsetMs(ev.offsetMs)}
                  </span>
                  <span className="min-w-0 flex-1 break-words">{ev.summary}</span>
                </button>
              </li>
            );
          })
        )}
      </ul>
    </section>
  );
}
