import type {
  StreamConfig,
  RestreamStatus,
  ActiveClient,
  DiscoveredDevice,
} from "../types/stream";

/**
 * Typed client for cerberus-server. Every call goes to a relative /api path so
 * the same bundle works in dev (Vite proxy) and behind nginx in the container.
 */

export type RecordingMode = "manual" | "continuous" | "scheduled" | "motion";

export interface RecordingStatus {
  stream_id: string;
  recording: boolean;
  mode?: RecordingMode;
  motion_armed: boolean;
  motion_active: boolean;
  motion_supported: boolean;
  motion_reason?: string;
}

/** Live health of one camera connection, straight from the ingest supervisor. */
export interface IngestStatus {
  stream_id: string;
  name: string;
  state: "connected" | "degraded" | "disconnected" | "unauthorized";
  error?: string;
  packets: number;
  keyframes: number;
  has_frame: boolean;
  last_packet?: string;
  motion_armed: boolean;
  motion_active: boolean;
}

export interface Clip {
  id: string;
  stream_id: string;
  name?: string;
  type: "manual" | "continuous" | "scheduled" | "snapshot" | "motion";
  start_time: string;
  end_time: string;
  duration: number;
  duration_seconds?: number;
  size_bytes: number;
  file_path: string;
  download_url: string;
  protected?: boolean;
  notes?: string;
  tags?: string[];
}

export interface SnapshotRecord {
  stream_id: string;
  name: string;
  format: string;
  bytes: number;
  taken_at: string;
}

export type ExportFormat = "json" | "yaml" | "csv";

export class ApiError extends Error {
  status: number;

  constructor(message: string, status: number) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

const TOKEN_KEY = "cerberus_auth_token";

/**
 * Runtime configuration for the cerberus-core API client.
 * Call this once at application startup when embedding the library in a
 * third-party host that talks to a remote Cerberus server.
 *
 * @example
 * // Embedding in a third-party app pointing to a remote server:
 * configureApi({
 *   apiEndpoint: "http://192.168.1.10:8080",
 *   authToken: "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
 * });
 *
 * // Without calling configureApi(), the client defaults to relative /api/v1
 * // and reads the token from localStorage — ideal for the standalone app.
 */
export interface ApiConfig {
  /**
   * Base URL of the Cerberus server, WITHOUT trailing slash.
   * Defaults to "" (empty), which produces relative requests like /api/v1/...
   * and works when the UI is served by the same origin as the backend.
   *
   * For third-party embedding, set this to the full server URL:
   * `"http://192.168.1.10:8080"` or `"https://cerberus.mycompany.com"`.
   */
  apiEndpoint?: string;
  /**
   * A static JWT bearer token to inject on every request.
   * Takes priority over the localStorage-based token.
   * Useful when the host application manages its own authentication lifecycle.
   */
  authToken?: string;
}

let _apiBase = "/api/v1";

let tokenProvider: () => string | null = () => {
  if (typeof window !== "undefined") {
    return localStorage.getItem(TOKEN_KEY);
  }
  return null;
};

/**
 * Configure the cerberus-core API client.
 * Call this once before rendering any Cerberus components.
 * Safe to call multiple times (last call wins).
 */
export function configureApi(config: ApiConfig): void {
  if (config.apiEndpoint !== undefined) {
    // Strip trailing slash so callers can pass either form
    _apiBase = config.apiEndpoint.replace(/\/$/, "") + "/api/v1";
  }
  if (config.authToken !== undefined) {
    const staticToken = config.authToken;
    // Static token takes priority; fall back to localStorage if token is empty
    tokenProvider = () =>
      staticToken ||
      (typeof window !== "undefined" ? localStorage.getItem(TOKEN_KEY) : null);
  }
}

/** @internal — preserved for backward compatibility with the standalone app */
export function setTokenProvider(provider: () => string | null) {
  tokenProvider = provider;
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response;
  const token = tokenProvider();
  const authHeaders: Record<string, string> = {};
  if (token) {
    authHeaders["Authorization"] = `Bearer ${token}`;
  }

  try {
    res = await fetch(`${_apiBase}${path}`, {
      headers: {
        "Content-Type": "application/json",
        ...authHeaders,
        ...(init?.headers ?? {}),
      },
      ...init,
    });
  } catch {
    // A dead backend is the single most common failure here, and "Failed to
    // fetch" tells an operator nothing useful.
    throw new ApiError(
      "Cannot reach cerberus-server. Check that it is running on :8080.",
      0,
    );
  }

  if (!res.ok) {
    if (res.status === 401 && typeof window !== "undefined") {
      window.dispatchEvent(new CustomEvent("cerberus:unauthorized"));
    }
    const body = await res.text().catch(() => "");
    throw new ApiError(
      body.trim() || `${res.status} ${res.statusText}`,
      res.status,
    );
  }

  if (res.status === 204) return undefined as T;

  const type = res.headers.get("content-type") ?? "";
  if (!type.includes("application/json"))
    return (await res.text()) as unknown as T;
  return (await res.json()) as T;
}

/* ---------------- streams ---------------- */

export const listStreams = (opts: { tag?: string; enabled?: boolean } = {}) => {
  const q = new URLSearchParams();
  if (opts.tag) q.set("tag", opts.tag);
  if (opts.enabled !== undefined) q.set("enabled", String(opts.enabled));
  const qs = q.toString();
  return request<StreamConfig[]>(`/streams${qs ? `?${qs}` : ""}`);
};

export const getStream = (id: string) =>
  request<StreamConfig>(`/streams/${id}`);

export const createStream = (cfg: Partial<StreamConfig>) =>
  request<StreamConfig>("/streams", {
    method: "POST",
    body: JSON.stringify(cfg),
  });

export const updateStream = (id: string, cfg: Partial<StreamConfig>) =>
  request<StreamConfig>(`/streams/${id}`, {
    method: "PUT",
    body: JSON.stringify(cfg),
  });

export const deleteStream = (id: string, purgeStorage = false) =>
  request<void>(`/streams/${id}${purgeStorage ? "?purge_storage=true" : ""}`, {
    method: "DELETE",
  });

export const toggleStream = (id: string) =>
  request<StreamConfig>(`/streams/${id}/toggle`, { method: "POST" });

/* ---------------- recording & stills ---------------- */

export const getRecording = (id: string) =>
  request<RecordingStatus>(`/streams/${id}/recording`);

export const setRecording = (
  id: string,
  mode: RecordingMode,
  action: "start" | "stop",
) =>
  request<RecordingStatus>(`/streams/${id}/recording`, {
    method: "POST",
    body: JSON.stringify({ mode, action }),
  });

export const listRecordings = () => request<RecordingStatus[]>("/recordings");

export const takeSnapshot = (id: string) =>
  request<SnapshotRecord>(`/streams/${id}/snapshot`, { method: "POST" });

export const listSnapshots = () => request<SnapshotRecord[]>("/snapshots");

/**
 * URL of the still for a camera. `requireLive` asks for a genuine video frame
 * and yields 204 when no ingest is feeding that camera, so a caller can fall
 * back to its own empty state instead of painting a placeholder as video.
 */
export const snapshotUrl = (
  id: string,
  cacheBust?: number | string,
  requireLive = false,
  token?: string,
) => {
  const q = new URLSearchParams();
  if (cacheBust !== undefined) q.set("t", String(cacheBust));
  if (requireLive) q.set("require_live", "1");
  const tok = token || tokenProvider();
  if (tok) q.set("token", tok);
  const qs = q.toString();
  return `${_apiBase}/streams/${id}/snapshot${qs ? `?${qs}` : ""}`;
};

export const listIngest = () => request<IngestStatus[]>("/ingest");

export const listClips = (
  opts: {
    streamId?: string;
    type?: string;
    protected?: boolean;
    search?: string;
    startDate?: string;
    endDate?: string;
  } = {},
) => {
  const q = new URLSearchParams();
  if (opts.streamId) q.set("stream_id", opts.streamId);
  if (opts.type) q.set("type", opts.type);
  if (opts.protected !== undefined) q.set("protected", String(opts.protected));
  if (opts.search) q.set("search", opts.search);
  if (opts.startDate) q.set("start_date", opts.startDate);
  if (opts.endDate) q.set("end_date", opts.endDate);
  const qs = q.toString();
  return request<Clip[]>(`/clips${qs ? `?${qs}` : ""}`);
};

export const updateClip = (
  id: string,
  update: Partial<Pick<Clip, "name" | "protected" | "notes" | "tags">>,
) =>
  request<Clip>(`/clips/${id}`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(update),
  });

export const deleteClip = (id: string) =>
  request<void>(`/clips/${id}`, { method: "DELETE" });

export const clipStreamUrl = (id: string, token?: string) => {
  const tok = token || tokenProvider();
  return `${_apiBase}/clips/${id}/stream${tok ? `?token=${encodeURIComponent(tok)}` : ""}`;
};

export const clipDownloadUrl = (id: string, token?: string) => {
  const tok = token || tokenProvider();
  return `${_apiBase}/clips/${id}/download${tok ? `?token=${encodeURIComponent(tok)}` : ""}`;
};

/**
 * Live multipart MJPEG for a camera. A browser can point an <img> straight at
 * this; each external viewer becomes a real subscriber on the restream hub,
 * so it shows up on the Restreams screen and can be disconnected from there.
 * Wall/focus/timeline viewers pass `{ viewer: "wall" }` so internal displays
 * do not skew peer counts or show up as droppable peers (§3.3, UI-VW-05).
 */
export const liveStreamUrl = (
  id: string,
  tokenOrOpts?: string | { token?: string; viewer?: string },
) => {
  let tok: string | null;
  let viewer: string | undefined;
  if (typeof tokenOrOpts === "string") {
    tok = tokenOrOpts || tokenProvider();
  } else if (tokenOrOpts && typeof tokenOrOpts === "object") {
    tok = tokenOrOpts.token || tokenProvider();
    viewer = tokenOrOpts.viewer;
  } else {
    tok = tokenProvider();
  }
  const q = new URLSearchParams();
  if (tok) q.set("token", tok);
  if (viewer) q.set("viewer", viewer);
  const qs = q.toString();
  return `${_apiBase}/streams/${id}/live.mjpeg${qs ? `?${qs}` : ""}`;
};

/* ---------------- restreams ---------------- */

export const listRestreams = () => request<RestreamStatus[]>("/restreams");

export const getRestream = (streamId: string) =>
  request<RestreamStatus>(`/restreams/${streamId}`);

export const listRestreamClients = (streamId: string) =>
  request<ActiveClient[]>(`/restreams/${streamId}/clients`);

export const disconnectClient = (streamId: string, clientId: string) =>
  request<void>(`/restreams/${streamId}/clients/${clientId}`, {
    method: "DELETE",
  });

export const validateRestreamConflict = (body: {
  slug: string;
  port: number;
  stream_id?: string;
}) =>
  request<{ conflict: boolean; error?: string; message?: string }>(
    "/restreams/validate-conflict",
    { method: "POST", body: JSON.stringify(body) },
  );

/* ---------------- discovery ---------------- */

export const discoverOnvif = () =>
  request<DiscoveredDevice[]>("/onvif/discover");

/* ---------------- import / export ---------------- */

export const importStreams = (payload: string, format: ExportFormat) => {
  const type =
    format === "yaml"
      ? "application/x-yaml"
      : format === "csv"
        ? "text/csv"
        : "application/json";
  return request<{ imported_count: number; message: string }>(
    `/streams/import?format=${format}`,
    { method: "POST", headers: { "Content-Type": type }, body: payload },
  );
};

/**
 * Credentials are redacted unless explicitly requested: a redacted export
 * cannot be re-imported, so a backup meant to round-trip has to opt in.
 */
export const exportStreams = async (
  format: ExportFormat,
  includeCredentials = false,
): Promise<string> => {
  const q = new URLSearchParams({ format });
  if (includeCredentials) q.set("include_credentials", "true");
  const res = await request<unknown>(`/streams/export?${q.toString()}`);
  if (typeof res === "string") return res;
  return JSON.stringify(res, null, 2);
};

/* ---------------- motion detection ---------------- */

export interface ExclusionZone {
  id: string;
  label: string;
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface MotionConfig {
  threshold: number;
  min_area: number;
  min_duration: number; // nanoseconds
  cooldown: number; // nanoseconds
  exclusion_zones: ExclusionZone[];
}

export interface MotionEvent {
  id: string;
  stream_id: string;
  start_time: string;
  end_time: string;
  peak_score: number;
  clip_id?: string;
}

export const getMotionConfig = (streamId: string) =>
  request<MotionConfig>(`/streams/${streamId}/motion/config`);

export const updateMotionConfig = (streamId: string, cfg: MotionConfig) =>
  request<MotionConfig>(`/streams/${streamId}/motion/config`, {
    method: "PUT",
    body: JSON.stringify(cfg),
  });

export const armMotion = (streamId: string, armed: boolean) =>
  request<{ stream_id: string; armed: boolean; active: boolean }>(
    `/streams/${streamId}/motion/arm`,
    {
      method: "POST",
      body: JSON.stringify({ armed }),
    },
  );

export const getMotionEvents = (
  streamId?: string,
  start?: string,
  end?: string,
) => {
  const q = new URLSearchParams();
  if (streamId) q.set("stream_id", streamId);
  if (start) q.set("start", start);
  if (end) q.set("end", end);
  return request<MotionEvent[]>(`/motion/events?${q.toString()}`);
};

export const motionEventsStreamUrl = (streamId?: string) =>
  `${_apiBase}/motion/events/stream${streamId ? `?stream_id=${encodeURIComponent(streamId)}` : ""}`;

/* ---------------- recording schedules ---------------- */

export interface ScheduleItem {
  id: string;
  stream_id: string;
  enabled: boolean;
  days_of_week: number[]; // 0 = Sunday, 1 = Monday, ..., 6 = Saturday
  start_time: string; // "HH:MM" 24h format
  end_time: string; // "HH:MM" 24h format
  segment_duration_seconds?: number;
}

export const getSchedules = (streamId?: string) =>
  request<ScheduleItem[]>(
    `/schedules${streamId ? `?stream_id=${encodeURIComponent(streamId)}` : ""}`,
  );

export const createSchedule = (sched: Partial<ScheduleItem>) =>
  request<ScheduleItem>("/schedules", {
    method: "POST",
    body: JSON.stringify(sched),
  });

export const updateSchedule = (sched: ScheduleItem) =>
  request<ScheduleItem>(`/schedules/${encodeURIComponent(sched.id)}`, {
    method: "PUT",
    body: JSON.stringify(sched),
  });

export const deleteSchedule = (id: string) =>
  request<void>(`/schedules/${encodeURIComponent(id)}`, {
    method: "DELETE",
  });

export interface TimelineItem {
  id: string;
  stream_id: string;
  stream_name?: string;
  type:
    | "motion"
    | "manual"
    | "continuous"
    | "scheduled"
    | "snapshot"
    | "video_loss";
  start_time: string;
  end_time: string;
  duration_ms: number;
  thumbnail_url?: string;
  media_url?: string;
  clip_id?: string;
  score?: number;
  size_bytes?: number;
}

export interface TimelineFilterParams {
  stream_id?: string;
  start?: string;
  end?: string;
  types?: string;
}

export const getTimeline = (params?: TimelineFilterParams) => {
  const q = new URLSearchParams();
  if (params?.stream_id) q.set("stream_id", params.stream_id);
  if (params?.start) q.set("start", params.start);
  if (params?.end) q.set("end", params.end);
  if (params?.types) q.set("types", params.types);
  return request<TimelineItem[]>(`/timeline?${q.toString()}`);
};

export type MediaContainerFormat = "mp4" | "mkv";
export type ExportMode = "copy" | "reencode";
export type ExportCodec = "h264" | "h265";
export type ExportQuality = "original" | "high" | "medium" | "low";
export type ExportJobStatus = "pending" | "processing" | "completed" | "failed";

export interface ExportRequest {
  stream_id: string;
  clip_id?: string;
  start_time: string;
  end_time: string;
  format?: MediaContainerFormat;
  mode?: ExportMode;
  codec?: ExportCodec;
  quality?: ExportQuality;
  burn_overlay?: boolean;
  overlay_text?: string;
}

export interface ExportJob {
  id: string;
  stream_id: string;
  clip_id?: string;
  start_time: string;
  end_time: string;
  duration_seconds: number;
  format: MediaContainerFormat;
  mode: ExportMode;
  codec?: ExportCodec;
  quality?: ExportQuality;
  burn_overlay?: boolean;
  overlay_text?: string;
  status: ExportJobStatus;
  progress: number;
  output_path?: string;
  download_url?: string;
  size_bytes?: number;
  error?: string;
  created_at: string;
  completed_at?: string;
}

export const createExport = (req: ExportRequest) =>
  request<ExportJob>("/export", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(req),
  });

export const getExportJob = (id: string) => request<ExportJob>(`/export/${id}`);

export const listExports = (streamId?: string) => {
  const q = new URLSearchParams();
  if (streamId) q.set("stream_id", streamId);
  return request<ExportJob[]>(`/export?${q.toString()}`);
};

export const exportDownloadUrl = (id: string, token?: string) => {
  const tok = token || tokenProvider();
  return `${_apiBase}/export/${id}/download${tok ? `?token=${encodeURIComponent(tok)}` : ""}`;
};

/* ---------------- clip batch operations & snapshots ---------------- */

export const batchProtectClips = (clipIds: string[], protect: boolean) =>
  request<{ success: boolean; updated: number }>("/clips/batch/protect", {
    method: "POST",
    body: JSON.stringify({ clip_ids: clipIds, protected: protect }),
  });

export const batchDeleteClips = (clipIds: string[]) =>
  request<{ success: boolean; deleted: number; skipped_protected: number }>(
    "/clips/batch/delete",
    {
      method: "POST",
      body: JSON.stringify({ clip_ids: clipIds }),
    },
  );

export async function batchDownloadClips(clipIds: string[]): Promise<Blob> {
  const res = await fetch(`${_apiBase}/clips/batch/download`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ clip_ids: clipIds }),
  });
  if (!res.ok) {
    const txt = await res.text().catch(() => "");
    throw new ApiError(txt || `${res.status} ${res.statusText}`, res.status);
  }
  return await res.blob();
}

export const clipSnapshotUrl = (
  clipId: string,
  opts?: { offset?: number; format?: "png" | "jpeg"; download?: boolean },
) => {
  const q = new URLSearchParams();
  if (opts?.offset !== undefined) q.set("offset", String(opts.offset));
  if (opts?.format) q.set("format", opts.format);
  if (opts?.download) q.set("download", "1");
  const qs = q.toString();
  return `${_apiBase}/clips/${clipId}/snapshot${qs ? `?${qs}` : ""}`;
};

/* ---------------- storage metrics & retention purge ---------------- */

export interface CameraStorageStats {
  stream_id: string;
  bytes: number;
  clip_count: number;
  oldest: string;
  newest: string;
}

export interface StorageStats {
  total_bytes: number;
  total_clips: number;
  disk_total_bytes: number;
  disk_used_bytes: number;
  disk_available_bytes: number;
  write_bytes_per_day: number;
  days_remaining: number;
  threshold_alert: boolean;
  retention_active?: boolean;
  retention_days?: number;
  camera_stats?: Record<string, CameraStorageStats>;
}

export interface StoragePurgeResult {
  deleted_clips: number;
  bytes_freed: number;
  retention_summary?: {
    files_removed: number;
    bytes_freed: number;
    errors?: string[];
  };
}

export const getStorageStats = () => request<StorageStats>("/storage/stats");

export const purgeStorage = () =>
  request<StoragePurgeResult>("/storage/purge", {
    method: "POST",
  });
