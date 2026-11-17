import React from "react";
import type { StreamConfig, RestreamStatus } from "../types/stream";
import type { RecordingStatus, IngestStatus } from "../api/client";
import { Icon } from "./Icon";

export interface StreamCardProps {
  stream: StreamConfig;
  restream?: RestreamStatus | null;
  recording?: RecordingStatus | null;
  ingest?: IngestStatus | null;
  isBusyRecord?: boolean;
  isBusySnapshot?: boolean;
  onEdit?: (stream: StreamConfig) => void;
  onDelete?: (stream: StreamConfig) => void;
  onToggle?: (stream: StreamConfig) => void;
  onMotionSettings?: (stream: StreamConfig) => void;
  onTimeline?: (stream: StreamConfig) => void;
  onRecord?: (stream: StreamConfig) => void;
  onSnapshot?: (stream: StreamConfig) => void;
}

export const StreamCard: React.FC<StreamCardProps> = ({
  stream,
  restream,
  recording,
  ingest,
  isBusyRecord,
  isBusySnapshot,
  onEdit,
  onDelete,
  onToggle,
  onMotionSettings,
  onTimeline,
  onRecord,
  onSnapshot,
}) => {
  const isUnauthorized =
    ingest?.state === "unauthorized" ||
    (!!restream?.upstream_error &&
      /401|unauthor|credential|forbidden/i.test(restream.upstream_error));
  const down =
    !stream.enabled ||
    (ingest
      ? ingest.state !== "connected"
      : restream && !restream.upstream_active);
  const isActive = stream.enabled && !down;

  const dot = !stream.enabled
    ? "var(--oc-label-3)"
    : down
      ? "var(--oc-target)"
      : "var(--oc-clear)";
  const state = !stream.enabled
    ? "Disabled"
    : isUnauthorized
      ? "Unauthorized"
      : down
        ? "No signal"
        : "Connected";

  const inactiveMsg = !stream.enabled
    ? "Camera is disabled"
    : "Camera has no signal";

  return (
    <div
      className="oc-panel"
      style={{ display: "flex", flexDirection: "column" }}
    >
      <div className="oc-panel__head">
        <div
          style={{ display: "flex", alignItems: "center", gap: 9, minWidth: 0 }}
        >
          <span
            className="oc-dot"
            style={{ width: 8, height: 8, background: dot }}
          />
          <span className="oc-name">{stream.name}</span>
        </div>
        <span className="oc-pill">{stream.protocol}</span>
      </div>

      <div
        style={{
          padding: "14px 18px",
          display: "flex",
          flexDirection: "column",
          gap: 10,
          flex: 1,
        }}
      >
        <div>
          <div className="oc-caps" style={{ marginBottom: 4 }}>
            Source
          </div>
          <div className="oc-url">{stream.url}</div>
        </div>

        {restream && (
          <div>
            <div className="oc-caps" style={{ marginBottom: 4 }}>
              Restream
            </div>
            <div className="oc-url">
              :{restream.port}
              {restream.slug} · {restream.active_clients?.length ?? 0} peers
            </div>
          </div>
        )}

        <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
          <span className="oc-pill">{state}</span>
          {recording?.recording && (
            <span
              className="oc-pill"
              style={{
                borderColor: "var(--oc-target)",
                color: "var(--oc-target)",
              }}
            >
              REC {recording.mode}
            </span>
          )}
          {(stream.tags ?? []).map((t) => (
            <span key={t} className="oc-tag">
              {t}
            </span>
          ))}
        </div>
      </div>

      <div
        style={{
          display: "flex",
          gap: 6,
          padding: "12px 18px",
          borderTop: "1px solid var(--oc-rule)",
          justifyContent: "flex-end",
        }}
      >
        {onToggle && (
          <button
            type="button"
            className="oc-btn oc-btn--outline oc-btn--sm"
            onClick={() => onToggle(stream)}
          >
            {stream.enabled ? "Disable" : "Enable"}
          </button>
        )}
        {onSnapshot && (
          <button
            type="button"
            className="oc-icon-btn"
            aria-label={`Take snapshot of ${stream.name}`}
            title={!isActive ? inactiveMsg : "Take snapshot"}
            disabled={!isActive || isBusySnapshot}
            onClick={() => onSnapshot(stream)}
          >
            <Icon name="camera" size={16} />
          </button>
        )}
        {onRecord && (
          <button
            type="button"
            className={`oc-icon-btn${recording?.recording ? " is-on" : ""}`}
            aria-label={
              recording?.recording
                ? `Stop recording ${stream.name}`
                : `Record ${stream.name}`
            }
            title={
              !isActive
                ? inactiveMsg
                : recording?.recording
                  ? "Stop recording"
                  : "Start manual recording"
            }
            disabled={!isActive || isBusyRecord}
            onClick={() => onRecord(stream)}
          >
            <Icon name="record" size={16} />
          </button>
        )}
        {onMotionSettings && (
          <button
            type="button"
            className="oc-icon-btn"
            aria-label={`Motion settings for ${stream.name}`}
            title={
              !isActive ? inactiveMsg : "Motion settings & exclusion zones"
            }
            disabled={!isActive}
            onClick={() => onMotionSettings(stream)}
          >
            <Icon name="motion" size={16} />
          </button>
        )}
        {onTimeline && (
          <button
            type="button"
            className="oc-icon-btn"
            aria-label={`Timeline for ${stream.name}`}
            title="View event timeline"
            onClick={() => onTimeline(stream)}
          >
            <Icon name="timeline" size={16} />
          </button>
        )}
        {onEdit && (
          <button
            type="button"
            className="oc-icon-btn"
            aria-label={`Edit ${stream.name}`}
            onClick={() => onEdit(stream)}
          >
            <Icon name="edit" size={16} />
          </button>
        )}
        {onDelete && (
          <button
            type="button"
            className="oc-icon-btn"
            aria-label={`Delete ${stream.name}`}
            onClick={() => onDelete(stream)}
          >
            <Icon name="trash" size={16} />
          </button>
        )}
      </div>
    </div>
  );
};
