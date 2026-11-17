import React, { useMemo, useState } from "react";
import type { StreamConfig } from "../types/stream";
import type { CerberusData } from "../api/useCerberus";
import { useCerberus } from "../api/useCerberus";
import { Icon } from "./Icon";
import { StreamCard } from "./StreamCard";
import { AddEditStreamModal } from "./AddEditStreamModal";
import { DeleteStreamModal } from "./DeleteStreamModal";
import { ImportExportModal } from "./ImportExportModal";
import { OnvifDiscoveryModal } from "./OnvifDiscoveryModal";
import { MotionSettingsModal } from "./MotionSettingsModal";

export interface StreamManagerProps {
  /** Share the shell's connection; omitted, the manager opens its own. */
  data?: CerberusData;
  onNavigateTimeline?: (cameraId: string) => void;
}

type Dialog =
  | { kind: "add" }
  | { kind: "edit"; stream: StreamConfig }
  | { kind: "delete"; stream: StreamConfig }
  | { kind: "motion"; stream: StreamConfig }
  | { kind: "io" }
  | { kind: "onvif" }
  | null;

export const StreamManager: React.FC<StreamManagerProps> = ({
  data,
  onNavigateTimeline,
}) => {
  const own = useCerberus(5000, !data);
  const store = data ?? own;

  const [dialog, setDialog] = useState<Dialog>(null);
  const [query, setQuery] = useState("");
  const [tag, setTag] = useState("all");
  const [view, setView] = useState<"table" | "cards">("table");
  const [busyId, setBusyId] = useState<string | null>(null);
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const tags = useMemo(() => {
    const set = new Set<string>();
    store.streams.forEach((s) => (s.tags ?? []).forEach((t) => set.add(t)));
    return Array.from(set).sort();
  }, [store.streams]);

  const rows = useMemo(() => {
    const q = query.trim().toLowerCase();
    return store.streams.filter((s) => {
      if (tag !== "all" && !(s.tags ?? []).includes(tag)) return false;
      if (!q) return true;
      return (
        s.name.toLowerCase().includes(q) ||
        s.url.toLowerCase().includes(q) ||
        (s.tags ?? []).some((t) => t.toLowerCase().includes(q))
      );
    });
  }, [store.streams, query, tag]);

  const toggle = async (s: StreamConfig) => {
    setBusyId(s.id ?? null);
    try {
      await store.toggleStream(s.id!);
    } catch {
      // surfaced by the banner
    } finally {
      setBusyId(null);
    }
  };

  const handleToggleRecord = async (s: StreamConfig) => {
    if (!s.id) return;
    const isRec = store.recordings[s.id]?.recording;
    setBusyId(`rec-${s.id}`);
    try {
      await store.setRecording(s.id, "manual", isRec ? "stop" : "start");
    } catch {
      // surfaced by the banner
    } finally {
      setBusyId(null);
    }
  };

  const handleTakeSnapshot = async (id: string) => {
    setBusyId(`snap-${id}`);
    try {
      await store.takeSnapshot(id);
    } catch {
      // surfaced by the banner
    } finally {
      setBusyId(null);
    }
  };

  const stateOf = (s: StreamConfig) => {
    const rs = store.restreams[s.id ?? ""];
    const ing = store.ingest[s.id ?? ""];
    if (!s.enabled)
      return { label: "Disabled", color: "var(--oc-label-3)", active: false };
    if (ing && (ing.state === "unauthorized" || ing.state !== "connected")) {
      return {
        label: ing.state === "unauthorized" ? "Unauthorized" : "No signal",
        color: "var(--oc-target)",
        active: false,
      };
    }
    if (rs && !rs.upstream_active)
      return { label: "No signal", color: "var(--oc-target)", active: false };
    return { label: "Connected", color: "var(--oc-clear)", active: true };
  };

  return (
    <div>
      {store.error && (
        <div className="oc-alert" role="alert">
          <Icon name="alert" size={16} />
          <span>{store.error}</span>
          <button
            type="button"
            className="oc-btn oc-btn--outline oc-btn--sm"
            onClick={() => void store.refresh()}
          >
            Retry
          </button>
        </div>
      )}

      <div className="oc-toolbar">
        <div className="oc-search">
          <Icon name="search" size={15} />
          <input
            className="oc-input"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search cameras"
            aria-label="Search cameras"
          />
        </div>

        <select
          className="oc-select"
          style={{ width: "auto", minWidth: 140 }}
          value={tag}
          onChange={(e) => setTag(e.target.value)}
          aria-label="Filter by tag"
        >
          <option value="all">All tags</option>
          {tags.map((t) => (
            <option key={t} value={t}>
              {t}
            </option>
          ))}
        </select>

        <div className="oc-segmented" role="group" aria-label="Layout">
          {(["table", "cards"] as const).map((v) => (
            <button
              key={v}
              type="button"
              className="oc-segmented__opt"
              aria-pressed={view === v}
              onClick={() => setView(v)}
            >
              {v === "table" ? "Table" : "Cards"}
            </button>
          ))}
        </div>

        <div className="oc-toolbar__spacer" />

        <button
          type="button"
          className="oc-btn oc-btn--outline oc-btn--sm"
          onClick={() => setDialog({ kind: "onvif" })}
        >
          <Icon name="search-devices" size={14} />
          Discover
        </button>
        <button
          type="button"
          className="oc-btn oc-btn--outline oc-btn--sm"
          onClick={() => setDialog({ kind: "io" })}
        >
          <Icon name="upload" size={14} />
          Import / Export
        </button>
        <button
          type="button"
          className="oc-btn oc-btn--primary oc-btn--sm"
          onClick={() => setDialog({ kind: "add" })}
        >
          <Icon name="plus" size={14} />
          Add camera
        </button>
      </div>

      {rows.length === 0 ? (
        <div className="oc-empty">
          <div className="oc-caps" style={{ marginBottom: 6 }}>
            {store.loading
              ? "Loading cameras"
              : store.streams.length === 0
                ? "No cameras configured"
                : "Nothing matches"}
          </div>
          <div style={{ fontSize: 13 }}>
            {store.streams.length === 0
              ? "Add a camera by URL, or run ONVIF discovery to find devices on this network."
              : "Clear the search or tag filter to see the rest."}
          </div>
        </div>
      ) : view === "cards" ? (
        <div
          style={{
            display: "grid",
            gridTemplateColumns: "repeat(auto-fill, minmax(320px, 1fr))",
            gap: 14,
          }}
        >
          {rows.map((s) => (
            <StreamCard
              key={s.id}
              stream={s}
              restream={store.restreams[s.id ?? ""]}
              recording={store.recordings[s.id ?? ""]}
              ingest={store.ingest[s.id ?? ""]}
              isBusyRecord={busyId === `rec-${s.id}`}
              isBusySnapshot={busyId === `snap-${s.id}`}
              onRecord={handleToggleRecord}
              onSnapshot={(st) => st.id && handleTakeSnapshot(st.id)}
              onEdit={(st) => setDialog({ kind: "edit", stream: st })}
              onDelete={(st) => setDialog({ kind: "delete", stream: st })}
              onMotionSettings={(st) =>
                setDialog({ kind: "motion", stream: st })
              }
              onTimeline={
                onNavigateTimeline
                  ? (st) => onNavigateTimeline(st.id!)
                  : undefined
              }
              onToggle={toggle}
            />
          ))}
        </div>
      ) : (
        <div className="oc-panel oc-table-wrap">
          <table className="oc-table">
            <thead>
              <tr>
                <th>Camera</th>
                <th>Protocol</th>
                <th>Source</th>
                <th>Link</th>
                <th>State</th>
                <th style={{ textAlign: "right" }}>Actions</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((s) => {
                const st = stateOf(s);
                const rs = store.restreams[s.id ?? ""];
                const rec = store.recordings[s.id ?? ""];
                return (
                  <tr key={s.id}>
                    <td>
                      <div className="oc-name">{s.name}</div>
                      <div
                        style={{
                          display: "flex",
                          gap: 5,
                          marginTop: 5,
                          flexWrap: "wrap",
                        }}
                      >
                        {(s.tags ?? []).map((t) => (
                          <span key={t} className="oc-tag">
                            {t}
                          </span>
                        ))}
                      </div>
                    </td>
                    <td>
                      <span className="oc-pill">{s.protocol}</span>
                    </td>
                    <td style={{ maxWidth: 260 }}>
                      <span className="oc-url">{s.url}</span>
                    </td>
                    <td>
                      {rs ? (
                        <div>
                          <button
                            type="button"
                            className="oc-btn oc-btn--outline oc-btn--xs"
                            onClick={() => {
                              const url = `${window.location.protocol}//${window.location.hostname || "localhost"}:8080/api/v1/streams/${rs.stream_id}/live.mjpeg`;
                              navigator.clipboard?.writeText(url);
                              setCopiedId(rs.stream_id);
                              setTimeout(() => setCopiedId(null), 2000);
                            }}
                            title="Copy restream link"
                            style={{
                              padding: "2px 8px",
                              fontSize: 11,
                              display: "inline-flex",
                              alignItems: "center",
                              gap: 5,
                            }}
                          >
                            <Icon
                              name={
                                copiedId === rs.stream_id ? "check" : "share"
                              }
                              size={12}
                            />
                            <span>
                              {copiedId === rs.stream_id
                                ? "Copied!"
                                : "Copy Link"}
                            </span>
                          </button>
                          <div
                            style={{
                              fontSize: 11,
                              color: "var(--oc-text-dim)",
                              marginTop: 4,
                            }}
                          >
                            {rs.active_clients?.length ?? 0} active peer(s)
                          </div>
                        </div>
                      ) : (
                        <span style={{ color: "var(--oc-text-dim)" }}>—</span>
                      )}
                    </td>
                    <td>
                      <span
                        style={{
                          display: "flex",
                          alignItems: "center",
                          gap: 7,
                        }}
                      >
                        <span
                          className="oc-dot"
                          style={{ width: 7, height: 7, background: st.color }}
                        />
                        {st.label}
                      </span>
                      {rec?.recording && (
                        <span
                          className="oc-pill"
                          style={{
                            marginTop: 6,
                            borderColor: "var(--oc-target)",
                            color: "var(--oc-target)",
                          }}
                        >
                          REC {rec.mode}
                        </span>
                      )}
                    </td>
                    <td>
                      <div className="oc-table__actions">
                        <button
                          type="button"
                          className="oc-btn oc-btn--outline oc-btn--sm"
                          onClick={() => toggle(s)}
                          disabled={busyId === s.id}
                        >
                          {s.enabled ? "Disable" : "Enable"}
                        </button>
                        <button
                          type="button"
                          className="oc-icon-btn"
                          aria-label={`Take snapshot of ${s.name}`}
                          title={
                            !st.active
                              ? !s.enabled
                                ? "Camera is disabled"
                                : "Camera has no signal"
                              : "Take snapshot"
                          }
                          disabled={!st.active || busyId === `snap-${s.id}`}
                          onClick={() => s.id && handleTakeSnapshot(s.id)}
                        >
                          <Icon name="camera" size={16} />
                        </button>
                        <button
                          type="button"
                          className={`oc-icon-btn${rec?.recording ? " is-on" : ""}`}
                          aria-label={
                            rec?.recording
                              ? `Stop recording ${s.name}`
                              : `Record ${s.name}`
                          }
                          title={
                            !st.active
                              ? !s.enabled
                                ? "Camera is disabled"
                                : "Camera has no signal"
                              : rec?.recording
                                ? "Stop recording"
                                : "Start manual recording"
                          }
                          disabled={!st.active || busyId === `rec-${s.id}`}
                          onClick={() => handleToggleRecord(s)}
                        >
                          <Icon name="record" size={16} />
                        </button>
                        <button
                          type="button"
                          className="oc-icon-btn"
                          aria-label={`Motion settings for ${s.name}`}
                          title={
                            !st.active
                              ? !s.enabled
                                ? "Camera is disabled"
                                : "Camera has no signal"
                              : "Motion detection & exclusion zones"
                          }
                          disabled={!st.active}
                          onClick={() =>
                            setDialog({ kind: "motion", stream: s })
                          }
                        >
                          <Icon name="motion" size={16} />
                        </button>
                        {onNavigateTimeline && (
                          <button
                            type="button"
                            className="oc-icon-btn"
                            aria-label={`Timeline for ${s.name}`}
                            title="View event timeline"
                            onClick={() => onNavigateTimeline(s.id!)}
                          >
                            <Icon name="timeline" size={16} />
                          </button>
                        )}
                        <button
                          type="button"
                          className="oc-icon-btn"
                          aria-label={`Edit ${s.name}`}
                          onClick={() => setDialog({ kind: "edit", stream: s })}
                        >
                          <Icon name="edit" size={16} />
                        </button>
                        <button
                          type="button"
                          className="oc-icon-btn"
                          aria-label={`Delete ${s.name}`}
                          onClick={() =>
                            setDialog({ kind: "delete", stream: s })
                          }
                        >
                          <Icon name="trash" size={16} />
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {(dialog?.kind === "add" || dialog?.kind === "edit") && (
        <AddEditStreamModal
          stream={dialog.kind === "edit" ? dialog.stream : null}
          onClose={() => setDialog(null)}
          onSave={(cfg) =>
            dialog.kind === "edit"
              ? store.editStream(dialog.stream.id!, cfg)
              : store.addStream(cfg)
          }
        />
      )}

      {dialog?.kind === "delete" && (
        <DeleteStreamModal
          stream={dialog.stream}
          onClose={() => setDialog(null)}
          onConfirm={(purge) => store.removeStream(dialog.stream.id!, purge)}
        />
      )}

      {dialog?.kind === "io" && (
        <ImportExportModal
          onClose={() => setDialog(null)}
          onDone={() => void store.refresh()}
        />
      )}

      {dialog?.kind === "onvif" && (
        <OnvifDiscoveryModal
          onClose={() => setDialog(null)}
          onAdd={store.addStream}
        />
      )}

      {dialog?.kind === "motion" && (
        <MotionSettingsModal
          stream={dialog.stream}
          recording={store.recordings[dialog.stream.id ?? ""]}
          onClose={() => setDialog(null)}
          onConfigSaved={() => void store.refresh()}
        />
      )}
    </div>
  );
};
