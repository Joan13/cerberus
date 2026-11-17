import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { StreamConfig, RestreamStatus } from "../types/stream";
import * as api from "./client";
import type {
  RecordingStatus,
  IngestStatus,
  RecordingMode,
  Clip,
} from "./client";

export interface CerberusData {
  streams: StreamConfig[];
  restreams: Record<string, RestreamStatus>;
  recordings: Record<string, RecordingStatus>;
  ingest: Record<string, IngestStatus>;
  clips: Clip[];
  loading: boolean;
  error: string | null;
  online: boolean;
  refresh: () => Promise<void>;
  addStream: (cfg: Partial<StreamConfig>) => Promise<void>;
  editStream: (id: string, cfg: Partial<StreamConfig>) => Promise<void>;
  removeStream: (id: string, purgeStorage?: boolean) => Promise<void>;
  toggleStream: (id: string) => Promise<void>;
  setRecording: (
    id: string,
    mode: RecordingMode,
    action: "start" | "stop",
  ) => Promise<void>;
  takeSnapshot: (id: string) => Promise<void>;
  disconnectPeer: (streamId: string, clientId: string) => Promise<void>;
  snapshotEpoch: number;
  isVisible: boolean;
}

const byStreamId = <T extends { stream_id: string }>(
  list: T[],
): Record<string, T> =>
  list.reduce<Record<string, T>>((acc, item) => {
    acc[item.stream_id] = item;
    return acc;
  }, {});

/**
 * Single source of truth for everything the UI shows. Every mutation goes to
 * cerberus-server and is followed by a reload, so what is on screen is what the
 * server actually holds rather than optimistic local state that a refresh undoes.
 */
export function useCerberus(pollMs = 5000, enabled = true): CerberusData {
  const [streams, setStreams] = useState<StreamConfig[]>([]);
  const [restreams, setRestreams] = useState<Record<string, RestreamStatus>>(
    {},
  );
  const [recordings, setRecordings] = useState<Record<string, RecordingStatus>>(
    {},
  );
  const [ingest, setIngest] = useState<Record<string, IngestStatus>>({});
  const [clips, setClips] = useState<Clip[]>([]);
  const [loading, setLoading] = useState(enabled);
  const [error, setError] = useState<string | null>(null);
  const [online, setOnline] = useState(false);
  const [snapshotEpoch, setSnapshotEpoch] = useState(() => Date.now());
  const [isVisible, setIsVisible] = useState<boolean>(() =>
    typeof document !== "undefined"
      ? document.visibilityState === "visible"
      : true,
  );

  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const refresh = useCallback(async () => {
    if (!enabled) return;
    try {
      const [s, r, rec, ing, cl] = await Promise.all([
        api.listStreams(),
        api.listRestreams().catch(() => [] as RestreamStatus[]),
        api.listRecordings().catch(() => [] as RecordingStatus[]),
        api.listIngest().catch(() => [] as IngestStatus[]),
        api.listClips().catch(() => [] as Clip[]),
      ]);
      if (!mounted.current) return;
      setStreams(s);
      setRestreams(byStreamId(r));
      setRecordings(byStreamId(rec));
      setIngest(byStreamId(ing));
      setClips(cl);
      setOnline(true);
      setError(null);
    } catch (e) {
      if (!mounted.current) return;
      setOnline(false);
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      if (mounted.current) setLoading(false);
    }
  }, [enabled]);

  // EMB-03: Suspend polling when tab is hidden, resume immediately on visibility
  useEffect(() => {
    if (typeof document === "undefined") return;
    const handleVisibilityChange = () => {
      const visible = document.visibilityState === "visible";
      setIsVisible(visible);
      if (visible) {
        void refresh();
      }
    };
    document.addEventListener("visibilitychange", handleVisibilityChange);
    return () => {
      document.removeEventListener("visibilitychange", handleVisibilityChange);
    };
  }, [refresh]);

  useEffect(() => {
    // Fetching on mount is the "subscribe to an external system" case the rule
    // exists to allow: every setState below lands after an await, so it cannot
    // cascade renders synchronously.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    void refresh();
    if (!enabled || pollMs <= 0 || !isVisible) return;
    const t = window.setInterval(() => void refresh(), pollMs);
    return () => window.clearInterval(t);
  }, [refresh, pollMs, enabled, isVisible]);

  // A mutation that fails must surface, not vanish: the caller re-throws so the
  // dialog stays open and the operator sees why.
  const mutate = useCallback(
    async (fn: () => Promise<unknown>) => {
      try {
        await fn();
        setError(null);
      } catch (e) {
        const msg = e instanceof Error ? e.message : String(e);
        setError(msg);
        throw e;
      } finally {
        await refresh();
      }
    },
    [refresh],
  );

  return useMemo<CerberusData>(
    () => ({
      streams,
      restreams,
      recordings,
      ingest,
      clips,
      loading,
      error,
      online,
      snapshotEpoch,
      isVisible,
      refresh,
      addStream: (cfg) => mutate(() => api.createStream(cfg)),
      editStream: (id, cfg) => mutate(() => api.updateStream(id, cfg)),
      removeStream: (id, purgeStorage) =>
        mutate(() => api.deleteStream(id, purgeStorage)),
      toggleStream: (id) => mutate(() => api.toggleStream(id)),
      setRecording: (id, mode, action) =>
        mutate(async () => {
          // Immediate optimistic UI response for both start and stop across all modes (manual, motion, continuous, scheduled)
          setRecordings((prev) => {
            const curr = prev[id] ?? {
              stream_id: id,
              recording: false,
              motion_armed: false,
              motion_active: false,
              motion_supported: true,
            };
            const updated: RecordingStatus =
              action === "stop"
                ? {
                    ...curr,
                    recording: mode === "motion" ? curr.recording : false,
                    mode:
                      mode === "motion"
                        ? curr.recording
                          ? curr.mode
                          : undefined
                        : undefined,
                    motion_armed: mode === "motion" ? false : curr.motion_armed,
                  }
                : {
                    ...curr,
                    recording: mode !== "motion" ? true : curr.recording,
                    mode: mode,
                    motion_armed: mode === "motion" ? true : curr.motion_armed,
                  };
            const next = { ...prev, [id]: updated };
            if (curr.stream_id && curr.stream_id !== id) {
              next[curr.stream_id] = updated;
            }
            return next;
          });
          const res = await api.setRecording(id, mode, action);
          setRecordings((prev) => {
            const next = { ...prev, [id]: res };
            if (res.stream_id && res.stream_id !== id) {
              next[res.stream_id] = res;
            }
            return next;
          });
          return res;
        }),
      takeSnapshot: async (id) => {
        await mutate(() => api.takeSnapshot(id));
        // Force every <img> pointed at the still endpoint to refetch.
        setSnapshotEpoch(Date.now());
      },
      disconnectPeer: (streamId, clientId) =>
        mutate(() => api.disconnectClient(streamId, clientId)),
    }),
    [
      streams,
      restreams,
      recordings,
      ingest,
      clips,
      loading,
      error,
      online,
      snapshotEpoch,
      isVisible,
      refresh,
      mutate,
    ],
  );
}
