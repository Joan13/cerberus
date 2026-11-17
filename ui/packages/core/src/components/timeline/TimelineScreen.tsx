import React, {
  useState,
  useEffect,
  useMemo,
  useRef,
  useCallback,
} from "react";
import type { StreamConfig } from "../../types/stream";
import type { NavigationIntent } from "../../types/navigation";
import {
  getTimeline,
  type TimelineItem,
  type RecordingStatus,
  liveStreamUrl,
  clipStreamUrl,
} from "../../api/client";
import { Icon } from "../Icon";
import { TimelineTrack } from "./TimelineTrack";
import { type ZoomRange, ZOOM_DURATIONS_MS } from "./types";
import { TimelineControls } from "./TimelineControls";
import { TimelineTooltip } from "./TimelineTooltip";
import { TrimBar, type TrimRange } from "./TrimBar";
import { ExportModal } from "./ExportModal";

export interface TimelineScreenProps {
  cameras: StreamConfig[];
  selectedCameraId?: string | null;
  initialTimestamp?: string;
  onDispatchIntent?: (intent: NavigationIntent) => void;
  apiEndpoint?: string;
  retentionDays?: number;
  recordings?: Record<string, RecordingStatus>;
}

const ZOOM_PRESETS: ZoomRange[] = [
  "1m",
  "5m",
  "15m",
  "30m",
  "1h",
  "3h",
  "6h",
  "12h",
  "24h",
  "7d",
];

const EMPTY_RECORDINGS: Record<string, RecordingStatus> = {};

export const TimelineScreen: React.FC<TimelineScreenProps> = ({
  cameras,
  selectedCameraId: initialCamId,
  initialTimestamp,
  onDispatchIntent,
  retentionDays = 7,
  recordings: recordingsProp,
}) => {
  const [selectedCamId, setSelectedCamId] = useState<string>(() => {
    if (initialCamId && initialCamId !== "ALL") return initialCamId;
    const first = cameras.find((c) => c.enabled);
    return first?.id ?? cameras[0]?.id ?? "";
  });

  const effectiveRecordings = useMemo(
    () => recordingsProp || EMPTY_RECORDINGS,
    [recordingsProp],
  );

  const [isMultiCamera, setIsMultiCamera] = useState<boolean>(
    () => initialCamId === "ALL",
  );
  const [multiViewMode, setMultiViewMode] = useState<"grid" | "focus">("grid");
  const [zoom, setZoom] = useState<ZoomRange>("6h");
  const [currentTime, setCurrentTime] = useState<Date>(() => {
    if (initialTimestamp) {
      const d = new Date(initialTimestamp);
      if (!isNaN(d.getTime())) return d;
    }
    return new Date();
  });

  const [isLive, setIsLive] = useState<boolean>(!initialTimestamp);
  const [isPlaying, setIsPlaying] = useState<boolean>(false);
  const [playbackRate, setPlaybackRate] = useState<number>(1);
  const [items, setItems] = useState<TimelineItem[]>([]);
  const [loading, setLoading] = useState<boolean>(false);

  // Filters
  const [filters, setFilters] = useState<Record<string, boolean>>({
    motion: true,
    manual: true,
    continuous: true,
    snapshot: true,
  });

  // Tag filters (TL-07)
  const [selectedTags, setSelectedTags] = useState<string[]>([]);

  const availableTags = useMemo(() => {
    const set = new Set<string>();
    cameras.forEach((c) => {
      (c.tags || []).forEach((t) => {
        if (t && t.trim()) set.add(t.trim());
      });
    });
    return Array.from(set).sort();
  }, [cameras]);

  const matchingCameraIds = useMemo(() => {
    if (selectedTags.length === 0) return null;
    const ids = new Set<string>();
    cameras.forEach((c) => {
      if (c.id && (c.tags || []).some((t) => selectedTags.includes(t))) {
        ids.add(c.id);
      }
    });
    return ids;
  }, [cameras, selectedTags]);

  const displayItems = useMemo(() => {
    if (!matchingCameraIds) return items;
    return items.filter((it) => matchingCameraIds.has(it.stream_id));
  }, [items, matchingCameraIds]);

  // Tooltip
  const [hoveredItem, setHoveredItem] = useState<{
    item: TimelineItem;
    x: number;
    y: number;
  } | null>(null);

  // Deep link feedback
  const [copiedLink, setCopiedLink] = useState<boolean>(false);

  // Date jump input & retention validation (TL-04)
  const [dateInputValue, setDateInputValue] = useState<string>("");
  const [inputMode, setInputMode] = useState<"picker" | "text">("picker");
  const [retentionWarning, setRetentionWarning] = useState<string | null>(null);

  // Trimming & Export
  const [isTrimMode, setIsTrimMode] = useState<boolean>(false);
  const [trimRange, setTrimRange] = useState<TrimRange | null>(null);
  const [isLooping, setIsLooping] = useState<boolean>(false);
  const [isExportModalOpen, setIsExportModalOpen] = useState<boolean>(false);

  const videoRef = useRef<HTMLVideoElement>(null);
  const playTimerRef = useRef<number | null>(null);

  // Window range: kept in state so dragging playhead doesn't shift the timeline underneath
  const [windowRange, setWindowRange] = useState<{ start: Date; end: Date }>(
    () => {
      const dur = ZOOM_DURATIONS_MS[zoom];
      if (initialTimestamp) {
        const d = new Date(initialTimestamp);
        if (!isNaN(d.getTime())) {
          const now = new Date();
          let end = new Date(d.getTime() + dur / 2);
          if (end > now) end = now;
          const start = new Date(end.getTime() - dur);
          return { start, end };
        }
      }
      const end = new Date();
      const start = new Date(end.getTime() - dur);
      return { start, end };
    },
  );

  const { start: windowStart, end: windowEnd } = windowRange;

  // Load timeline events
  const loadEvents = useCallback(async () => {
    setLoading(true);
    try {
      const activeTypes = Object.entries(filters)
        .filter(([, v]) => v)
        .map(([k]) => k)
        .join(",");

      const data = await getTimeline({
        stream_id: isMultiCamera ? undefined : selectedCamId,
        start: windowStart.toISOString(),
        end: windowEnd.toISOString(),
        types: activeTypes,
      });
      setItems(data);
    } catch {
      // Fallback
    } finally {
      setLoading(false);
    }
  }, [selectedCamId, isMultiCamera, windowStart, windowEnd, filters]);

  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect
    loadEvents();
  }, [loadEvents]);

  // Active clip covering currentTime (if any)
  const activeClip = useMemo(() => {
    const curMs = currentTime.getTime();
    return displayItems.find(
      (it) =>
        it.clip_id &&
        (!selectedCamId || it.stream_id === selectedCamId) &&
        curMs >= new Date(it.start_time).getTime() &&
        curMs <= new Date(it.end_time).getTime(),
    );
  }, [displayItems, selectedCamId, currentTime]);

  // Sync video playback rate
  useEffect(() => {
    if (videoRef.current) {
      videoRef.current.playbackRate = playbackRate;
    }
  }, [playbackRate]);

  // Playback timer simulation / synchronization (used when across gaps or when video tag is absent)
  useEffect(() => {
    if (!isPlaying) {
      if (playTimerRef.current) clearInterval(playTimerRef.current);
      return;
    }

    // When playing a real clip with an active video element, onTimeUpdate handles playhead advancement
    if (activeClip && videoRef.current) {
      if (playTimerRef.current) clearInterval(playTimerRef.current);
      return;
    }

    const intervalMs = 100;
    playTimerRef.current = window.setInterval(() => {
      setCurrentTime((prev) => {
        const next = new Date(prev.getTime() + intervalMs * playbackRate);
        if (isLooping && trimRange && next >= trimRange.outTime) {
          return new Date(trimRange.inTime);
        }
        if (next >= new Date()) {
          setIsPlaying(false);
          setIsLive(true);
          return new Date();
        }
        return next;
      });
    }, intervalMs);

    return () => {
      if (playTimerRef.current) clearInterval(playTimerRef.current);
    };
  }, [isPlaying, playbackRate, isLooping, trimRange, activeClip]);

  // Update zoom and recalculate windowRange
  const handleZoomChange = (newZoom: ZoomRange) => {
    setZoom(newZoom);
    const dur = ZOOM_DURATIONS_MS[newZoom];
    if (isLive) {
      const end = new Date();
      const start = new Date(end.getTime() - dur);
      setWindowRange({ start, end });
    } else {
      const now = new Date();
      let end = new Date(currentTime.getTime() + dur / 2);
      if (end > now) end = now;
      const start = new Date(end.getTime() - dur);
      setWindowRange({ start, end });
    }
  };

  // Timestamp parsing and retention validation (TL-04)
  const parseTimestamp = useCallback((val: string): Date | null => {
    if (!val || !val.trim()) return null;
    const trimmed = val.trim();
    if (/^\d{10,13}$/.test(trimmed)) {
      const num = Number(trimmed);
      const ms = trimmed.length === 10 ? num * 1000 : num;
      const d = new Date(ms);
      return isNaN(d.getTime()) ? null : d;
    }
    const normalized =
      trimmed.includes(" ") && !trimmed.includes("T")
        ? trimmed.replace(" ", "T")
        : trimmed;
    const d = new Date(normalized);
    return isNaN(d.getTime()) ? null : d;
  }, []);

  const validateTimestampRetention = useCallback(
    (date: Date): { valid: boolean; warning?: string } => {
      const nowMs = Date.now();
      if (date.getTime() > nowMs) {
        return { valid: false, warning: "Cannot jump to future timestamp." };
      }
      const retentionMs = retentionDays * 24 * 60 * 60 * 1000;
      const retentionCutoff = nowMs - retentionMs;
      if (date.getTime() < retentionCutoff) {
        const daysAgo = Math.round(
          (nowMs - date.getTime()) / (24 * 60 * 60 * 1000),
        );
        return {
          valid: false,
          warning: `Timestamp (${date.toISOString().slice(0, 10)}) is ${daysAgo} days old, exceeding system retention policy (${retentionDays} days). Footage has been purged or is unavailable.`,
        };
      }
      return { valid: true };
    },
    [retentionDays],
  );

  // Navigation & Seek handlers (TL-01)
  const handleSeek = useCallback(
    (time: Date) => {
      setCurrentTime(time);
      const now = new Date();
      setIsLive(Math.abs(now.getTime() - time.getTime()) < 2000);

      // Check retention status
      const check = validateTimestampRetention(time);
      if (
        !check.valid &&
        check.warning &&
        time.getTime() < Date.now() - retentionDays * 24 * 3600 * 1000
      ) {
        setRetentionWarning(check.warning);
      } else if (retentionWarning && check.valid) {
        setRetentionWarning(null);
      }

      // Connect seek to HTML5 video element if activeClip is present
      if (activeClip && videoRef.current) {
        const clipStart = new Date(activeClip.start_time).getTime();
        const offsetSec = Math.max(0, (time.getTime() - clipStart) / 1000);
        try {
          videoRef.current.currentTime = Math.min(
            videoRef.current.duration || offsetSec,
            offsetSec,
          );
        } catch {
          // Ignored if video metadata is not ready yet
        }
      }

      // If seeking outside the current window, shift the window to keep time in view
      if (
        time.getTime() < windowStart.getTime() ||
        time.getTime() > windowEnd.getTime()
      ) {
        const dur = ZOOM_DURATIONS_MS[zoom];
        let end = new Date(time.getTime() + dur / 2);
        if (end > now) end = now;
        const start = new Date(end.getTime() - dur);
        setWindowRange({ start, end });
      }
    },
    [
      activeClip,
      windowStart,
      windowEnd,
      zoom,
      retentionDays,
      retentionWarning,
      validateTimestampRetention,
    ],
  );

  const handlePrevEvent = () => {
    const curMs = currentTime.getTime();
    const prevs = displayItems
      .filter((it) => new Date(it.start_time).getTime() < curMs - 1000)
      .sort(
        (a, b) =>
          new Date(b.start_time).getTime() - new Date(a.start_time).getTime(),
      );

    if (prevs.length > 0) {
      handleSeek(new Date(prevs[0].start_time));
    }
  };

  const handleNextEvent = () => {
    const curMs = currentTime.getTime();
    const nexts = displayItems
      .filter((it) => new Date(it.start_time).getTime() > curMs + 1000)
      .sort(
        (a, b) =>
          new Date(a.start_time).getTime() - new Date(b.start_time).getTime(),
      );

    if (nexts.length > 0) {
      handleSeek(new Date(nexts[0].start_time));
    }
  };

  const handleStepFrame = (deltaFrames: number) => {
    setIsPlaying(false);
    setIsLive(false);
    const stepMs = deltaFrames * 33; // ~30 fps frame duration
    const nextTime = new Date(currentTime.getTime() + stepMs);

    if (activeClip && videoRef.current) {
      try {
        videoRef.current.pause();
        const clipStart = new Date(activeClip.start_time).getTime();
        const nextOffsetSec = Math.max(
          0,
          (nextTime.getTime() - clipStart) / 1000,
        );
        videoRef.current.currentTime = Math.min(
          videoRef.current.duration || nextOffsetSec,
          nextOffsetSec,
        );
      } catch {
        // ignore seek / play errors during scrub
      }
    }
    handleSeek(nextTime);
  };

  const handleTogglePlay = () => {
    setIsPlaying((prev) => {
      const next = !prev;
      if (next) {
        setIsLive(false);
        videoRef.current?.play().catch(() => {});
      } else {
        videoRef.current?.pause();
      }
      return next;
    });
  };

  const handleVideoTimeUpdate = () => {
    if (!videoRef.current || !activeClip || !isPlaying) return;
    const clipStart = new Date(activeClip.start_time).getTime();
    const curMs = clipStart + videoRef.current.currentTime * 1000;
    setCurrentTime(new Date(curMs));
  };

  const handleVideoEnded = () => {
    if (isLooping && trimRange) {
      handleSeek(new Date(trimRange.inTime));
      videoRef.current?.play().catch(() => {});
    } else {
      setIsPlaying(false);
    }
  };

  const handleLoadedMetadata = () => {
    if (videoRef.current && activeClip) {
      const clipStart = new Date(activeClip.start_time).getTime();
      const offsetSec = Math.max(0, (currentTime.getTime() - clipStart) / 1000);
      try {
        videoRef.current.currentTime = Math.min(
          videoRef.current.duration || offsetSec,
          offsetSec,
        );
      } catch {
        // ignore duration / seek errors during metadata load
      }
      if (isPlaying) {
        videoRef.current.play().catch(() => {});
      }
    }
  };

  const handleGoLive = () => {
    const now = new Date();
    const dur = ZOOM_DURATIONS_MS[zoom];
    setRetentionWarning(null);
    setWindowRange({ start: new Date(now.getTime() - dur), end: now });
    setCurrentTime(now);
    setIsLive(true);
    setIsPlaying(false);
  };

  const handleDateJumpSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!dateInputValue) return;
    const parsed = parseTimestamp(dateInputValue);
    if (!parsed) {
      setRetentionWarning(
        "Invalid timestamp format. Use YYYY-MM-DD HH:mm:ss or ISO 8601.",
      );
      return;
    }
    const check = validateTimestampRetention(parsed);
    if (!check.valid && check.warning) {
      setRetentionWarning(check.warning);
      handleSeek(parsed);
      return;
    }
    setRetentionWarning(null);
    handleSeek(parsed);
  };

  const handleCopyDeepLink = () => {
    const origin = typeof window !== "undefined" ? window.location.origin : "";
    const params = new URLSearchParams();
    params.set("view", "timeline");
    if (selectedCamId) params.set("camera", selectedCamId);
    const isoTimestamp = currentTime.toISOString();
    params.set("t", isoTimestamp);
    params.set("zoom", zoom);
    const sharedAt = Date.now();
    params.set("shared_at", String(sharedAt));

    // Sign/hash the link for verification (HMAC/checksum style token) (TL-08)
    const rawPayload = `${selectedCamId || ""}:${isoTimestamp}:${zoom}:${sharedAt}`;
    let hash = 5381;
    for (let i = 0; i < rawPayload.length; i++) {
      hash = ((hash << 5) + hash + rawPayload.charCodeAt(i)) & 0xffffffff;
    }
    const signature = Math.abs(hash).toString(16).padStart(8, "0");
    params.set("sig", signature);

    const url = `${origin}/timeline?${params.toString()}`;
    if (navigator.clipboard) {
      navigator.clipboard.writeText(url);
      setCopiedLink(true);
      setTimeout(() => setCopiedLink(false), 2500);
    }

    // Pass through navigation contract (TL-08)
    onDispatchIntent?.({
      type: "NAVIGATE_TIMELINE",
      cameraId: selectedCamId,
      timestamp: isoTimestamp,
      zoom: zoom,
      sharedAt: sharedAt,
    });
  };

  const handleToggleTrimMode = () => {
    if (!isTrimMode) {
      const inTime = new Date(currentTime.getTime() - 15000);
      const outTime = new Date(currentTime.getTime() + 45000);
      setTrimRange({ inTime, outTime });
      setIsTrimMode(true);
    } else {
      setIsTrimMode(false);
      setIsLooping(false);
    }
  };

  const handleToggleLoop = () => {
    if (!isLooping) {
      if (trimRange) {
        setCurrentTime(new Date(trimRange.inTime));
        setIsPlaying(true);
        setIsLive(false);
      }
      setIsLooping(true);
    } else {
      setIsLooping(false);
    }
  };

  const activeCam = useMemo(
    () => cameras.find((c) => c.id === selectedCamId),
    [cameras, selectedCamId],
  );

  const activeEvent = useMemo(() => {
    const curMs = currentTime.getTime();
    return displayItems.find((it) => {
      if (selectedCamId && it.stream_id && it.stream_id !== selectedCamId) {
        return false;
      }
      const start = new Date(it.start_time).getTime();
      const end = new Date(it.end_time).getTime();
      const effectiveEnd = Math.max(end, start + 3000);
      const effectiveStart = Math.min(start, effectiveEnd - 3000);
      return curMs >= effectiveStart && curMs <= effectiveEnd;
    });
  }, [displayItems, selectedCamId, currentTime]);

  const {
    isMotionEnabled,
    isMotionActive,
    isRecordingEnabled,
    isRecordingActive,
    isSnapshotEnabled,
  } = useMemo(() => {
    let motionArmed = false;
    let motionAct = false;
    let recRunning = false;
    let hasSnaps: boolean;

    if (isMultiCamera) {
      Object.values(effectiveRecordings).forEach((r) => {
        if (r.motion_armed) motionArmed = true;
        if (r.motion_active) motionAct = true;
        if (r.recording || !!r.mode) recRunning = true;
      });
      hasSnaps = displayItems.some((it) => it.type === "snapshot");
    } else {
      const status = selectedCamId
        ? effectiveRecordings[selectedCamId]
        : undefined;
      if (status) {
        if (status.motion_armed) motionArmed = true;
        if (status.motion_active) motionAct = true;
        if (status.recording || !!status.mode) recRunning = true;
      }
      hasSnaps = displayItems.some(
        (it) => it.type === "snapshot" && it.stream_id === selectedCamId,
      );
    }

    const atMotionEvent = activeEvent?.type === "motion";
    const atRecordingEvent =
      activeEvent?.type === "manual" ||
      activeEvent?.type === "continuous" ||
      activeEvent?.type === "scheduled";
    const atSnapshotEvent =
      activeEvent?.type === "snapshot" ||
      (!isLive && !activeClip && !!activeCam);

    return {
      isMotionEnabled: motionArmed || motionAct || atMotionEvent,
      isMotionActive: motionAct || atMotionEvent,
      isRecordingEnabled: recRunning || atRecordingEvent,
      isRecordingActive: recRunning || atRecordingEvent,
      isSnapshotEnabled: hasSnaps || atSnapshotEvent,
    };
  }, [
    isMultiCamera,
    effectiveRecordings,
    selectedCamId,
    displayItems,
    activeEvent,
    isLive,
    activeClip,
    activeCam,
  ]);

  return (
    <div className="oc-timeline-screen" data-testid="timeline-screen">
      {/* Top Bar: Camera Selector, Filters, Zoom, Date Picker, Deep Link */}
      <div className="oc-timeline-screen__header">
        <div className="oc-timeline-screen__controls-left">
          <label className="oc-timeline-screen__label">CAMERA:</label>
          <select
            className="oc-input oc-timeline-screen__select"
            value={isMultiCamera ? "ALL" : selectedCamId}
            onChange={(e) => {
              if (e.target.value === "ALL") {
                setIsMultiCamera(true);
              } else {
                setIsMultiCamera(false);
                setSelectedCamId(e.target.value);
                onDispatchIntent?.({
                  type: "SELECT_CAMERA",
                  cameraId: e.target.value,
                });
              }
            }}
          >
            <option value="ALL">All Cameras (Multi-Track)</option>
            {cameras.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>

          {/* Event Filter Badges */}
          <div className="oc-timeline-screen__filters">
            {(["motion", "manual", "continuous", "snapshot"] as const).map(
              (f) => (
                <button
                  key={f}
                  type="button"
                  className={`oc-pill ${filters[f] ? "active" : ""}`}
                  onClick={() =>
                    setFilters((prev) => ({ ...prev, [f]: !prev[f] }))
                  }
                  title={`Toggle ${f === "manual" ? "recording" : f} events`}
                >
                  <span
                    className={`oc-dot oc-dot--${f}`}
                    style={{ width: 6, height: 6 }}
                  />
                  <span>{f === "manual" ? "RECORDING" : f.toUpperCase()}</span>
                </button>
              ),
            )}
          </div>

          {/* Active capability status text */}
          {(isMotionEnabled || isRecordingEnabled || isSnapshotEnabled) && (
            <div
              className="oc-timeline-screen__status-badges"
              data-testid="timeline-status-badges"
              style={{
                display: "flex",
                alignItems: "center",
                gap: 5,
                paddingLeft: 8,
                borderLeft: "1px solid var(--oc-border-subtle)",
              }}
            >
              {isMotionEnabled && (
                <span
                  className="oc-badge oc-badge--motion"
                  data-testid="timeline-header-badge-motion"
                  title="Motion detection enabled on this camera"
                >
                  {isMotionActive ? "MOTION ACTIVE" : "MOTION ENABLED"}
                </span>
              )}
              {isRecordingEnabled && (
                <span
                  className="oc-badge oc-badge--rec"
                  data-testid="timeline-header-badge-recording"
                  title="Recording enabled on this camera"
                >
                  <i />
                  {isRecordingActive ? "RECORDING ACTIVE" : "RECORDING ENABLED"}
                </span>
              )}
              {isSnapshotEnabled && (
                <span
                  className="oc-badge oc-badge--snapshot"
                  data-testid="timeline-header-badge-snapshot"
                  title="Snapshots enabled on this camera"
                >
                  SNAPSHOT ENABLED
                </span>
              )}
            </div>
          )}

          {/* Tag Filter Badges (TL-07) */}
          {availableTags.length > 0 && (
            <div
              className="oc-timeline-screen__tag-filters"
              style={{
                display: "flex",
                alignItems: "center",
                gap: 4,
                paddingLeft: 8,
                borderLeft: "1px solid var(--oc-border-subtle)",
              }}
            >
              <span
                className="oc-caps"
                style={{ fontSize: 9, opacity: 0.6, letterSpacing: "0.5px" }}
              >
                TAGS:
              </span>
              {availableTags.map((tag) => {
                const isTagActive = selectedTags.includes(tag);
                return (
                  <button
                    key={tag}
                    type="button"
                    className={`oc-pill ${isTagActive ? "active" : ""}`}
                    style={{ fontSize: 10, padding: "2px 8px" }}
                    onClick={() => {
                      setSelectedTags((prev) =>
                        prev.includes(tag)
                          ? prev.filter((t) => t !== tag)
                          : [...prev, tag],
                      );
                    }}
                    title={`Filter timeline by tag: ${tag}`}
                  >
                    #{tag}
                  </button>
                );
              })}
              {selectedTags.length > 0 && (
                <button
                  type="button"
                  className="oc-btn oc-btn--ghost oc-btn--xs"
                  style={{ fontSize: 9, padding: "1px 5px", height: "auto" }}
                  onClick={() => setSelectedTags([])}
                  title="Clear tag filters"
                >
                  CLEAR
                </button>
              )}
            </div>
          )}
        </div>

        <div className="oc-timeline-screen__controls-right">
          {/* Zoom Selector (TL-01) */}
          <div className="oc-timeline-screen__zoom-group">
            {ZOOM_PRESETS.map((z) => (
              <button
                key={z}
                type="button"
                className={`oc-timeline-screen__zoom-btn ${zoom === z ? "active" : ""}`}
                onClick={() => handleZoomChange(z)}
              >
                {z}
              </button>
            ))}
          </div>

          {/* Date Picker & Direct Timestamp Jump Form (TL-04) */}
          <form
            onSubmit={handleDateJumpSubmit}
            className="oc-timeline-screen__jump-form"
            data-testid="timestamp-jump-form"
          >
            <div style={{ display: "flex", alignItems: "center", gap: 3 }}>
              <input
                type={inputMode === "text" ? "text" : "datetime-local"}
                className="oc-input oc-timeline-screen__jump-input"
                placeholder={
                  inputMode === "text"
                    ? "YYYY-MM-DD HH:mm:ss or ISO"
                    : undefined
                }
                value={dateInputValue}
                onChange={(e) => {
                  setDateInputValue(e.target.value);
                  if (retentionWarning) setRetentionWarning(null);
                }}
                title={
                  inputMode === "text"
                    ? "Enter direct timestamp (YYYY-MM-DD HH:mm:ss, ISO, or epoch)"
                    : "Jump to date and time"
                }
                data-testid="timestamp-jump-input"
              />
              <button
                type="button"
                className="oc-btn oc-btn--xs oc-btn--ghost"
                onClick={() =>
                  setInputMode((m) => (m === "picker" ? "text" : "picker"))
                }
                title={
                  inputMode === "picker"
                    ? "Switch to direct text timestamp input"
                    : "Switch to calendar picker"
                }
                style={{ fontSize: 9, padding: "2px 5px", minWidth: 32 }}
              >
                {inputMode === "picker" ? "TXT" : "CAL"}
              </button>
            </div>
            <button
              type="submit"
              className="oc-btn oc-btn--sm oc-btn--outline"
              disabled={!dateInputValue}
            >
              <Icon name="calendar" size={14} />
              <span>JUMP</span>
            </button>
          </form>

          {/* Share Deep-Link Button */}
          <button
            type="button"
            className="oc-btn oc-btn--sm oc-btn--outline"
            onClick={handleCopyDeepLink}
            title="Copy shareable link for this camera and timestamp"
          >
            <Icon name="share" size={14} />
            <span>{copiedLink ? "COPIED!" : "SHARE"}</span>
          </button>

          {/* Trim / Export Toggle Button */}
          <button
            type="button"
            className={`oc-btn oc-btn--sm ${isTrimMode ? "oc-btn--primary" : "oc-btn--outline"}`}
            onClick={handleToggleTrimMode}
            title="Toggle video clipping and trim tool"
            data-testid="trim-mode-toggle"
          >
            <Icon name="scissors" size={14} />
            <span>{isTrimMode ? "EXIT TRIM" : "TRIM / EXPORT"}</span>
          </button>
        </div>
      </div>

      {/* Main Center Viewport: Video player, Still, or Multi-Camera Grid */}
      <div className="oc-timeline-screen__viewport">
        {isMultiCamera && multiViewMode === "grid" ? (
          <div
            className="oc-timeline-screen__grid"
            data-testid="timeline-multi-grid"
          >
            {cameras
              .filter((c) => c.enabled)
              .map((cam) => {
                const curMs = currentTime.getTime();
                const camClip = displayItems.find(
                  (it) =>
                    it.clip_id &&
                    it.stream_id === cam.id &&
                    curMs >= new Date(it.start_time).getTime() &&
                    curMs <= new Date(it.end_time).getTime(),
                );
                const isSelected = selectedCamId === cam.id;

                return (
                  <div
                    key={cam.id}
                    className={`oc-timeline-screen__grid-tile${isSelected ? " is-active" : ""}`}
                    onClick={() => {
                      if (cam.id) {
                        setSelectedCamId(cam.id);
                        onDispatchIntent?.({
                          type: "SELECT_CAMERA",
                          cameraId: cam.id,
                        });
                      }
                    }}
                    title={`Click to focus on ${cam.name}`}
                  >
                    {camClip ? (
                      <video
                        key={camClip.clip_id}
                        src={clipStreamUrl(camClip.clip_id!)}
                        className="oc-timeline-screen__media"
                        autoPlay={isPlaying}
                        muted
                      />
                    ) : isLive ? (
                      <img
                        src={liveStreamUrl(cam.id || "", { viewer: "wall" })}
                        alt={cam.name}
                        className="oc-timeline-screen__media"
                      />
                    ) : (
                      <div
                        className="oc-tile__dead oc-timeline-screen__media"
                        style={{
                          display: "flex",
                          alignItems: "center",
                          justifyContent: "center",
                          fontSize: 11,
                          color: "var(--oc-label-3)",
                          background: "var(--oc-void)",
                        }}
                      >
                        No footage
                      </div>
                    )}
                    <div className="oc-timeline-screen__grid-footer">
                      <div className="oc-timeline-screen__grid-label">
                        <span
                          className="oc-dot"
                          style={{
                            background: isSelected
                              ? "var(--oc-clear)"
                              : "var(--oc-label)",
                          }}
                        />
                        <span>{cam.name}</span>
                      </div>
                      <button
                        type="button"
                        className="oc-btn oc-btn--ghost oc-btn--xs"
                        onClick={(e) => {
                          e.stopPropagation();
                          if (cam.id) {
                            setSelectedCamId(cam.id);
                            setMultiViewMode("focus");
                            onDispatchIntent?.({
                              type: "SELECT_CAMERA",
                              cameraId: cam.id,
                            });
                          }
                        }}
                        title={`Enlarge ${cam.name}`}
                        aria-label={`Enlarge ${cam.name}`}
                      >
                        <Icon name="fullscreen" size={12} />
                      </button>
                    </div>
                  </div>
                );
              })}
          </div>
        ) : activeClip ? (
          <video
            ref={videoRef}
            key={activeClip.clip_id}
            src={clipStreamUrl(activeClip.clip_id!)}
            className="oc-timeline-screen__media"
            controls={false}
            autoPlay={isPlaying}
            data-testid="timeline-video-player"
            onTimeUpdate={handleVideoTimeUpdate}
            onPlay={() => setIsPlaying(true)}
            onPause={() => setIsPlaying(false)}
            onEnded={handleVideoEnded}
            onLoadedMetadata={handleLoadedMetadata}
          />
        ) : isLive && activeCam ? (
          <img
            src={liveStreamUrl(activeCam.id || "", { viewer: "wall" })}
            alt=""
            className="oc-timeline-screen__media"
            data-testid="timeline-live-player"
          />
        ) : activeCam ? (
          <div
            className="oc-tile__dead"
            data-testid="timeline-no-footage"
            style={{
              display: "flex",
              flexDirection: "column",
              alignItems: "center",
              justifyContent: "center",
              gap: 8,
              height: "100%",
              width: "100%",
              background: "var(--oc-void)",
              color: "var(--oc-label-2)",
            }}
          >
            <Icon name="camera" size={32} />
            <span
              className="oc-caps"
              style={{ fontSize: 13, letterSpacing: "0.08em" }}
            >
              No recorded footage at this time
            </span>
            <span style={{ fontSize: 11, color: "var(--oc-label-3)" }}>
              {currentTime.toLocaleString()}
            </span>
          </div>
        ) : (
          <div className="oc-tile__dead">NO CAMERA SELECTED</div>
        )}

        {/* Out of Retention Warning Overlay (TL-04) */}
        {retentionWarning && (
          <div
            className="oc-tile__dead"
            data-testid="retention-alert-overlay"
            style={{
              position: "absolute",
              inset: 0,
              zIndex: 4,
              background: "rgba(10, 12, 16, 0.92)",
              display: "flex",
              flexDirection: "column",
              alignItems: "center",
              justifyContent: "center",
              gap: 10,
              padding: 24,
              textAlign: "center",
            }}
          >
            <div style={{ color: "var(--oc-caution)" }}>
              <Icon name="alert-triangle" size={28} />
            </div>
            <span
              style={{
                color: "var(--oc-caution)",
                fontWeight: 700,
                fontSize: 13,
                letterSpacing: "1px",
              }}
            >
              OUT OF RETENTION
            </span>
            <span
              style={{
                color: "var(--oc-text-muted)",
                fontSize: 12,
                maxWidth: 460,
                lineHeight: 1.5,
              }}
            >
              {retentionWarning}
            </span>
            <button
              type="button"
              className="oc-btn oc-btn--sm oc-btn--outline"
              style={{ marginTop: 8 }}
              onClick={handleGoLive}
            >
              <Icon name="wall" size={13} />
              <span>Return to Live</span>
            </button>
          </div>
        )}

        {/* Video Overlay Info */}
        <div className="oc-timeline-screen__overlay">
          <div className="oc-timeline-screen__overlay-tag">
            <span
              className="oc-dot"
              style={{
                background: isLive ? "var(--oc-clear)" : "var(--oc-accent)",
              }}
            />
            <span>
              {isMultiCamera && multiViewMode === "grid"
                ? "All Cameras (Multi-Track)"
                : activeCam?.name || "Timeline"}
            </span>
            {isMotionEnabled && (
              <span
                className="oc-badge oc-badge--motion"
                data-testid="timeline-overlay-badge-motion"
                style={{ marginLeft: 6 }}
              >
                {isMotionActive ? "MOTION ACTIVE" : "MOTION ENABLED"}
              </span>
            )}
            {isRecordingEnabled && (
              <span
                className="oc-badge oc-badge--rec"
                data-testid="timeline-overlay-badge-recording"
                style={{ marginLeft: 4 }}
              >
                <i />
                {isRecordingActive ? "RECORDING ACTIVE" : "RECORDING ENABLED"}
              </span>
            )}
            {isSnapshotEnabled && (
              <span
                className="oc-badge oc-badge--snapshot"
                data-testid="timeline-overlay-badge-snapshot"
                style={{ marginLeft: 4 }}
              >
                SNAPSHOT ENABLED
              </span>
            )}
            {loading && (
              <span
                className="oc-caps"
                style={{ opacity: 0.6, fontSize: 10, marginLeft: 6 }}
              >
                · SYNCING
              </span>
            )}
            {activeClip && multiViewMode !== "grid" && (
              <span className="oc-caps" style={{ color: "var(--oc-caution)" }}>
                · PLAYING{" "}
                {(activeClip.type === "manual"
                  ? "RECORDING"
                  : activeClip.type
                ).toUpperCase()}
              </span>
            )}
          </div>

          <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
            {isMultiCamera && (
              <div className="oc-timeline-screen__view-toggle">
                <button
                  type="button"
                  className={`oc-btn oc-btn--xs ${multiViewMode === "grid" ? "oc-btn--primary" : "oc-btn--outline"}`}
                  onClick={() => setMultiViewMode("grid")}
                  title="Show all cameras in synchronized grid"
                >
                  GRID
                </button>
                <button
                  type="button"
                  className={`oc-btn oc-btn--xs ${multiViewMode === "focus" ? "oc-btn--primary" : "oc-btn--outline"}`}
                  onClick={() => setMultiViewMode("focus")}
                  title="Focus on selected camera"
                >
                  FOCUS
                </button>
              </div>
            )}
            <div className="oc-timeline-screen__overlay-time">
              {currentTime.toLocaleTimeString([], {
                hour: "2-digit",
                minute: "2-digit",
                second: "2-digit",
              })}
            </div>
          </div>
        </div>
      </div>

      {/* Bottom Dock: Track & Playback Controls */}
      <div className="oc-timeline-screen__dock">
        {isTrimMode && trimRange && (
          <TrimBar
            trimRange={trimRange}
            onChangeTrimRange={setTrimRange}
            currentTime={currentTime}
            isLooping={isLooping}
            onToggleLoop={handleToggleLoop}
            onExport={() => setIsExportModalOpen(true)}
            onClose={() => {
              setIsTrimMode(false);
              setIsLooping(false);
            }}
          />
        )}

        <TimelineTrack
          items={displayItems}
          cameras={cameras}
          selectedCameraId={selectedCamId}
          windowStart={windowStart}
          windowEnd={windowEnd}
          currentTime={currentTime}
          onSeekTime={handleSeek}
          onSelectCamera={(id) => {
            setSelectedCamId(id);
            onDispatchIntent?.({ type: "SELECT_CAMERA", cameraId: id });
          }}
          onHoverItem={(item, x, y) => {
            if (item) {
              setHoveredItem({ item, x, y });
            } else {
              setHoveredItem(null);
            }
          }}
          isMultiCamera={isMultiCamera}
          trimRange={isTrimMode ? trimRange : null}
          onChangeTrimRange={setTrimRange}
          recordings={effectiveRecordings}
        />

        <TimelineControls
          isPlaying={isPlaying}
          onTogglePlay={handleTogglePlay}
          onPrevEvent={handlePrevEvent}
          onNextEvent={handleNextEvent}
          onStepFrame={handleStepFrame}
          playbackRate={playbackRate}
          onChangeRate={setPlaybackRate}
          currentTime={currentTime}
          isLive={isLive}
          onGoLive={handleGoLive}
          hasMedia={!!activeClip}
          isMotionEnabled={isMotionEnabled}
          isRecordingEnabled={isRecordingEnabled}
          isSnapshotEnabled={isSnapshotEnabled}
        />
      </div>

      {/* Floating Hover Preview Tooltip */}
      {hoveredItem && (
        <TimelineTooltip
          item={hoveredItem.item}
          x={hoveredItem.x}
          y={hoveredItem.y}
        />
      )}

      {/* Export Dialog Modal */}
      {isExportModalOpen && trimRange && (
        <ExportModal
          streamId={selectedCamId}
          cameraName={activeCam?.name || selectedCamId}
          startTime={trimRange.inTime}
          endTime={trimRange.outTime}
          clipId={activeClip?.clip_id}
          onClose={() => setIsExportModalOpen(false)}
        />
      )}
    </div>
  );
};
