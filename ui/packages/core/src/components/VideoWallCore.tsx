import React, {
  useState,
  useEffect,
  useMemo,
  useRef,
  useCallback,
} from "react";
import type { StreamConfig, RestreamStatus } from "../types/stream";
import type {
  ActiveViewType,
  GridLayoutType,
  NavigationIntent,
  NavigationIntentAdapter,
  PerformanceProfile,
} from "../types/navigation";
import { EmbeddedNavigationAdapter } from "../adapters/navigation";
import { StreamManager } from "./StreamManager";
import { ActiveClientsViewer } from "./ActiveClientsViewer";
import { MotionSettingsModal } from "./MotionSettingsModal";
import { TimelineScreen } from "./timeline/TimelineScreen";
import { VideoTilePlayer } from "./VideoTilePlayer";
import { AddEditStreamModal } from "./AddEditStreamModal";
import { Icon } from "./Icon";
import { useCerberus } from "../api/useCerberus";
import {
  snapshotUrl,
  liveStreamUrl,
  getMotionConfig,
  updateStream,
} from "../api/client";
import type {
  RecordingStatus,
  IngestStatus,
  RecordingMode,
} from "../api/client";

export interface VideoWallCoreProps {
  /** Supply cameras to drive the wall externally; omit to read cerberus-server. */
  cameras?: StreamConfig[];
  restreams?: Record<string, RestreamStatus>;
  recordings?: Record<string, RecordingStatus>;
  ingest?: Record<string, IngestStatus>;
  apiEndpoint?: string;
  activeView?: ActiveViewType;
  selectedCameraId?: string | null;
  layout?: GridLayoutType;
  performanceProfile?: PerformanceProfile;
  navigationAdapter?: NavigationIntentAdapter;
  onNavigateIntent?: (intent: NavigationIntent) => void;
  onAddStream?: (cfg: Partial<StreamConfig>) => Promise<void> | void;
  authToken?: string;
  onAuthError?: () => void;
  className?: string;
}

export interface WallPreset {
  id: string;
  label: string;
  layout?: GridLayoutType;
  tag?: string;
  fitMode?: "contain" | "cover";
  isCustom?: boolean;
}

type TileStatus = "live" | "no-signal" | "unauthorised" | "disabled";

interface Tile {
  id: string;
  name: string;
  status: TileStatus;
  dot: string;
  transport: string;
  latency: string;
  latencyColor: string;
  recording: RecordingStatus | null;
  live: IngestStatus | null;
  playable: boolean;
  dead: boolean;
  deadMsg: string;
  detail: string;
  tags: string[];
  camera: StreamConfig;
  restream: RestreamStatus | null;
}

const isUnauthorised = (err?: string) =>
  !!err && /401|unauthor|credential|forbidden/i.test(err);

function toTile(
  camera: StreamConfig,
  restream: RestreamStatus | null,
  recording: RecordingStatus | null,
  live: IngestStatus | null,
): Tile {
  const id = camera.id || camera.name;

  // The ingest supervisor is the authority on whether a camera is reachable;
  // the restream hub only knows about what it is redistributing.
  let status: TileStatus = "live";
  if (!camera.enabled) status = "disabled";
  else if (live) {
    if (live.state === "unauthorized") status = "unauthorised";
    else if (live.state !== "connected") status = "no-signal";
  } else if (restream && !restream.upstream_active) {
    status = isUnauthorised(restream.upstream_error)
      ? "unauthorised"
      : "no-signal";
  }

  const dead = status !== "live";

  // Say what is actually being delivered rather than an aspirational label.
  // Intra-coded MJPEG and transcoded RTSP feeds play live; any unconnected feed
  // is represented by its newest still.
  const playable =
    !dead &&
    (camera.protocol === "MJPEG" || camera.protocol === "RTSP") &&
    (!!live?.has_frame || live?.state === "connected");
  const transport = dead
    ? "—"
    : playable
      ? camera.protocol === "RTSP"
        ? "RTSP"
        : "MJPEG"
      : String(camera.protocol);
  const latency = dead ? "—" : playable ? "live" : "still";

  const dot =
    status === "live"
      ? "var(--oc-clear)"
      : status === "disabled"
        ? "var(--oc-label-3)"
        : "var(--oc-target)";

  return {
    id,
    name: camera.name,
    status,
    dot,
    transport,
    latency,
    latencyColor: dead
      ? "var(--oc-label-3)"
      : playable
        ? "var(--oc-clear)"
        : "var(--oc-caution)",
    recording,
    dead,
    deadMsg:
      status === "no-signal"
        ? "NO SIGNAL"
        : status === "unauthorised"
          ? "UNAUTHORISED"
          : status === "disabled"
            ? "DISABLED"
            : "",
    detail:
      status === "no-signal"
        ? restream?.upstream_error || "Upstream unreachable"
        : status === "unauthorised"
          ? "Check credentials"
          : status === "disabled"
            ? "Not in rotation"
            : "",
    tags: camera.tags || [],
    camera,
    restream,
    live,
    playable,
  };
}

const COLS_BY_LAYOUT: Record<GridLayoutType, number> = {
  "grid-1x1": 1,
  "grid-2x2": 2,
  "grid-3x3": 3,
  "grid-4x4": 4,
};
const LAYOUT_BY_COLS: Record<number, GridLayoutType> = {
  1: "grid-1x1",
  2: "grid-2x2",
  3: "grid-3x3",
  4: "grid-4x4",
};

const pad = (n: number) => String(n).padStart(2, "0");

export const VideoWallCore: React.FC<VideoWallCoreProps> = ({
  cameras,
  restreams: restreamsProp,
  recordings: recordingsProp,
  ingest: ingestProp,
  activeView: propActiveView,
  selectedCameraId: propSelectedCameraId,
  layout: propLayout,
  performanceProfile = "wall",
  navigationAdapter: providedAdapter,
  onNavigateIntent,
  onAddStream,
  className = "",
}) => {
  // Controlled when cameras are supplied; otherwise this component owns the
  // connection to cerberus-server.
  const controlled = cameras !== undefined;
  const live = useCerberus(5000, !controlled);

  const roster = cameras ?? live.streams;
  const restreams = restreamsProp ?? live.restreams;
  const recordings = recordingsProp ?? live.recordings;
  const ingest = ingestProp ?? live.ingest;

  const adapter = useMemo(
    () =>
      providedAdapter ||
      new EmbeddedNavigationAdapter(
        { onIntent: onNavigateIntent },
        {
          activeView: propActiveView || "wall",
          layout: propLayout || "grid-2x2",
        },
      ),
    [providedAdapter, onNavigateIntent, propActiveView, propLayout],
  );

  const [internalView, setInternalView] = useState<ActiveViewType>(
    adapter.getCurrentState?.()?.activeView || "wall",
  );
  const [internalSelectedCameraId, setInternalSelectedCameraId] = useState<
    string | null
  >(adapter.getCurrentState?.()?.selectedCameraId ?? null);
  const [internalLayout, setInternalLayout] = useState<GridLayoutType>(
    adapter.getCurrentState?.()?.layout || "grid-2x2",
  );

  const currentView =
    propActiveView !== undefined ? propActiveView : internalView;
  const selectedCameraId =
    propSelectedCameraId !== undefined
      ? propSelectedCameraId
      : internalSelectedCameraId;
  const layout = propLayout !== undefined ? propLayout : internalLayout;

  const [preset, setPreset] = useState("full");
  const [tag, setTag] = useState("all");
  const [now, setNow] = useState(() => new Date());
  const [busy, setBusy] = useState<string | null>(null);
  const [showAddCameraModal, setShowAddCameraModal] = useState(false);
  const [snapshotSuccessMap, setSnapshotSuccessMap] = useState<
    Record<string, boolean>
  >({});
  const snapshotTimeoutsRef = useRef<
    Record<string, ReturnType<typeof setTimeout>>
  >({});

  const [editingSource, setEditingSource] = useState(false);
  const [sourceDraft, setSourceDraft] = useState("");
  const [isSavingSource, setIsSavingSource] = useState(false);
  const [sourceError, setSourceError] = useState<string | null>(null);

  const [editingTags, setEditingTags] = useState(false);
  const [tagsDraft, setTagsDraft] = useState("");
  const [isSavingTags, setIsSavingTags] = useState(false);
  const [tagsError, setTagsError] = useState<string | null>(null);

  const [localOverrides, setLocalOverrides] = useState<
    Record<string, { url?: string; tags?: string[] }>
  >({});

  useEffect(() => {
    const timeouts = snapshotTimeoutsRef.current;
    return () => {
      Object.values(timeouts).forEach((t) => clearTimeout(t));
    };
  }, []);

  useEffect(() => {
    const t = window.setInterval(() => setNow(new Date()), 1000);
    return () => window.clearInterval(t);
  }, []);

  useEffect(() => {
    const unsubscribe = adapter.subscribe((intent: NavigationIntent) => {
      onNavigateIntent?.(intent);
      switch (intent.type) {
        case "SELECT_CAMERA":
          setInternalSelectedCameraId(intent.cameraId);
          setInternalView("camera_detail");
          break;
        case "CHANGE_LAYOUT":
          setInternalLayout(intent.layout);
          break;
        case "NAVIGATE_WALL":
          setInternalView("wall");
          setInternalSelectedCameraId(null);
          break;
        case "NAVIGATE_STREAMS":
          setInternalView("streams");
          break;
        case "NAVIGATE_CLIENTS":
          setInternalView("clients");
          break;
        case "NAVIGATE_SETTINGS":
          setInternalView("settings");
          break;
        case "NAVIGATE_TIMELINE":
          setInternalView("timeline");
          if (intent.cameraId) {
            setInternalSelectedCameraId(intent.cameraId);
          }
          break;
      }
    });
    return unsubscribe;
  }, [adapter, onNavigateIntent]);

  const isFocusedMotionActive = !!(
    (selectedCameraId && recordings[selectedCameraId]?.motion_armed) ||
    (selectedCameraId && recordings[selectedCameraId]?.motion_active)
  );
  const isFocusedRecordingActive = !!(
    selectedCameraId && recordings[selectedCameraId]?.recording
  );
  const focusedActiveExclusiveMode: RecordingMode | null = isFocusedMotionActive
    ? "motion"
    : isFocusedRecordingActive
      ? (selectedCameraId &&
          (recordings[selectedCameraId]?.mode as RecordingMode)) ||
        "manual"
      : null;

  const selectCamera = (cameraId: string) => {
    if (focusedActiveExclusiveMode && currentView === "camera_detail") return;
    adapter.dispatch({ type: "SELECT_CAMERA", cameraId });
  };
  const clearFocus = () => {
    if (focusedActiveExclusiveMode) return;
    adapter.dispatch({ type: "NAVIGATE_WALL" });
  };
  const setCols = (n: number) =>
    adapter.dispatch({ type: "CHANGE_LAYOUT", layout: LAYOUT_BY_COLS[n] });

  const visible = roster;

  const allTags = useMemo(() => {
    const set = new Set<string>();
    visible.forEach((c) => (c.tags || []).forEach((t) => set.add(t)));
    return Array.from(set).sort();
  }, [visible]);

  // Persistent Presets (VW-03, VW-10)
  const [customPresets, setCustomPresets] = useState<WallPreset[]>(() => {
    try {
      const saved = localStorage.getItem("cerberus_wall_presets");
      if (saved) return JSON.parse(saved);
    } catch {
      // ignore
    }
    return [];
  });
  const [isSavingPreset, setIsSavingPreset] = useState(false);
  const [newPresetName, setNewPresetName] = useState("");

  const saveCustomPreset = (name: string) => {
    const trimmed = name.trim();
    if (!trimmed) return;
    const newP: WallPreset = {
      id: `custom-${Date.now()}`,
      label: trimmed,
      layout,
      tag,
      fitMode: globalFitMode,
      isCustom: true,
    };
    const updated = [...customPresets, newP];
    setCustomPresets(updated);
    try {
      localStorage.setItem("cerberus_wall_presets", JSON.stringify(updated));
    } catch {
      // ignore
    }
    setPreset(newP.id);
    setIsSavingPreset(false);
    setNewPresetName("");
  };

  const deleteCustomPreset = (id: string, e: React.MouseEvent) => {
    e.stopPropagation();
    const updated = customPresets.filter((p) => p.id !== id);
    setCustomPresets(updated);
    try {
      localStorage.setItem("cerberus_wall_presets", JSON.stringify(updated));
    } catch {
      // ignore
    }
    if (preset === id) {
      setPreset("full");
      setTag("all");
    }
  };

  const presets: WallPreset[] = useMemo(() => {
    const opts: WallPreset[] = [{ id: "full", label: "Full site", tag: "all" }];
    ["perimeter", "docks", "internal"].forEach((t) => {
      if (allTags.includes(t)) {
        opts.push({ id: t, label: t[0].toUpperCase() + t.slice(1), tag: t });
      }
    });
    return [...opts, ...customPresets];
  }, [allTags, customPresets]);

  const handlePresetSelect = (p: WallPreset) => {
    setPreset(p.id);
    if (p.layout) {
      adapter.dispatch({ type: "CHANGE_LAYOUT", layout: p.layout });
    }
    if (p.tag) {
      setTag(p.tag);
    } else if (p.id === "full") {
      setTag("all");
    } else if (allTags.includes(p.id)) {
      setTag(p.id);
    }
    if (p.fitMode) {
      setGlobalFitMode(p.fitMode);
    }
  };

  // Audio mute per tile (VW-11)
  const [tileMutedMap, setTileMutedMap] = useState<Record<string, boolean>>({});
  const isTileMuted = (id: string) => tileMutedMap[id] ?? true;
  const toggleTileMute = (id: string) => {
    setTileMutedMap((prev) => ({ ...prev, [id]: !isTileMuted(id) }));
  };

  // Aspect ratio Fit / Fill framing (VW-08)
  const [globalFitMode, setGlobalFitMode] = useState<"contain" | "cover">(
    "cover",
  );
  const [tileFitMap, setTileFitMap] = useState<
    Record<string, "contain" | "cover">
  >({});
  const getTileFitMode = (id: string) => tileFitMap[id] ?? globalFitMode;
  const toggleTileFit = (id: string) => {
    setTileFitMap((prev) => ({
      ...prev,
      [id]: getTileFitMode(id) === "cover" ? "contain" : "cover",
    }));
  };
  const toggleGlobalFit = () => {
    const next = globalFitMode === "cover" ? "contain" : "cover";
    setGlobalFitMode(next);
    setTileFitMap({});
  };

  // Container-scoped Keyboard Shortcuts & Fullscreen (EMB-04, VW-13)
  const wallContainerRef = useRef<HTMLDivElement | null>(null);
  const [isFullscreen, setIsFullscreen] = useState(false);

  useEffect(() => {
    const onFs = () => setIsFullscreen(!!document.fullscreenElement);
    document.addEventListener("fullscreenchange", onFs);
    return () => document.removeEventListener("fullscreenchange", onFs);
  }, []);

  const toggleFullscreen = useCallback(() => {
    if (!document.fullscreenElement) {
      wallContainerRef.current?.requestFullscreen?.().catch(() => {});
    } else {
      document.exitFullscreen?.().catch(() => {});
    }
  }, []);

  const handleContainerKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (
      e.target instanceof HTMLInputElement ||
      e.target instanceof HTMLTextAreaElement ||
      e.target instanceof HTMLSelectElement
    ) {
      return;
    }

    if (focusedActiveExclusiveMode && currentView === "camera_detail") {
      if (e.key === "Escape" || ["1", "2", "3", "4"].includes(e.key)) {
        e.preventDefault();
        return;
      }
    }

    if (e.key === "1") {
      setCols(1);
      e.preventDefault();
    } else if (e.key === "2") {
      setCols(2);
      e.preventDefault();
    } else if (e.key === "3" && performanceProfile !== "embedded") {
      setCols(3);
      e.preventDefault();
    } else if (e.key === "4" && performanceProfile !== "embedded") {
      setCols(4);
      e.preventDefault();
    } else if (e.key === "f" || e.key === "F") {
      toggleFullscreen();
      e.preventDefault();
    } else if (e.key === "m" || e.key === "M") {
      if (selectedCameraId) {
        toggleTileMute(selectedCameraId);
      } else if (tiles.length > 0) {
        toggleTileMute(tiles[0].id);
      }
      e.preventDefault();
    } else if (e.key === "Escape") {
      if (currentView === "camera_detail") {
        clearFocus();
        e.preventDefault();
      }
    }
  };

  // Configurable decay hold time (default 3.5s) after motion ceases (MD-02)
  const [motionDecayHoldMs] = useState<number>(3500);
  const [motionCooldownMap, setMotionCooldownMap] = useState<
    Record<string, number>
  >({});
  const [motionHoldMap, setMotionHoldMap] = useState<Record<string, number>>(
    {},
  );
  const [motionModalStream, setMotionModalStream] =
    useState<StreamConfig | null>(null);

  // MD-02: Fetch per-camera motion cooldown
  useEffect(() => {
    roster.forEach((stream) => {
      if (!stream.id) return;
      getMotionConfig(stream.id)
        .then((cfg) => {
          if (cfg && cfg.cooldown > 0) {
            const ms = Math.round(cfg.cooldown / 1_000_000);
            setMotionCooldownMap((prev) => ({ ...prev, [stream.id!]: ms }));
          }
        })
        .catch(() => {});
    });
  }, [roster]);

  const refreshMotionCooldown = useCallback((streamId: string) => {
    getMotionConfig(streamId)
      .then((cfg) => {
        if (cfg && cfg.cooldown > 0) {
          const ms = Math.round(cfg.cooldown / 1_000_000);
          setMotionCooldownMap((prev) => ({ ...prev, [streamId]: ms }));
        }
      })
      .catch(() => {});
  }, []);

  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setMotionHoldMap((prev) => {
      let changed = false;
      const updated = { ...prev };
      const curr = Date.now();
      Object.values(ingest).forEach((st) => {
        if (st?.motion_active) {
          const hold = motionCooldownMap[st.stream_id] ?? motionDecayHoldMs;
          updated[st.stream_id] = curr + hold;
          changed = true;
        }
      });
      Object.values(recordings).forEach((rec) => {
        if (rec?.motion_active) {
          const hold = motionCooldownMap[rec.stream_id] ?? motionDecayHoldMs;
          updated[rec.stream_id] = curr + hold;
          changed = true;
        }
      });
      return changed ? updated : prev;
    });
  }, [ingest, recordings, motionDecayHoldMs, motionCooldownMap]);

  useEffect(() => {
    const interval = setInterval(() => {
      const now = Date.now();
      let changed = false;
      const next: Record<string, number> = {};
      for (const [id, exp] of Object.entries(motionHoldMap)) {
        if (exp > now) {
          next[id] = exp;
        } else {
          changed = true;
        }
      }
      if (changed) {
        setMotionHoldMap(next);
      }
    }, 500);
    return () => clearInterval(interval);
  }, [motionHoldMap]);

  const asTile = (c: StreamConfig) =>
    toTile(
      c,
      restreams[c.id ?? ""] ?? null,
      recordings[c.id ?? ""] ?? null,
      ingest[c.id ?? ""] ?? null,
    );

  const tiles = useMemo(() => {
    let list = visible;
    if (preset !== "full")
      list = list.filter((c) => (c.tags || []).includes(preset));
    if (tag !== "all") list = list.filter((c) => (c.tags || []).includes(tag));
    return list.map(asTile);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [visible, preset, tag, restreams, recordings, ingest]);

  const maxCols = 4;
  const cols = Math.min(COLS_BY_LAYOUT[layout], maxCols);

  const health = useMemo(() => {
    const all = visible.map(asTile);
    const connected = all.filter((t) => !t.dead).length;
    return [
      {
        value: `${connected}/${all.length}`,
        label: "Connected",
        color: "var(--oc-clear)",
      },
      {
        value: all.filter((t) => t.recording?.recording).length,
        label: "Recording",
        color: "var(--oc-target)",
      },
      {
        value: all.reduce(
          (n, t) => n + (t.restream?.active_clients?.length ?? 0),
          0,
        ),
        label: "Peers",
        color: "var(--oc-caution)",
      },
      {
        value: all.filter((t) => t.dead && t.status !== "disabled").length,
        label: "Faults",
        color: "var(--oc-target)",
      },
    ];
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [visible, restreams, recordings, ingest]);

  const focused = useMemo(
    () => tiles.find((t) => t.id === selectedCameraId) || null,
    [tiles, selectedCameraId],
  );

  const focusedSource =
    (focused && localOverrides[focused.id]?.url) ?? focused?.camera.url ?? "";
  const focusedTags =
    (focused && localOverrides[focused.id]?.tags) ?? focused?.tags ?? [];

  useEffect(() => {
    setEditingSource(false);
    setEditingTags(false);
    setSourceError(null);
    setTagsError(null);
  }, [selectedCameraId]);

  const activeMotionArmed = !!(
    focused?.recording?.motion_armed ||
    focused?.recording?.motion_active ||
    (selectedCameraId && recordings[selectedCameraId]?.motion_armed) ||
    (selectedCameraId && recordings[selectedCameraId]?.motion_active) ||
    focusedActiveExclusiveMode === "motion"
  );
  const activeRecordingRunning = !!(
    focused?.recording?.recording ||
    (selectedCameraId && recordings[selectedCameraId]?.recording) ||
    focusedActiveExclusiveMode
  );
  const activeExclusiveSession: RecordingMode | null = activeMotionArmed
    ? "motion"
    : activeRecordingRunning
      ? (((focused?.recording?.mode as RecordingMode) ||
          (selectedCameraId &&
            (recordings[selectedCameraId]?.mode as RecordingMode)) ||
          focusedActiveExclusiveMode ||
          "manual") as RecordingMode)
      : null;

  const getExclusiveSessionLabel = (session: RecordingMode | null): string => {
    switch (session) {
      case "motion":
        return "Motion";
      case "continuous":
        return "Continuous Recording";
      case "scheduled":
        return "Scheduled Recording";
      case "manual":
      default:
        return "Recording";
    }
  };

  const ts = `${pad(now.getHours())}:${pad(now.getMinutes())}:${pad(now.getSeconds())}`;

  const run = async (key: string, fn: () => Promise<unknown>) => {
    setBusy(key);
    try {
      await fn();
    } catch {
      // useCerberus already surfaces the message; the tile just stops spinning.
    } finally {
      setBusy(null);
    }
  };

  const toggleRecording = (tile: Tile) => {
    const on = tile.recording?.recording;
    return run(`rec-${tile.id}`, () =>
      live.setRecording(
        tile.id,
        on ? (tile.recording!.mode ?? "manual") : "manual",
        on ? "stop" : "start",
      ),
    );
  };

  const handleTakeSnapshot = (id: string) => {
    return run(`snap-${id}`, async () => {
      await live.takeSnapshot(id);
      setSnapshotSuccessMap((prev) => ({ ...prev, [id]: true }));
      if (snapshotTimeoutsRef.current[id]) {
        clearTimeout(snapshotTimeoutsRef.current[id]);
      }
      snapshotTimeoutsRef.current[id] = setTimeout(() => {
        setSnapshotSuccessMap((prev) => {
          if (!prev[id]) return prev;
          const next = { ...prev };
          delete next[id];
          return next;
        });
        delete snapshotTimeoutsRef.current[id];
      }, 1600);
    });
  };

  const handleSaveSource = async () => {
    if (!focused) return;
    const trimmed = sourceDraft.trim();
    if (!trimmed) {
      setSourceError("Source URL cannot be empty");
      return;
    }
    setIsSavingSource(true);
    setSourceError(null);
    try {
      setLocalOverrides((prev) => ({
        ...prev,
        [focused.id]: { ...prev[focused.id], url: trimmed },
      }));
      const updatedConfig: Partial<StreamConfig> = {
        ...focused.camera,
        url: trimmed,
      };
      if (live.editStream) {
        await live.editStream(focused.id, updatedConfig);
      } else {
        await updateStream(focused.id, updatedConfig);
        await live.refresh();
      }
      setEditingSource(false);
    } catch (err) {
      setSourceError(err instanceof Error ? err.message : String(err));
    } finally {
      setIsSavingSource(false);
    }
  };

  const handleSaveTags = async () => {
    if (!focused) return;
    const parsed = tagsDraft
      .split(",")
      .map((t) => t.trim())
      .filter(Boolean);
    setIsSavingTags(true);
    setTagsError(null);
    try {
      setLocalOverrides((prev) => ({
        ...prev,
        [focused.id]: { ...prev[focused.id], tags: parsed },
      }));
      const updatedConfig: Partial<StreamConfig> = {
        ...focused.camera,
        tags: parsed,
      };
      if (live.editStream) {
        await live.editStream(focused.id, updatedConfig);
      } else {
        await updateStream(focused.id, updatedConfig);
        await live.refresh();
      }
      setEditingTags(false);
    } catch (err) {
      setTagsError(err instanceof Error ? err.message : String(err));
    } finally {
      setIsSavingTags(false);
    }
  };

  const handleRemoveTag = async (tagToRemove: string) => {
    if (!focused) return;
    const newTags = focusedTags.filter((t) => t !== tagToRemove);
    setLocalOverrides((prev) => ({
      ...prev,
      [focused.id]: { ...prev[focused.id], tags: newTags },
    }));
    try {
      const updatedConfig: Partial<StreamConfig> = {
        ...focused.camera,
        tags: newTags,
      };
      if (live.editStream) {
        await live.editStream(focused.id, updatedConfig);
      } else {
        await updateStream(focused.id, updatedConfig);
        await live.refresh();
      }
    } catch (err) {
      setTagsError(err instanceof Error ? err.message : String(err));
    }
  };

  /* ---------------- tile ---------------- */
  const renderTile = (
    tile: Tile,
    opts: { compact?: boolean; useSnapshot?: boolean; disabled?: boolean } = {},
  ) => {
    const isMotionActive = !!(
      tile.live?.motion_active || tile.recording?.motion_active
    );
    const isMotionHolding = (motionHoldMap[tile.id] ?? 0) > now.getTime();
    const showMotion = isMotionActive || isMotionHolding;
    const isSnapshotSuccess = !!snapshotSuccessMap[tile.id];
    const isHitDisabled = !!opts.disabled;

    return (
      <div
        key={tile.id}
        className={`oc-tile${tile.dead ? " oc-tile--dead" : ""}${opts.compact ? " oc-tile--compact" : ""}${showMotion ? " oc-tile--motion-active" : ""}${isSnapshotSuccess ? " oc-tile--snapshot-active" : ""}`}
        data-testid={`camera-tile-${tile.id}`}
      >
        <button
          type="button"
          className="oc-tile__hit"
          onClick={() => {
            if (!isHitDisabled) selectCamera(tile.id);
          }}
          disabled={isHitDisabled}
          aria-label={`Open ${tile.name}`}
        >
          {showMotion && <span className="oc-tile__motion-ring" />}
          {isSnapshotSuccess && (
            <>
              <span className="oc-tile__snapshot-flash" />
              <span className="oc-tile__snapshot-reticle" />
              <div className="oc-tile__snapshot-badge">
                <Icon name="check" size={14} />
                <span>SNAPSHOT CAPTURED</span>
              </div>
            </>
          )}
          <VideoTilePlayer
            streamId={tile.id}
            name={tile.name}
            liveUrl={liveStreamUrl(tile.id, { viewer: "wall" })}
            snapshotUrl={snapshotUrl(tile.id, live.snapshotEpoch, true)}
            playable={tile.playable && !opts.useSnapshot}
            dead={tile.dead}
            deadMsg={tile.deadMsg}
            detail={tile.detail}
            dot={tile.dot}
            fitMode={opts.compact ? "cover" : getTileFitMode(tile.id)}
            muted={isTileMuted(tile.id)}
            onToggleMute={() => toggleTileMute(tile.id)}
            onToggleFit={() => toggleTileFit(tile.id)}
            compact={opts.compact}
            lastFrameAt={live.ingest[tile.id]?.last_packet}
          />
        </button>

        <div className="oc-tile__top">
          <div
            style={{
              display: "flex",
              alignItems: "center",
              gap: 7,
              minWidth: 0,
            }}
          >
            <span
              className="oc-dot"
              style={{ width: 8, height: 8, background: tile.dot }}
            />
            <span className="oc-tile__name">{tile.name}</span>
          </div>
          {!opts.compact && (
            <span className="oc-tile__lat" style={{ color: "#fff" }}>
              {tile.transport} · {tile.latency}
            </span>
          )}
        </div>

        {!opts.compact && (
          <div className="oc-tile__bottom">
            <div
              style={{
                display: "flex",
                alignItems: "center",
                gap: 6,
                flexWrap: "wrap",
              }}
            >
              {tile.recording?.recording && (
                <span
                  className="oc-badge oc-badge--rec oc-badge--rec-dot"
                  title={`Recording active: ${(tile.recording.mode ?? "manual").toUpperCase()}`}
                  aria-label={`Recording active: ${(tile.recording.mode ?? "manual").toUpperCase()}`}
                >
                  <i />
                </span>
              )}
              {showMotion && (
                <span className="oc-badge oc-badge--motion">
                  <i />
                  MOTION
                </span>
              )}
              {!!tile.restream?.active_clients?.length && (
                <span
                  className="oc-badge oc-badge--peers"
                  style={{ color: "#fff" }}
                >
                  {tile.restream.active_clients.length} PEER
                  {tile.restream.active_clients.length > 1 ? "S" : ""}
                </span>
              )}
              <span className="oc-tile__ts" style={{ color: "#fff" }}>
                {ts}
              </span>
            </div>
            <div className="oc-tile__ctl">
              <button
                type="button"
                className={`oc-tile__ctl-btn${!isTileMuted(tile.id) ? " is-on" : ""}`}
                title={
                  isTileMuted(tile.id) ? "Unmute audio (M)" : "Mute audio (M)"
                }
                aria-label={
                  isTileMuted(tile.id)
                    ? `Unmute audio for ${tile.name}`
                    : `Mute audio for ${tile.name}`
                }
                onClick={(e) => {
                  e.stopPropagation();
                  toggleTileMute(tile.id);
                }}
              >
                <Icon
                  name={isTileMuted(tile.id) ? "volume-x" : "volume-2"}
                  size={14}
                />
              </button>
              <button
                type="button"
                className="oc-tile__ctl-btn"
                title={
                  getTileFitMode(tile.id) === "contain"
                    ? "Framing: Contain (Fit)"
                    : "Framing: Cover (Fill)"
                }
                aria-label={`Toggle framing mode for ${tile.name}`}
                onClick={(e) => {
                  e.stopPropagation();
                  toggleTileFit(tile.id);
                }}
              >
                <span
                  style={{
                    fontSize: 9,
                    fontWeight: 700,
                    fontFamily: "var(--oc-font-mono)",
                  }}
                >
                  {getTileFitMode(tile.id) === "contain" ? "FIT" : "FILL"}
                </span>
              </button>
              <button
                type="button"
                className="oc-tile__ctl-btn"
                title="Event Timeline"
                aria-label={`Event Timeline for ${tile.name}`}
                onClick={() =>
                  adapter.dispatch({
                    type: "NAVIGATE_TIMELINE",
                    cameraId: tile.id,
                  })
                }
              >
                <Icon name="timeline" size={14} />
              </button>
              <button
                type="button"
                className={`oc-tile__ctl-btn${isSnapshotSuccess ? " is-success" : ""}`}
                title={
                  tile.dead
                    ? "Camera has no signal"
                    : isSnapshotSuccess
                      ? "Snapshot captured!"
                      : "Take snapshot"
                }
                aria-label={`Take snapshot of ${tile.name}`}
                disabled={
                  tile.dead ||
                  busy === `snap-${tile.id}` ||
                  (controlled && recordingsProp === undefined)
                }
                onClick={() => handleTakeSnapshot(tile.id)}
              >
                <Icon name={isSnapshotSuccess ? "check" : "camera"} size={14} />
              </button>
              <button
                type="button"
                className={`oc-tile__ctl-btn${tile.recording?.recording ? " is-on" : ""}`}
                title={
                  tile.dead
                    ? "Camera has no signal"
                    : tile.recording?.recording
                      ? "RECORDING"
                      : "RECORD"
                }
                aria-label={
                  tile.recording?.recording
                    ? `RECORDING ${tile.name}`
                    : `RECORD ${tile.name}`
                }
                disabled={tile.dead || busy === `rec-${tile.id}` || controlled}
                onClick={() => toggleRecording(tile)}
              >
                <Icon name="record" size={14} />
              </button>
              <button
                type="button"
                className="oc-tile__ctl-btn"
                title="Expand"
                aria-label={`Expand ${tile.name}`}
                onClick={() => selectCamera(tile.id)}
              >
                <Icon name="fullscreen" size={14} />
              </button>
            </div>
          </div>
        )}
      </div>
    );
  };

  /* ---------------- views ---------------- */
  if (currentView === "streams") {
    return (
      <div className={className}>
        <StreamManager data={live} />
      </div>
    );
  }

  if (currentView === "clients") {
    return (
      <div className={className}>
        <ActiveClientsViewer data={live} />
      </div>
    );
  }

  if (currentView === "timeline") {
    return (
      <div className={className}>
        <TimelineScreen
          cameras={live.streams}
          selectedCameraId={selectedCameraId}
          onDispatchIntent={(intent) => adapter.dispatch(intent)}
          recordings={live.recordings}
        />
      </div>
    );
  }

  if (currentView === "camera_detail" && focused) {
    const focusedMotionActive = !!(
      focused.live?.motion_active || focused.recording?.motion_active
    );
    const focusedMotionHolding =
      (motionHoldMap[focused.id] ?? 0) > now.getTime();
    const focusedShowMotion = focusedMotionActive || focusedMotionHolding;

    return (
      <div
        ref={wallContainerRef}
        tabIndex={0}
        role="region"
        aria-label="Video Wall"
        onKeyDown={handleContainerKeyDown}
        className={className}
        style={{ outline: "none" }}
      >
        <div className="oc-focus">
          <div>
            <div
              className={`oc-tile oc-tile--focused${focusedShowMotion ? " oc-tile--motion-active" : ""}${snapshotSuccessMap[focused.id] ? " oc-tile--snapshot-active" : ""}`}
              style={{ cursor: "default" }}
            >
              {focusedShowMotion && <span className="oc-tile__motion-ring" />}
              {snapshotSuccessMap[focused.id] && (
                <>
                  <span className="oc-tile__snapshot-flash" />
                  <span className="oc-tile__snapshot-reticle" />
                  <div className="oc-tile__snapshot-badge">
                    <Icon name="check" size={16} />
                    <span>SNAPSHOT CAPTURED</span>
                  </div>
                </>
              )}
              <VideoTilePlayer
                streamId={focused.id}
                name={focused.name}
                liveUrl={liveStreamUrl(focused.id, { viewer: "wall" })}
                snapshotUrl={snapshotUrl(focused.id, live.snapshotEpoch)}
                playable={focused.playable}
                dead={focused.dead}
                deadMsg={focused.deadMsg}
                detail={focused.detail}
                dot={focused.dot}
                fitMode={getTileFitMode(focused.id)}
                muted={isTileMuted(focused.id)}
                onToggleMute={() => toggleTileMute(focused.id)}
                onToggleFit={() => toggleTileFit(focused.id)}
                lastFrameAt={live.ingest[focused.id]?.last_packet}
              />
              <div className="oc-tile__top" style={{ padding: "16px 18px" }}>
                <div
                  style={{
                    display: "flex",
                    alignItems: "center",
                    gap: 10,
                    minWidth: 0,
                  }}
                >
                  <span
                    className="oc-dot"
                    style={{ width: 11, height: 11, background: focused.dot }}
                  />
                  <span
                    className="oc-tile__name"
                    style={{ fontSize: 16, fontWeight: 700 }}
                  >
                    {focused.name}
                  </span>
                  <span
                    className="oc-mono"
                    style={{
                      fontSize: 11,
                      color: "#fff",
                      textShadow: "0 1px 2px rgba(0, 0, 0, 0.8)",
                    }}
                  >
                    {focused.transport === String(focused.camera.protocol)
                      ? focused.camera.protocol
                      : `${focused.camera.protocol} · ${focused.transport}`}{" "}
                    · {focused.latency}
                  </span>
                </div>
                <span
                  className="oc-mono"
                  style={{ fontSize: 12, color: "#fff" }}
                >
                  {ts}
                </span>
              </div>
              <div
                className="oc-tile__bottom"
                style={{ padding: "14px 16px", pointerEvents: "auto" }}
              >
                <span
                  className="oc-caps"
                  style={{
                    color: "#fff",
                    textShadow: "0 1px 2px rgba(0, 0, 0, 0.8)",
                  }}
                >
                  Focus · upgraded to main stream
                </span>
                <button
                  type="button"
                  className="oc-btn oc-btn--outline oc-btn--sm"
                  onClick={clearFocus}
                  style={{
                    color: "#fff",
                    borderColor: "rgba(255, 255, 255, 0.45)",
                    background: "rgba(0, 0, 0, 0.55)",
                    textShadow: "0 1px 2px rgba(0, 0, 0, 0.8)",
                  }}
                  title="Back to wall"
                >
                  <Icon name="arrow-left" size={14} />
                  Back to wall
                </button>
              </div>
            </div>

            <div
              style={{
                display: "flex",
                gap: 8,
                marginTop: 14,
                flexWrap: "wrap",
              }}
            >
              {(!controlled || recordingsProp !== undefined) && (
                <>
                  <button
                    type="button"
                    className={`oc-btn oc-btn--sm ${snapshotSuccessMap[focused.id] ? "oc-btn--success" : "oc-btn--outline"}`}
                    onClick={() => handleTakeSnapshot(focused.id)}
                    disabled={focused.dead || busy === `snap-${focused.id}`}
                    title={
                      focused.dead
                        ? "Camera has no signal"
                        : snapshotSuccessMap[focused.id]
                          ? "Snapshot captured!"
                          : undefined
                    }
                  >
                    <Icon
                      name={snapshotSuccessMap[focused.id] ? "check" : "camera"}
                      size={14}
                    />
                    {snapshotSuccessMap[focused.id]
                      ? "Snapshot Captured!"
                      : "Snapshot"}
                  </button>
                  {(
                    [
                      "manual",
                      "continuous",
                      "scheduled",
                      "motion",
                    ] as RecordingMode[]
                  ).map((mode) => {
                    // Motion arms a watch rather than opening a clip, so its
                    // "on" state is the arming, not an active recording.
                    const isSupported =
                      mode !== "motion" ||
                      focused.recording?.motion_supported !== false;
                    const on =
                      mode === "motion"
                        ? activeMotionArmed
                        : !!focused.recording?.recording &&
                          focused.recording.mode === mode;

                    const isExclusiveActive = activeExclusiveSession !== null;
                    const isThisActionActive = mode === activeExclusiveSession;

                    // The active action button (STOP MOTION, STOP RECORDING, STOP CONTINUOUS, STOP SCHEDULED)
                    // MUST NEVER be disabled! It stays enabled and clickable throughout the active session.
                    const isDisabled = isThisActionActive
                      ? false
                      : focused.dead ||
                        busy === `rec-${focused.id}` ||
                        isExclusiveActive;

                    const disabledTitle =
                      focused.dead && !isThisActionActive
                        ? "Camera has no signal"
                        : isExclusiveActive && !isThisActionActive
                          ? `Disabled while ${getExclusiveSessionLabel(activeExclusiveSession)} is active`
                          : mode === "motion" && !isSupported
                            ? "Motion detection requires decodable MJPEG frames (H.264 unsupported)"
                            : undefined;

                    return (
                      <button
                        key={mode}
                        type="button"
                        className={`oc-btn oc-btn--sm ${on ? "oc-btn--primary" : "oc-btn--outline"}`}
                        disabled={isDisabled}
                        title={disabledTitle}
                        onClick={() =>
                          run(`rec-${focused.id}`, async () => {
                            if (mode === "motion" && !isSupported) {
                              setMotionModalStream(focused.camera);
                              return;
                            }
                            await live.setRecording(
                              focused.id,
                              mode,
                              on ? "stop" : "start",
                            );
                          })
                        }
                      >
                        <Icon name="record" size={14} />
                        {mode === "manual"
                          ? on
                            ? "STOP RECORDING"
                            : "RECORD"
                          : mode === "motion"
                            ? on
                              ? "STOP MOTION"
                              : "MOTION"
                            : on
                              ? `STOP ${mode.toUpperCase()}`
                              : mode.toUpperCase()}
                        {mode === "motion" && !isSupported && (
                          <span
                            style={{ fontSize: 9, opacity: 0.7, marginLeft: 2 }}
                          >
                            (H264)
                          </span>
                        )}
                      </button>
                    );
                  })}
                </>
              )}
              <button
                type="button"
                className="oc-btn oc-btn--sm oc-btn--outline"
                disabled={focused.dead}
                title={
                  focused.dead
                    ? "Camera has no signal"
                    : "Configure camera settings, scheduled recordings, motion tuning, framing and audio"
                }
                onClick={() => setMotionModalStream(focused.camera)}
              >
                <Icon name="settings" size={14} />
                SETTINGS
              </button>
              <button
                type="button"
                className="oc-btn oc-btn--sm oc-btn--outline"
                title="View interactive event timeline"
                onClick={() =>
                  adapter.dispatch({
                    type: "NAVIGATE_TIMELINE",
                    cameraId: focused.id,
                  })
                }
              >
                <Icon name="timeline" size={14} />
                Timeline
              </button>
            </div>

            <div className="oc-panel" style={{ marginTop: 14 }}>
              {/* Source Row */}
              <div
                className="oc-row"
                style={{
                  alignItems: "center",
                  justifyContent: "space-between",
                  gap: 12,
                  flexWrap: "wrap",
                }}
              >
                <span className="oc-caps" style={{ width: 110, flex: "none" }}>
                  Source
                </span>
                {!editingSource ? (
                  <div
                    style={{
                      display: "flex",
                      alignItems: "center",
                      justifyContent: "space-between",
                      flex: 1,
                      minWidth: 0,
                      gap: 12,
                    }}
                  >
                    <span className="oc-url" style={{ wordBreak: "break-all" }}>
                      {focusedSource}
                    </span>
                    <button
                      type="button"
                      className="oc-btn oc-btn--sm oc-btn--outline"
                      onClick={() => {
                        setSourceDraft(focusedSource);
                        setEditingSource(true);
                        setSourceError(null);
                      }}
                      title="Edit source URL"
                      aria-label={`Edit source for ${focused.name}`}
                      style={{
                        height: 26,
                        padding: "0 10px",
                        fontSize: 11,
                        flexShrink: 0,
                      }}
                    >
                      <Icon name="edit" size={12} />
                      Edit
                    </button>
                  </div>
                ) : (
                  <div
                    style={{
                      display: "flex",
                      alignItems: "center",
                      gap: 8,
                      flex: 1,
                      minWidth: 0,
                      flexWrap: "wrap",
                    }}
                  >
                    <input
                      type="text"
                      className="oc-input"
                      value={sourceDraft}
                      onChange={(e) => setSourceDraft(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter") void handleSaveSource();
                        if (e.key === "Escape") setEditingSource(false);
                      }}
                      autoFocus
                      placeholder="rtsp://... or http://..."
                      aria-label="Edit source URL"
                      style={{
                        flex: 1,
                        minWidth: 200,
                        height: 30,
                        padding: "0 8px",
                        fontSize: 12,
                      }}
                    />
                    <button
                      type="button"
                      className="oc-btn oc-btn--sm oc-btn--primary"
                      disabled={isSavingSource || !sourceDraft.trim()}
                      onClick={() => void handleSaveSource()}
                      style={{ height: 30, padding: "0 12px" }}
                    >
                      <Icon name="check" size={12} />
                      {isSavingSource ? "Saving..." : "Save"}
                    </button>
                    <button
                      type="button"
                      className="oc-btn oc-btn--sm oc-btn--outline"
                      onClick={() => setEditingSource(false)}
                      disabled={isSavingSource}
                      style={{ height: 30, padding: "0 12px" }}
                    >
                      Cancel
                    </button>
                  </div>
                )}
              </div>
              {sourceError && (
                <div
                  style={{
                    color: "var(--oc-target)",
                    fontSize: 11,
                    padding: "2px 0 8px 126px",
                  }}
                >
                  {sourceError}
                </div>
              )}

              {focused.restream && (
                <div className="oc-row">
                  <span
                    className="oc-caps"
                    style={{ width: 110, flex: "none" }}
                  >
                    Restream
                  </span>
                  <span className="oc-url">
                    :{focused.restream.port}
                    {focused.restream.slug} ·{" "}
                    {focused.restream.active_clients?.length ?? 0} peers
                  </span>
                </div>
              )}

              {/* Tags Row */}
              <div
                className="oc-row"
                style={{
                  alignItems: "center",
                  justifyContent: "space-between",
                  gap: 12,
                  flexWrap: "wrap",
                }}
              >
                <span className="oc-caps" style={{ width: 110, flex: "none" }}>
                  Tags
                </span>
                {!editingTags ? (
                  <div
                    style={{
                      display: "flex",
                      alignItems: "center",
                      justifyContent: "space-between",
                      flex: 1,
                      minWidth: 0,
                      gap: 12,
                    }}
                  >
                    <div
                      style={{
                        display: "flex",
                        gap: 6,
                        flexWrap: "wrap",
                        alignItems: "center",
                      }}
                    >
                      {focusedTags.length ? (
                        focusedTags.map((t) => (
                          <span
                            key={t}
                            className="oc-tag"
                            style={{
                              display: "inline-flex",
                              alignItems: "center",
                              gap: 5,
                            }}
                          >
                            <span>{t}</span>
                            <button
                              type="button"
                              onClick={() => void handleRemoveTag(t)}
                              title={`Remove tag "${t}"`}
                              aria-label={`Remove tag ${t}`}
                              style={{
                                background: "none",
                                border: "none",
                                padding: 0,
                                cursor: "pointer",
                                color: "inherit",
                                opacity: 0.65,
                                display: "inline-flex",
                                alignItems: "center",
                              }}
                            >
                              <Icon name="close" size={10} />
                            </button>
                          </span>
                        ))
                      ) : (
                        <span
                          style={{ color: "var(--oc-text-dim)", fontSize: 13 }}
                        >
                          None
                        </span>
                      )}
                    </div>
                    <button
                      type="button"
                      className="oc-btn oc-btn--sm oc-btn--outline"
                      onClick={() => {
                        setTagsDraft(focusedTags.join(", "));
                        setEditingTags(true);
                        setTagsError(null);
                      }}
                      title="Edit camera tags"
                      aria-label={`Edit tags for ${focused.name}`}
                      style={{
                        height: 26,
                        padding: "0 10px",
                        fontSize: 11,
                        flexShrink: 0,
                      }}
                    >
                      <Icon name="edit" size={12} />
                      Edit Tags
                    </button>
                  </div>
                ) : (
                  <div
                    style={{
                      display: "flex",
                      alignItems: "center",
                      gap: 8,
                      flex: 1,
                      minWidth: 0,
                      flexWrap: "wrap",
                    }}
                  >
                    <input
                      type="text"
                      className="oc-input"
                      value={tagsDraft}
                      onChange={(e) => setTagsDraft(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter") void handleSaveTags();
                        if (e.key === "Escape") setEditingTags(false);
                      }}
                      autoFocus
                      placeholder="Comma-separated tags (e.g. entrance, parking, exterior)"
                      aria-label="Edit tags"
                      style={{
                        flex: 1,
                        minWidth: 200,
                        height: 30,
                        padding: "0 8px",
                        fontSize: 12,
                      }}
                    />
                    <button
                      type="button"
                      className="oc-btn oc-btn--sm oc-btn--primary"
                      disabled={isSavingTags}
                      onClick={() => void handleSaveTags()}
                      style={{ height: 30, padding: "0 12px" }}
                    >
                      <Icon name="check" size={12} />
                      {isSavingTags ? "Saving..." : "Save"}
                    </button>
                    <button
                      type="button"
                      className="oc-btn oc-btn--sm oc-btn--outline"
                      onClick={() => setEditingTags(false)}
                      disabled={isSavingTags}
                      style={{ height: 30, padding: "0 12px" }}
                    >
                      Cancel
                    </button>
                  </div>
                )}
              </div>
              {tagsError && (
                <div
                  style={{
                    color: "var(--oc-target)",
                    fontSize: 11,
                    padding: "2px 0 8px 126px",
                  }}
                >
                  {tagsError}
                </div>
              )}
            </div>
          </div>

          <div className="oc-focus__strip">
            {tiles
              .filter((t) => t.id !== focused.id)
              .map((t) =>
                renderTile(t, {
                  compact: true,
                  useSnapshot: true,
                }),
              )}
          </div>
        </div>

        {motionModalStream && (
          <MotionSettingsModal
            stream={motionModalStream}
            recording={recordings[motionModalStream.id ?? ""]}
            onClose={() => setMotionModalStream(null)}
            onConfigSaved={() => {
              if (motionModalStream?.id)
                refreshMotionCooldown(motionModalStream.id);
              void live.refresh();
            }}
            fitMode={getTileFitMode(motionModalStream.id ?? "")}
            onToggleFit={() =>
              motionModalStream?.id && toggleTileFit(motionModalStream.id)
            }
            isMuted={isTileMuted(motionModalStream.id ?? "")}
            onToggleMute={() =>
              motionModalStream?.id && toggleTileMute(motionModalStream.id)
            }
          />
        )}
      </div>
    );
  }

  /* ---------------- wall ---------------- */
  return (
    <div
      ref={wallContainerRef}
      tabIndex={0}
      role="region"
      aria-label="Video Wall"
      onKeyDown={handleContainerKeyDown}
      className={className}
      style={{ outline: "none" }}
    >
      {!controlled && live.error && (
        <div className="oc-alert" role="alert">
          <Icon name="alert" size={16} />
          <span>{live.error}</span>
          <button
            type="button"
            className="oc-btn oc-btn--outline oc-btn--sm"
            onClick={() => void live.refresh()}
          >
            Retry
          </button>
        </div>
      )}

      <div
        style={{
          display: "flex",
          alignItems: "center",
          justifyContent: "space-between",
          gap: 16,
          flexWrap: "wrap",
          marginBottom: 16,
        }}
      >
        <div
          style={{
            display: "flex",
            alignItems: "center",
            gap: 14,
            flexWrap: "wrap",
          }}
        >
          <div className="oc-segmented" role="group" aria-label="Wall preset">
            {presets.map((p) => (
              <button
                key={p.id}
                type="button"
                className="oc-segmented__opt"
                aria-pressed={preset === p.id}
                onClick={() => handlePresetSelect(p)}
                style={{ display: "inline-flex", alignItems: "center", gap: 6 }}
              >
                <span>{p.label}</span>
                {p.isCustom && (
                  <span
                    role="button"
                    tabIndex={0}
                    title={`Delete preset ${p.label}`}
                    aria-label={`Delete preset ${p.label}`}
                    style={{
                      opacity: 0.6,
                      cursor: "pointer",
                      fontSize: 12,
                      fontWeight: "bold",
                    }}
                    onClick={(e) => deleteCustomPreset(p.id, e)}
                  >
                    ×
                  </span>
                )}
              </button>
            ))}
          </div>

          {!isSavingPreset ? (
            <div style={{ display: "flex", alignItems: "center", gap: 6 }}>
              <button
                type="button"
                className="oc-btn oc-btn--sm oc-btn--outline"
                onClick={() => setShowAddCameraModal(true)}
                title="Add a new camera stream"
              >
                <Icon name="plus" size={12} />
                Add Camera
              </button>
              <button
                type="button"
                className="oc-btn oc-btn--sm oc-btn--outline"
                onClick={() => setIsSavingPreset(true)}
                title="Save current layout and framing as a custom preset"
              >
                <Icon name="plus" size={12} />
                Save Layout
              </button>
            </div>
          ) : (
            <div style={{ display: "flex", alignItems: "center", gap: 6 }}>
              <input
                type="text"
                placeholder="Preset Name"
                value={newPresetName}
                onChange={(e) => setNewPresetName(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") saveCustomPreset(newPresetName);
                  if (e.key === "Escape") setIsSavingPreset(false);
                }}
                autoFocus
                style={{
                  height: 28,
                  padding: "0 8px",
                  fontSize: 11,
                  background: "var(--oc-surface)",
                  color: "var(--oc-text)",
                  border: "1px solid var(--oc-border-strong)",
                  borderRadius: 2,
                }}
              />
              <button
                type="button"
                className="oc-btn oc-btn--sm oc-btn--primary"
                onClick={() => saveCustomPreset(newPresetName)}
              >
                Save
              </button>
              <button
                type="button"
                className="oc-btn oc-btn--sm oc-btn--outline"
                onClick={() => {
                  setIsSavingPreset(false);
                  setNewPresetName("");
                }}
              >
                Cancel
              </button>
            </div>
          )}

          <div className="oc-stepper">
            <button
              type="button"
              className="oc-stepper__btn"
              onClick={() => setCols(Math.max(1, cols - 1))}
              disabled={cols <= 1}
              aria-label="Fewer columns"
            >
              −
            </button>
            <div className="oc-stepper__read">
              <div className="oc-stepper__val">{cols}</div>
              <div className="oc-caps" style={{ fontSize: 9 }}>
                Columns
              </div>
            </div>
            <button
              type="button"
              className="oc-stepper__btn"
              onClick={() => setCols(Math.min(maxCols, cols + 1))}
              disabled={cols >= maxCols}
              aria-label="More columns"
              title="More columns"
            >
              +
            </button>
          </div>
        </div>

        <div
          style={{
            display: "flex",
            alignItems: "center",
            gap: 14,
            flexWrap: "wrap",
          }}
        >
          {/* Global Framing Mode Toggle */}
          <button
            type="button"
            className="oc-btn oc-btn--sm oc-btn--outline"
            onClick={toggleGlobalFit}
            title={`Framing: ${globalFitMode === "contain" ? "Contain (Fit entire picture)" : "Cover (Fill tile space)"}`}
          >
            <Icon name="aspect-ratio" size={14} />
            Framing: {globalFitMode.toUpperCase()}
          </button>

          {/* Fullscreen Toggle */}
          <button
            type="button"
            className={`oc-btn oc-btn--sm ${isFullscreen ? "oc-btn--primary" : "oc-btn--outline"}`}
            onClick={toggleFullscreen}
            title="Toggle fullscreen mode (Shortcut: F)"
            aria-label={isFullscreen ? "Exit fullscreen" : "Enter fullscreen"}
          >
            <Icon name="fullscreen" size={14} />
            {isFullscreen ? "Exit Fullscreen" : "Fullscreen"}
          </button>
        </div>
      </div>

      <div
        style={{
          display: "flex",
          alignItems: "center",
          gap: 8,
          flexWrap: "wrap",
          marginBottom: 18,
        }}
      >
        <button
          type="button"
          className="oc-chip"
          aria-pressed={tag === "all"}
          onClick={() => setTag("all")}
        >
          All
        </button>
        {allTags.map((t) => (
          <button
            key={t}
            type="button"
            className="oc-chip"
            aria-pressed={tag === t}
            onClick={() => setTag(t)}
          >
            {t[0].toUpperCase() + t.slice(1)}
          </button>
        ))}
      </div>

      <div
        className="oc-wall"
        style={{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }}
      >
        {tiles.length === 0 ? (
          <div className="oc-empty">
            <div className="oc-caps" style={{ marginBottom: 6 }}>
              {live.loading && !controlled
                ? "Loading cameras"
                : "No cameras in this view"}
            </div>
            <div style={{ fontSize: 13 }}>
              {roster.length === 0 ? (
                <>
                  <div>Add a camera to put it on the wall.</div>
                  <div style={{ marginTop: 12 }}>
                    <button
                      type="button"
                      className="oc-btn oc-btn--sm oc-btn--primary"
                      onClick={() => setShowAddCameraModal(true)}
                    >
                      <Icon name="plus" size={12} />
                      Add Camera
                    </button>
                  </div>
                </>
              ) : (
                "Clear the preset or tag filter to bring the rest of the site back."
              )}
            </div>
          </div>
        ) : (
          tiles.map((t) => renderTile(t))
        )}
      </div>

      <div className="oc-health">
        {health.map((h) => (
          <div key={h.label} className="oc-health__cell">
            <span
              className="oc-dot"
              style={{ width: 8, height: 8, background: h.color }}
            />
            <span className="oc-health__val">{h.value}</span>
            <span className="oc-caps">{h.label}</span>
          </div>
        ))}
      </div>

      {motionModalStream && (
        <MotionSettingsModal
          stream={motionModalStream}
          recording={recordings[motionModalStream.id ?? ""]}
          onClose={() => setMotionModalStream(null)}
          onConfigSaved={() => {
            if (motionModalStream?.id)
              refreshMotionCooldown(motionModalStream.id);
            void live.refresh();
          }}
          fitMode={getTileFitMode(motionModalStream.id ?? "")}
          onToggleFit={() =>
            motionModalStream?.id && toggleTileFit(motionModalStream.id)
          }
          isMuted={isTileMuted(motionModalStream.id ?? "")}
          onToggleMute={() =>
            motionModalStream?.id && toggleTileMute(motionModalStream.id)
          }
        />
      )}

      {showAddCameraModal && (
        <AddEditStreamModal
          onClose={() => setShowAddCameraModal(false)}
          onSave={async (cfg) => {
            if (onAddStream) {
              await onAddStream(cfg);
            } else {
              await live.addStream(cfg);
            }
            setShowAddCameraModal(false);
          }}
        />
      )}
    </div>
  );
};
