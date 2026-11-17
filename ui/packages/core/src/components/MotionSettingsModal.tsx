import React, { useState, useEffect, useRef, useCallback } from "react";
import type { StreamConfig } from "../types/stream";
import type {
  RecordingStatus,
  MotionConfig,
  ExclusionZone,
  MotionEvent,
  ScheduleItem,
} from "../api/client";
import * as api from "../api/client";
import { Modal } from "./Modal";
import { Icon } from "./Icon";

export interface MotionSettingsModalProps {
  stream: StreamConfig;
  recording?: RecordingStatus | null;
  onClose: () => void;
  onConfigSaved?: () => void;
  fitMode?: "contain" | "cover";
  onToggleFit?: () => void;
  isMuted?: boolean;
  onToggleMute?: () => void;
  initialTab?: "motion" | "scheduled" | "display";
}

const DAYS_OF_WEEK = [
  { day: 1, label: "Mon" },
  { day: 2, label: "Tue" },
  { day: 3, label: "Wed" },
  { day: 4, label: "Thu" },
  { day: 5, label: "Fri" },
  { day: 6, label: "Sat" },
  { day: 0, label: "Sun" },
];

const ScheduledTab: React.FC<{ stream: StreamConfig }> = ({ stream }) => {
  const [schedules, setSchedules] = useState<ScheduleItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [success, setSuccess] = useState<string | null>(null);
  const [isAdding, setIsAdding] = useState(false);
  const [saving, setSaving] = useState(false);

  // Form state
  const [newDays, setNewDays] = useState<number[]>([1, 2, 3, 4, 5]);
  const [newStartTime, setNewStartTime] = useState("08:00");
  const [newEndTime, setNewEndTime] = useState("18:00");
  const [newSegmentSec, setNewSegmentSec] = useState(60);

  const fetchSchedules = useCallback(async () => {
    if (!stream.id) return;
    try {
      setLoading(true);
      setError(null);
      const list = await api.getSchedules(stream.id);
      setSchedules(list);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [stream.id]);

  useEffect(() => {
    void fetchSchedules();
  }, [fetchSchedules]);

  const handleToggleDay = (day: number) => {
    if (newDays.includes(day)) {
      if (newDays.length > 1) {
        setNewDays(newDays.filter((d) => d !== day));
      }
    } else {
      setNewDays([...newDays, day]);
    }
  };

  const handleToggleSchedule = async (item: ScheduleItem) => {
    try {
      setError(null);
      const updated = await api.updateSchedule({
        ...item,
        enabled: !item.enabled,
      });
      setSchedules((prev) => prev.map((s) => (s.id === item.id ? updated : s)));
      setSuccess(`Schedule ${updated.enabled ? "enabled" : "disabled"}`);
      setTimeout(() => setSuccess(null), 3000);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  const handleDeleteSchedule = async (id: string) => {
    try {
      setError(null);
      await api.deleteSchedule(id);
      setSchedules((prev) => prev.filter((s) => s.id !== id));
      setSuccess("Schedule removed");
      setTimeout(() => setSuccess(null), 3000);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  const handleCreateSchedule = async () => {
    if (!stream.id) return;
    if (!newStartTime || !newEndTime) {
      setError("Start time and end time are required");
      return;
    }
    if (newStartTime >= newEndTime) {
      setError("End time must be after start time");
      return;
    }
    try {
      setSaving(true);
      setError(null);
      const created = await api.createSchedule({
        stream_id: stream.id,
        enabled: true,
        days_of_week: newDays,
        start_time: newStartTime,
        end_time: newEndTime,
        segment_duration_seconds: newSegmentSec,
      });
      setSchedules((prev) => [...prev, created]);
      setIsAdding(false);
      setSuccess("Scheduled recording window created successfully!");
      setTimeout(() => setSuccess(null), 3000);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div style={{ display: "flex", flexDirection: "column", gap: 16 }}>
      {error && (
        <div className="oc-alert" role="alert">
          <Icon name="alert" size={16} />
          <span>{error}</span>
        </div>
      )}
      {success && (
        <div
          className="oc-alert"
          style={{
            borderColor: "var(--oc-clear)",
            color: "var(--oc-clear)",
            background: "rgba(52, 211, 153, 0.08)",
          }}
        >
          <Icon name="check" size={16} />
          <span>{success}</span>
        </div>
      )}

      {/* Header bar with Add button */}
      <div
        style={{
          display: "flex",
          alignItems: "center",
          justifyContent: "space-between",
          padding: "14px 18px",
          background: "var(--oc-bg-panel)",
          border: "1px solid var(--oc-rule)",
          borderRadius: 4,
        }}
      >
        <div>
          <div
            style={{
              fontWeight: 600,
              fontSize: 13,
              textTransform: "uppercase",
              letterSpacing: "0.05em",
            }}
          >
            Automated Recording Windows
          </div>
          <div
            style={{ fontSize: 11, color: "var(--oc-text-dim)", marginTop: 2 }}
          >
            Define weekly schedules when this camera automatically records
            footage
          </div>
        </div>
        {!isAdding && (
          <button
            type="button"
            className="oc-btn oc-btn--primary oc-btn--sm"
            onClick={() => setIsAdding(true)}
          >
            <Icon name="plus" size={14} />
            Add Window
          </button>
        )}
      </div>

      {/* Add new schedule form */}
      {isAdding && (
        <div
          className="oc-panel"
          style={{
            padding: "16px 18px",
            border: "1px solid var(--oc-border-strong)",
            display: "flex",
            flexDirection: "column",
            gap: 14,
          }}
        >
          <div
            style={{
              fontWeight: 600,
              fontSize: 12,
              textTransform: "uppercase",
              letterSpacing: "0.05em",
            }}
          >
            New Recording Window
          </div>

          <div>
            <div
              style={{
                fontSize: 11,
                color: "var(--oc-text-dim)",
                marginBottom: 6,
              }}
            >
              Active Days of the Week:
            </div>
            <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
              {DAYS_OF_WEEK.map((d) => {
                const isSelected = newDays.includes(d.day);
                return (
                  <button
                    key={d.day}
                    type="button"
                    className={`oc-btn oc-btn--xs ${isSelected ? "oc-btn--primary" : "oc-btn--outline"}`}
                    style={{ minWidth: 42 }}
                    onClick={() => handleToggleDay(d.day)}
                  >
                    {d.label}
                  </button>
                );
              })}
              <button
                type="button"
                className="oc-btn oc-btn--xs oc-btn--outline"
                onClick={() => setNewDays([1, 2, 3, 4, 5])}
                style={{ marginLeft: 8 }}
              >
                Weekdays
              </button>
              <button
                type="button"
                className="oc-btn oc-btn--xs oc-btn--outline"
                onClick={() => setNewDays([0, 1, 2, 3, 4, 5, 6])}
              >
                Every day
              </button>
            </div>
          </div>

          <div
            style={{
              display: "grid",
              gridTemplateColumns: "1fr 1fr 1fr",
              gap: 12,
            }}
          >
            <div>
              <label
                style={{
                  display: "block",
                  fontSize: 11,
                  color: "var(--oc-text-dim)",
                  marginBottom: 4,
                }}
              >
                Start Time (HH:MM)
              </label>
              <input
                type="time"
                value={newStartTime}
                onChange={(e) => setNewStartTime(e.target.value)}
                style={{
                  width: "100%",
                  height: 32,
                  padding: "4px 8px",
                  background: "var(--oc-surface)",
                  color: "var(--oc-text)",
                  border: "1px solid var(--oc-border-strong)",
                  borderRadius: 3,
                  fontFamily: "var(--oc-font-mono)",
                }}
              />
            </div>
            <div>
              <label
                style={{
                  display: "block",
                  fontSize: 11,
                  color: "var(--oc-text-dim)",
                  marginBottom: 4,
                }}
              >
                End Time (HH:MM)
              </label>
              <input
                type="time"
                value={newEndTime}
                onChange={(e) => setNewEndTime(e.target.value)}
                style={{
                  width: "100%",
                  height: 32,
                  padding: "4px 8px",
                  background: "var(--oc-surface)",
                  color: "var(--oc-text)",
                  border: "1px solid var(--oc-border-strong)",
                  borderRadius: 3,
                  fontFamily: "var(--oc-font-mono)",
                }}
              />
            </div>
            <div>
              <label
                style={{
                  display: "block",
                  fontSize: 11,
                  color: "var(--oc-text-dim)",
                  marginBottom: 4,
                }}
              >
                Segment Duration (sec)
              </label>
              <input
                type="number"
                min="10"
                max="3600"
                value={newSegmentSec}
                onChange={(e) => setNewSegmentSec(Number(e.target.value) || 60)}
                style={{
                  width: "100%",
                  height: 32,
                  padding: "4px 8px",
                  background: "var(--oc-surface)",
                  color: "var(--oc-text)",
                  border: "1px solid var(--oc-border-strong)",
                  borderRadius: 3,
                  fontFamily: "var(--oc-font-mono)",
                }}
              />
            </div>
          </div>

          <div
            style={{
              display: "flex",
              gap: 8,
              justifyContent: "flex-end",
              marginTop: 6,
            }}
          >
            <button
              type="button"
              className="oc-btn oc-btn--outline oc-btn--sm"
              onClick={() => setIsAdding(false)}
            >
              Cancel
            </button>
            <button
              type="button"
              className="oc-btn oc-btn--primary oc-btn--sm"
              disabled={saving}
              onClick={() => void handleCreateSchedule()}
            >
              <Icon name="check" size={14} />
              {saving ? "Saving..." : "Save Window"}
            </button>
          </div>
        </div>
      )}

      {/* Schedules list */}
      {loading ? (
        <div
          className="oc-panel"
          style={{
            padding: 20,
            textAlign: "center",
            color: "var(--oc-text-dim)",
          }}
        >
          Loading schedules...
        </div>
      ) : schedules.length === 0 ? (
        <div
          className="oc-panel"
          style={{
            padding: 28,
            textAlign: "center",
            display: "flex",
            flexDirection: "column",
            alignItems: "center",
            gap: 10,
          }}
        >
          <Icon name="calendar" size={28} />
          <div style={{ fontWeight: 600, fontSize: 13 }}>
            No Scheduled Recording Windows
          </div>
          <div
            style={{ fontSize: 11, color: "var(--oc-text-dim)", maxWidth: 360 }}
          >
            Scheduled recording automatically captures video during designated
            hours without requiring manual operator intervention.
          </div>
        </div>
      ) : (
        <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
          {schedules.map((sched) => {
            const dayLabels = (sched.days_of_week || [])
              .map(
                (d) =>
                  DAYS_OF_WEEK.find((item) => item.day === d)?.label ??
                  String(d),
              )
              .join(", ");
            return (
              <div
                key={sched.id}
                className="oc-panel"
                style={{
                  padding: "12px 16px",
                  display: "flex",
                  alignItems: "center",
                  justifyContent: "space-between",
                  borderLeft: sched.enabled
                    ? "3px solid var(--oc-clear)"
                    : "3px solid var(--oc-label-3)",
                }}
              >
                <div style={{ display: "flex", alignItems: "center", gap: 14 }}>
                  <span
                    className="oc-dot"
                    style={{
                      width: 8,
                      height: 8,
                      background: sched.enabled
                        ? "var(--oc-clear)"
                        : "var(--oc-label-3)",
                    }}
                  />
                  <div>
                    <div
                      style={{ display: "flex", alignItems: "center", gap: 8 }}
                    >
                      <span
                        className="oc-mono"
                        style={{ fontWeight: 700, fontSize: 14 }}
                      >
                        {sched.start_time} — {sched.end_time}
                      </span>
                      <span
                        className="oc-pill"
                        style={{
                          fontSize: 9,
                          borderColor: sched.enabled
                            ? "var(--oc-clear)"
                            : "var(--oc-rule)",
                          color: sched.enabled
                            ? "var(--oc-clear)"
                            : "var(--oc-text-dim)",
                        }}
                      >
                        {sched.enabled ? "ACTIVE" : "PAUSED"}
                      </span>
                    </div>
                    <div
                      style={{
                        fontSize: 11,
                        color: "var(--oc-text-dim)",
                        marginTop: 3,
                      }}
                    >
                      Days:{" "}
                      <span style={{ color: "var(--oc-text)" }}>
                        {dayLabels || "None"}
                      </span>
                      {sched.segment_duration_seconds && (
                        <span>
                          {" "}
                          · Segments: {sched.segment_duration_seconds}s
                        </span>
                      )}
                    </div>
                  </div>
                </div>

                <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                  <button
                    type="button"
                    className="oc-btn oc-btn--outline oc-btn--sm"
                    onClick={() => void handleToggleSchedule(sched)}
                    title={sched.enabled ? "Pause schedule" : "Enable schedule"}
                  >
                    {sched.enabled ? "Pause" : "Enable"}
                  </button>
                  <button
                    type="button"
                    className="oc-btn oc-btn--outline oc-btn--sm"
                    onClick={() => void handleDeleteSchedule(sched.id)}
                    title="Delete schedule window"
                    style={{ color: "var(--oc-target)" }}
                  >
                    <Icon name="trash" size={14} />
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
};

const DisplayAudioTab: React.FC<{
  stream: StreamConfig;
  fitMode?: "contain" | "cover";
  onToggleFit?: () => void;
  isMuted?: boolean;
  onToggleMute?: () => void;
}> = ({
  stream,
  fitMode = "cover",
  onToggleFit,
  isMuted = true,
  onToggleMute,
}) => {
  return (
    <div style={{ display: "flex", flexDirection: "column", gap: 16 }}>
      {/* Framing Section */}
      <div className="oc-panel" style={{ padding: "16px 20px" }}>
        <div
          style={{
            display: "flex",
            alignItems: "center",
            gap: 10,
            marginBottom: 12,
          }}
        >
          <Icon name="aspect-ratio" size={18} />
          <div>
            <div
              style={{
                fontWeight: 600,
                fontSize: 13,
                textTransform: "uppercase",
                letterSpacing: "0.05em",
              }}
            >
              Video Framing & Aspect Ratio
            </div>
            <div
              style={{
                fontSize: 11,
                color: "var(--oc-text-dim)",
                marginTop: 2,
              }}
            >
              Choose how the live stream scales inside the video player
            </div>
          </div>
        </div>

        <div
          style={{
            display: "grid",
            gridTemplateColumns: "repeat(2, minmax(0, 1fr))",
            gap: 12,
            width: "100%",
            boxSizing: "border-box",
          }}
        >
          <div
            role="button"
            tabIndex={0}
            style={{
              padding: "14px 16px",
              display: "flex",
              flexDirection: "column",
              alignItems: "flex-start",
              gap: 8,
              height: "auto",
              textAlign: "left",
              cursor: "pointer",
              border:
                fitMode === "contain"
                  ? "1px solid var(--oc-accent)"
                  : "1px solid var(--oc-border)",
              background:
                fitMode === "contain"
                  ? "rgba(var(--oc-accent-rgb, 59, 130, 246), 0.12)"
                  : "rgba(255, 255, 255, 0.02)",
              borderRadius: "var(--oc-radius, 4px)",
              minWidth: 0,
              boxSizing: "border-box",
              whiteSpace: "normal",
              wordBreak: "break-word",
              transition: "all var(--oc-dur-fast) var(--oc-ease)",
            }}
            onClick={() => {
              if (fitMode !== "contain" && onToggleFit) onToggleFit();
            }}
            onKeyDown={(e) => {
              if (
                (e.key === "Enter" || e.key === " ") &&
                fitMode !== "contain" &&
                onToggleFit
              ) {
                e.preventDefault();
                onToggleFit();
              }
            }}
          >
            <div
              style={{
                display: "flex",
                alignItems: "center",
                gap: 8,
                width: "100%",
                justifyContent: "space-between",
              }}
            >
              <span
                style={{
                  fontWeight: 700,
                  fontSize: 13,
                  color:
                    fitMode === "contain"
                      ? "var(--oc-accent)"
                      : "var(--oc-paper)",
                  letterSpacing: "0.04em",
                }}
              >
                CONTAIN (FIT)
              </span>
              {fitMode === "contain" && <Icon name="check" size={15} />}
            </div>
            <span
              style={{
                fontSize: 11,
                color: "var(--oc-text-dim)",
                fontWeight: "normal",
                lineHeight: 1.4,
                whiteSpace: "normal",
                wordBreak: "break-word",
              }}
            >
              Shows entire camera picture without cropping. Letterbox bars
              appear if aspect ratio differs.
            </span>
          </div>

          <div
            role="button"
            tabIndex={0}
            style={{
              padding: "14px 16px",
              display: "flex",
              flexDirection: "column",
              alignItems: "flex-start",
              gap: 8,
              height: "auto",
              textAlign: "left",
              cursor: "pointer",
              border:
                fitMode === "cover"
                  ? "1px solid var(--oc-accent)"
                  : "1px solid var(--oc-border)",
              background:
                fitMode === "cover"
                  ? "rgba(var(--oc-accent-rgb, 59, 130, 246), 0.12)"
                  : "rgba(255, 255, 255, 0.02)",
              borderRadius: "var(--oc-radius, 4px)",
              minWidth: 0,
              boxSizing: "border-box",
              whiteSpace: "normal",
              wordBreak: "break-word",
              transition: "all var(--oc-dur-fast) var(--oc-ease)",
            }}
            onClick={() => {
              if (fitMode !== "cover" && onToggleFit) onToggleFit();
            }}
            onKeyDown={(e) => {
              if (
                (e.key === "Enter" || e.key === " ") &&
                fitMode !== "cover" &&
                onToggleFit
              ) {
                e.preventDefault();
                onToggleFit();
              }
            }}
          >
            <div
              style={{
                display: "flex",
                alignItems: "center",
                gap: 8,
                width: "100%",
                justifyContent: "space-between",
              }}
            >
              <span
                style={{
                  fontWeight: 700,
                  fontSize: 13,
                  color:
                    fitMode === "cover"
                      ? "var(--oc-accent)"
                      : "var(--oc-paper)",
                  letterSpacing: "0.04em",
                }}
              >
                COVER (FILL)
              </span>
              {fitMode === "cover" && <Icon name="check" size={15} />}
            </div>
            <span
              style={{
                fontSize: 11,
                color: "var(--oc-text-dim)",
                fontWeight: "normal",
                lineHeight: 1.4,
                whiteSpace: "normal",
                wordBreak: "break-word",
              }}
            >
              Fills the entire player window edge-to-edge. Subtly crops outer
              edges to avoid letterbox bars.
            </span>
          </div>
        </div>
      </div>

      {/* Audio Section */}
      <div className="oc-panel" style={{ padding: "16px 20px" }}>
        <div
          style={{
            display: "flex",
            alignItems: "center",
            justifyContent: "space-between",
            flexWrap: "wrap",
            gap: 12,
          }}
        >
          <div style={{ display: "flex", alignItems: "center", gap: 12 }}>
            <div
              style={{
                width: 36,
                height: 36,
                borderRadius: 4,
                display: "flex",
                alignItems: "center",
                justifyContent: "center",
                background: isMuted
                  ? "rgba(255, 255, 255, 0.05)"
                  : "var(--oc-accent)",
                color: isMuted ? "var(--oc-text-dim)" : "var(--oc-on-accent)",
              }}
            >
              <Icon name={isMuted ? "volume-x" : "volume-2"} size={18} />
            </div>
            <div>
              <div
                style={{
                  fontWeight: 600,
                  fontSize: 13,
                  textTransform: "uppercase",
                  letterSpacing: "0.05em",
                }}
              >
                Live Stream Audio
              </div>
              <div
                style={{
                  fontSize: 11,
                  color: "var(--oc-text-dim)",
                  marginTop: 2,
                }}
              >
                {isMuted
                  ? "Audio playback is currently muted in browser"
                  : "Live audio stream is unmuted and active"}
              </div>
            </div>
          </div>

          <button
            type="button"
            className={`oc-btn ${isMuted ? "oc-btn--outline" : "oc-btn--primary"}`}
            onClick={onToggleMute}
            disabled={!onToggleMute}
          >
            <Icon name={isMuted ? "volume-2" : "volume-x"} size={14} />
            {isMuted ? "Unmute Audio" : "Mute Audio"}
          </button>
        </div>
      </div>

      {/* Camera Stream Info Section */}
      <div className="oc-panel" style={{ padding: "14px 20px" }}>
        <div
          style={{
            fontWeight: 600,
            fontSize: 12,
            textTransform: "uppercase",
            letterSpacing: "0.06em",
            color: "var(--oc-label-2)",
            marginBottom: 10,
          }}
        >
          Camera Connection Details
        </div>
        <div
          style={{
            display: "flex",
            flexDirection: "column",
            gap: 8,
            fontSize: 12,
          }}
        >
          <div
            style={{
              display: "flex",
              justifyContent: "space-between",
              gap: 16,
              alignItems: "center",
            }}
          >
            <span style={{ color: "var(--oc-text-dim)", flexShrink: 0 }}>
              Protocol
            </span>
            <span className="oc-mono" style={{ fontWeight: 600 }}>
              {stream.protocol}
            </span>
          </div>
          <div
            style={{
              display: "flex",
              justifyContent: "space-between",
              gap: 16,
              alignItems: "center",
            }}
          >
            <span style={{ color: "var(--oc-text-dim)", flexShrink: 0 }}>
              Stream URL
            </span>
            <span
              className="oc-url"
              style={{
                maxWidth: 380,
                textAlign: "right",
                wordBreak: "break-all",
                overflow: "hidden",
                textOverflow: "ellipsis",
              }}
            >
              {stream.url}
            </span>
          </div>
          <div
            style={{
              display: "flex",
              justifyContent: "space-between",
              gap: 16,
              alignItems: "center",
            }}
          >
            <span style={{ color: "var(--oc-text-dim)", flexShrink: 0 }}>
              Stream ID
            </span>
            <span
              className="oc-mono"
              style={{ wordBreak: "break-all", textAlign: "right" }}
            >
              {stream.id}
            </span>
          </div>
          <div
            style={{
              display: "flex",
              justifyContent: "space-between",
              gap: 16,
              alignItems: "center",
            }}
          >
            <span style={{ color: "var(--oc-text-dim)", flexShrink: 0 }}>
              Status
            </span>
            <span
              style={{
                color: stream.enabled ? "var(--oc-clear)" : "var(--oc-alert)",
                fontWeight: 600,
              }}
            >
              {stream.enabled ? "Enabled" : "Disabled"}
            </span>
          </div>
        </div>
      </div>
    </div>
  );
};

export const MotionSettingsModal: React.FC<MotionSettingsModalProps> = ({
  stream,
  recording,
  onClose,
  onConfigSaved,
  fitMode = "cover",
  onToggleFit,
  isMuted = true,
  onToggleMute,
  initialTab = "motion",
}) => {
  const [activeTab, setActiveTab] = useState<
    "motion" | "scheduled" | "display"
  >(initialTab);
  const [config, setConfig] = useState<MotionConfig | null>(null);
  const [armed, setArmed] = useState<boolean>(!!recording?.motion_armed);
  const [events, setEvents] = useState<MotionEvent[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [success, setSuccess] = useState<string | null>(null);
  const [isDrawing, setIsDrawing] = useState(false);
  const [startPoint, setStartPoint] = useState<{ x: number; y: number } | null>(
    null,
  );
  const [currentBox, setCurrentBox] = useState<{
    x: number;
    y: number;
    w: number;
    h: number;
  } | null>(null);
  const [activeMotion, setActiveMotion] = useState<boolean>(
    !!recording?.motion_active,
  );
  const [currentScore, setCurrentScore] = useState<number>(0);
  const [snapshotEpoch] = useState(() => Date.now());

  const previewRef = useRef<HTMLDivElement>(null);

  const isSupported = recording?.motion_supported !== false;
  const reason =
    recording?.motion_reason ||
    (isSupported ? "" : "Requires decodable MJPEG frames (H.264 unsupported)");

  // Load config & events
  const loadData = useCallback(async () => {
    if (!stream.id) return;
    try {
      setLoading(true);
      setError(null);
      const [cfg, evts] = await Promise.all([
        api.getMotionConfig(stream.id),
        api.getMotionEvents(stream.id),
      ]);
      setConfig(cfg);
      setEvents(evts.slice(0, 10));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  }, [stream.id]);

  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect
    void loadData();
  }, [loadData]);

  // Listen to live SSE motion events
  useEffect(() => {
    if (!stream.id) return;
    let es: EventSource | null = null;
    try {
      es = new EventSource(api.motionEventsStreamUrl(stream.id));
      es.onmessage = (ev) => {
        try {
          const data = JSON.parse(ev.data);
          if (data.stream_id === stream.id) {
            const isAct =
              data.active !== undefined
                ? !!data.active
                : data.state !== "ended";
            setActiveMotion(isAct);
            if (typeof data.score === "number") {
              setCurrentScore(data.score);
            }
            if (!isAct) {
              // Motion ended, reload recent events
              void api
                .getMotionEvents(stream.id)
                .then((evts) => setEvents(evts.slice(0, 10)));
            }
          }
        } catch {
          // ignore parse errors
        }
      };
    } catch {
      // SSE not available or network error
    }
    return () => {
      if (es) es.close();
    };
  }, [stream.id]);

  const handleToggleArm = async () => {
    if (!stream.id) return;
    try {
      setError(null);
      const next = !armed;
      await api.armMotion(stream.id, next);
      setArmed(next);
      setSuccess(next ? "Motion detection armed" : "Motion detection disarmed");
      setTimeout(() => setSuccess(null), 3000);
      if (onConfigSaved) onConfigSaved();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  const handleSaveConfig = async () => {
    if (!stream.id || !config) return;
    try {
      setSaving(true);
      setError(null);
      await api.updateMotionConfig(stream.id, config);
      setSuccess("Motion settings saved successfully");
      setTimeout(() => setSuccess(null), 3000);
      if (onConfigSaved) onConfigSaved();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setSaving(false);
    }
  };

  // Exclusion Zone Drawing on Preview
  const handleMouseDown = (e: React.MouseEvent<HTMLDivElement>) => {
    if (!previewRef.current) return;
    const rect = previewRef.current.getBoundingClientRect();
    const x = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
    const y = Math.max(0, Math.min(1, (e.clientY - rect.top) / rect.height));
    setIsDrawing(true);
    setStartPoint({ x, y });
    setCurrentBox({ x, y, w: 0, h: 0 });
  };

  const handleMouseMove = (e: React.MouseEvent<HTMLDivElement>) => {
    if (!isDrawing || !startPoint || !previewRef.current) return;
    const rect = previewRef.current.getBoundingClientRect();
    const curX = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
    const curY = Math.max(0, Math.min(1, (e.clientY - rect.top) / rect.height));
    const x = Math.min(startPoint.x, curX);
    const y = Math.min(startPoint.y, curY);
    const w = Math.abs(curX - startPoint.x);
    const h = Math.abs(curY - startPoint.y);
    setCurrentBox({ x, y, w, h });
  };

  const handleMouseUp = () => {
    if (
      isDrawing &&
      currentBox &&
      currentBox.w > 0.03 &&
      currentBox.h > 0.03 &&
      config
    ) {
      const zone: ExclusionZone = {
        id: `zone-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
        label: `Zone ${(config.exclusion_zones || []).length + 1}`,
        x: currentBox.x,
        y: currentBox.y,
        width: currentBox.w,
        height: currentBox.h,
      };
      const newZones = [...(config.exclusion_zones || []), zone];
      setConfig({ ...config, exclusion_zones: newZones });
    }
    setIsDrawing(false);
    setStartPoint(null);
    setCurrentBox(null);
  };

  const handleDeleteZone = (index: number) => {
    if (!config) return;
    const newZones = config.exclusion_zones.filter((_, i) => i !== index);
    setConfig({ ...config, exclusion_zones: newZones });
  };

  return (
    <Modal
      title={`SETTINGS · ${stream.name}`}
      eyebrow={`${stream.protocol} stream · Camera Configuration`}
      onClose={onClose}
      wide
    >
      <div style={{ display: "flex", flexDirection: "column", gap: 16 }}>
        {/* Tab Navigation */}
        <div
          className="oc-segmented"
          style={{ width: "100%", justifyContent: "stretch", marginBottom: 4 }}
        >
          <button
            type="button"
            className="oc-segmented__opt"
            aria-pressed={activeTab === "motion"}
            onClick={() => setActiveTab("motion")}
            style={{
              flex: 1,
              display: "inline-flex",
              alignItems: "center",
              justifyContent: "center",
              gap: 7,
            }}
          >
            <Icon name="motion" size={14} />
            <span>Motion Detection</span>
          </button>
          <button
            type="button"
            className="oc-segmented__opt"
            aria-pressed={activeTab === "scheduled"}
            onClick={() => setActiveTab("scheduled")}
            style={{
              flex: 1,
              display: "inline-flex",
              alignItems: "center",
              justifyContent: "center",
              gap: 7,
            }}
          >
            <Icon name="calendar" size={14} />
            <span>Scheduled Recording</span>
          </button>
          <button
            type="button"
            className="oc-segmented__opt"
            aria-pressed={activeTab === "display"}
            onClick={() => setActiveTab("display")}
            style={{
              flex: 1,
              display: "inline-flex",
              alignItems: "center",
              justifyContent: "center",
              gap: 7,
            }}
          >
            <Icon name="aspect-ratio" size={14} />
            <span>Display & Audio</span>
          </button>
        </div>

        {activeTab === "motion" && (
          <>
            {error && (
              <div className="oc-alert" role="alert">
                <Icon name="alert" size={16} />
                <span>{error}</span>
              </div>
            )}
            {success && (
              <div
                className="oc-alert"
                style={{
                  borderColor: "var(--oc-clear)",
                  color: "var(--oc-clear)",
                  background: "rgba(52, 211, 153, 0.08)",
                }}
              >
                <Icon name="check" size={16} />
                <span>{success}</span>
              </div>
            )}

            {/* Status card */}
            <div
              className="oc-panel"
              style={{
                padding: "14px 18px",
                display: "flex",
                flexDirection: "column",
                gap: 12,
                background: activeMotion
                  ? "rgba(245, 158, 11, 0.12)"
                  : armed
                    ? "rgba(52, 211, 153, 0.08)"
                    : "var(--oc-bg-panel)",
                border: activeMotion
                  ? "1px solid var(--oc-amber, #f59e0b)"
                  : armed
                    ? "1px solid var(--oc-clear)"
                    : "1px solid var(--oc-rule)",
              }}
            >
              <div
                style={{
                  display: "flex",
                  alignItems: "center",
                  justifyContent: "space-between",
                  width: "100%",
                }}
              >
                <div style={{ display: "flex", alignItems: "center", gap: 12 }}>
                  <span
                    className="oc-dot"
                    style={{
                      width: 10,
                      height: 10,
                      background: !isSupported
                        ? "var(--oc-target)"
                        : activeMotion
                          ? "var(--oc-amber, #f59e0b)"
                          : armed
                            ? "var(--oc-clear)"
                            : "var(--oc-label-3)",
                      boxShadow: activeMotion
                        ? "0 0 10px var(--oc-amber, #f59e0b)"
                        : armed
                          ? "0 0 8px var(--oc-clear)"
                          : "none",
                    }}
                  />
                  <div>
                    <div
                      style={{
                        fontWeight: 600,
                        fontSize: 13,
                        textTransform: "uppercase",
                        letterSpacing: "0.05em",
                      }}
                    >
                      {!isSupported
                        ? "Motion Detection Unsupported"
                        : activeMotion
                          ? "Motion Active (Detecting!)"
                          : armed
                            ? "Armed & Watching Stream"
                            : "Standby / Disarmed"}
                    </div>
                    <div
                      style={{
                        fontSize: 11,
                        color: "var(--oc-text-dim)",
                        marginTop: 2,
                      }}
                    >
                      {!isSupported
                        ? reason
                        : armed
                          ? "Server-side analysis running independent of viewer connections"
                          : "Click Arm to start background motion detection and recording triggers"}
                    </div>
                  </div>
                </div>

                <button
                  type="button"
                  className={`oc-btn ${armed ? "oc-btn--primary" : "oc-btn--outline"}`}
                  disabled={!isSupported}
                  onClick={() => void handleToggleArm()}
                >
                  <Icon name="motion" size={15} />
                  {armed ? "Disarm Motion" : "Arm Motion"}
                </button>
              </div>

              {/* Live Motion Activity Meter */}
              {isSupported && armed && (
                <div
                  style={{
                    paddingTop: 10,
                    borderTop: "1px solid var(--oc-rule)",
                  }}
                >
                  <div
                    style={{
                      display: "flex",
                      justifyContent: "space-between",
                      alignItems: "center",
                      fontSize: 11,
                      marginBottom: 5,
                    }}
                  >
                    <span style={{ color: "var(--oc-text-dim)" }}>
                      Live Motion Delta Score
                    </span>
                    <span
                      style={{
                        fontFamily: "var(--oc-font-mono)",
                        fontWeight: 700,
                        color: activeMotion
                          ? "var(--oc-amber, #f59e0b)"
                          : "var(--oc-clear)",
                      }}
                    >
                      {(currentScore * 100).toFixed(1)}%{" "}
                      {activeMotion ? "· TRIGGERED" : "· IDLE"}
                    </span>
                  </div>
                  <div
                    style={{
                      width: "100%",
                      height: 6,
                      background: "rgba(255, 255, 255, 0.08)",
                      borderRadius: 3,
                      overflow: "hidden",
                      position: "relative",
                    }}
                  >
                    <div
                      style={{
                        width: `${Math.min(100, Math.round(currentScore * 100))}%`,
                        height: "100%",
                        background: activeMotion
                          ? "var(--oc-amber, #f59e0b)"
                          : "var(--oc-clear)",
                        transition: "width 0.15s ease",
                      }}
                    />
                    <div
                      style={{
                        position: "absolute",
                        left: `${Math.min(100, Math.max(0, (config?.min_area ?? 0.015) * 100))}%`,
                        top: 0,
                        bottom: 0,
                        width: 2,
                        background: "#ffffff",
                        boxShadow: "0 0 4px #000",
                      }}
                      title={`Trigger threshold: ${((config?.min_area ?? 0.015) * 100).toFixed(1)}%`}
                    />
                  </div>
                </div>
              )}
            </div>

            {/* Exclusion Zone Mask Canvas */}
            <div>
              <div
                style={{
                  display: "flex",
                  justifyContent: "space-between",
                  alignItems: "center",
                  marginBottom: 6,
                }}
              >
                <span className="oc-caps">
                  Exclusion Mask & Detection Canvas
                </span>
                <span className="oc-url" style={{ fontSize: 11 }}>
                  Click and drag on the video preview below to draw an exclusion
                  zone
                </span>
              </div>

              <div
                ref={previewRef}
                onMouseDown={handleMouseDown}
                onMouseMove={handleMouseMove}
                onMouseUp={handleMouseUp}
                style={{
                  position: "relative",
                  width: "100%",
                  aspectRatio: "16 / 9",
                  background: "#0a0a0c",
                  borderRadius: 4,
                  overflow: "hidden",
                  userSelect: "none",
                  cursor: "crosshair",
                  border: "1px solid var(--oc-rule)",
                }}
              >
                <img
                  src={
                    stream.id ? api.snapshotUrl(stream.id, snapshotEpoch) : ""
                  }
                  alt={stream.name}
                  style={{
                    width: "100%",
                    height: "100%",
                    objectFit: "contain",
                    pointerEvents: "none",
                  }}
                  onError={(e) => {
                    (e.target as HTMLElement).style.display = "none";
                  }}
                />

                {/* Render configured exclusion zones */}
                {(config?.exclusion_zones || []).map((zone, idx) => (
                  <div
                    key={idx}
                    style={{
                      position: "absolute",
                      left: `${zone.x * 100}%`,
                      top: `${zone.y * 100}%`,
                      width: `${zone.width * 100}%`,
                      height: `${zone.height * 100}%`,
                      background: "rgba(239, 68, 68, 0.35)",
                      border: "2px dashed #ef4444",
                      boxSizing: "border-box",
                      display: "flex",
                      alignItems: "flex-start",
                      justifyContent: "space-between",
                      padding: 4,
                      pointerEvents: "auto",
                    }}
                  >
                    <span
                      style={{
                        fontSize: 10,
                        fontWeight: 700,
                        color: "#fff",
                        background: "#ef4444",
                        padding: "1px 4px",
                        borderRadius: 2,
                      }}
                    >
                      Zone {idx + 1}
                    </span>
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation();
                        handleDeleteZone(idx);
                      }}
                      style={{
                        background: "rgba(0,0,0,0.6)",
                        border: "none",
                        color: "#fff",
                        borderRadius: 2,
                        cursor: "pointer",
                        padding: "2px 5px",
                        fontSize: 10,
                      }}
                      title="Remove zone"
                    >
                      ✕
                    </button>
                  </div>
                ))}

                {/* Render currently drawing box */}
                {currentBox && (
                  <div
                    style={{
                      position: "absolute",
                      left: `${currentBox.x * 100}%`,
                      top: `${currentBox.y * 100}%`,
                      width: `${currentBox.w * 100}%`,
                      height: `${currentBox.h * 100}%`,
                      background: "rgba(245, 158, 11, 0.4)",
                      border: "2px dashed var(--oc-amber, #f59e0b)",
                      boxSizing: "border-box",
                      pointerEvents: "none",
                    }}
                  />
                )}
              </div>

              {(config?.exclusion_zones || []).length > 0 && (
                <div
                  style={{
                    display: "flex",
                    gap: 8,
                    flexWrap: "wrap",
                    marginTop: 8,
                  }}
                >
                  {config?.exclusion_zones.map((_, i) => (
                    <span
                      key={i}
                      className="oc-pill"
                      style={{
                        borderColor: "#ef4444",
                        color: "#ef4444",
                        display: "inline-flex",
                        alignItems: "center",
                        gap: 6,
                      }}
                    >
                      Exclusion Mask {i + 1}
                      <button
                        type="button"
                        onClick={() => handleDeleteZone(i)}
                        style={{
                          background: "none",
                          border: "none",
                          color: "inherit",
                          cursor: "pointer",
                          padding: 0,
                        }}
                      >
                        ✕
                      </button>
                    </span>
                  ))}
                </div>
              )}
            </div>

            {/* Sensitivity Tuning Sliders */}
            {config && (
              <div className="oc-panel" style={{ padding: 16 }}>
                <div className="oc-caps" style={{ marginBottom: 6 }}>
                  Sensitivity & Motion Engine Tuning
                </div>
                <div
                  style={{
                    fontSize: 11,
                    color: "var(--oc-text-dim)",
                    marginBottom: 14,
                    lineHeight: 1.4,
                  }}
                >
                  These parameters configure the backend motion detection
                  algorithm (sensitivity, trigger duration and hold decay). They
                  determine when an alert or recording is triggered; they do not
                  alter the camera&apos;s optical video picture, exposure or
                  colors.
                </div>

                <div
                  style={{
                    display: "grid",
                    gridTemplateColumns: "repeat(2, minmax(0, 1fr))",
                    gap: 16,
                  }}
                >
                  {/* Luma Delta Threshold */}
                  <div style={{ minWidth: 0 }}>
                    <div
                      style={{
                        display: "flex",
                        justifyContent: "space-between",
                        fontSize: 12,
                        marginBottom: 4,
                      }}
                    >
                      <span>Pixel Delta Threshold</span>
                      <span style={{ fontWeight: 600 }}>
                        {config.threshold}
                      </span>
                    </div>
                    <input
                      type="range"
                      min="5"
                      max="80"
                      step="1"
                      value={config.threshold}
                      onChange={(e) =>
                        setConfig({
                          ...config,
                          threshold: Number(e.target.value),
                        })
                      }
                      style={{
                        width: "100%",
                        maxWidth: "100%",
                        display: "block",
                        boxSizing: "border-box",
                      }}
                    />
                    <div
                      style={{
                        fontSize: 10,
                        color: "var(--oc-text-dim)",
                        marginTop: 4,
                        lineHeight: 1.35,
                      }}
                    >
                      Lower = more sensitive to slight brightness shifts
                      (default: 25)
                    </div>
                  </div>

                  {/* Min Area % */}
                  <div style={{ minWidth: 0 }}>
                    <div
                      style={{
                        display: "flex",
                        justifyContent: "space-between",
                        fontSize: 12,
                        marginBottom: 4,
                      }}
                    >
                      <span>Minimum Area Change</span>
                      <span style={{ fontWeight: 600 }}>
                        {(config.min_area * 100).toFixed(1)}%
                      </span>
                    </div>
                    <input
                      type="range"
                      min="0.002"
                      max="0.1"
                      step="0.002"
                      value={config.min_area}
                      onChange={(e) =>
                        setConfig({
                          ...config,
                          min_area: Number(e.target.value),
                        })
                      }
                      style={{
                        width: "100%",
                        maxWidth: "100%",
                        display: "block",
                        boxSizing: "border-box",
                      }}
                    />
                    <div
                      style={{
                        fontSize: 10,
                        color: "var(--oc-text-dim)",
                        marginTop: 4,
                        lineHeight: 1.35,
                      }}
                    >
                      Frame % that must change to count as motion (default:
                      1.5%)
                    </div>
                  </div>

                  {/* Min Duration */}
                  <div style={{ minWidth: 0 }}>
                    <div
                      style={{
                        display: "flex",
                        justifyContent: "space-between",
                        fontSize: 12,
                        marginBottom: 4,
                      }}
                    >
                      <span>Min Duration</span>
                      <span style={{ fontWeight: 600 }}>
                        {Math.round(config.min_duration / 1_000_000)} ms
                      </span>
                    </div>
                    <input
                      type="range"
                      min="50"
                      max="1500"
                      step="50"
                      value={Math.round(config.min_duration / 1_000_000)}
                      onChange={(e) =>
                        setConfig({
                          ...config,
                          min_duration: Number(e.target.value) * 1_000_000,
                        })
                      }
                      style={{
                        width: "100%",
                        maxWidth: "100%",
                        display: "block",
                        boxSizing: "border-box",
                      }}
                    />
                    <div
                      style={{
                        fontSize: 10,
                        color: "var(--oc-text-dim)",
                        marginTop: 4,
                        lineHeight: 1.35,
                      }}
                    >
                      Filter out single-frame glints & shadows (default: 200ms)
                    </div>
                  </div>

                  {/* Cooldown Hold Decay */}
                  <div style={{ minWidth: 0 }}>
                    <div
                      style={{
                        display: "flex",
                        justifyContent: "space-between",
                        fontSize: 12,
                        marginBottom: 4,
                      }}
                    >
                      <span>Hold Decay / Cooldown</span>
                      <span style={{ fontWeight: 600 }}>
                        {(config.cooldown / 1_000_000_000).toFixed(1)} s
                      </span>
                    </div>
                    <input
                      type="range"
                      min="1"
                      max="10"
                      step="0.5"
                      value={config.cooldown / 1_000_000_000}
                      onChange={(e) =>
                        setConfig({
                          ...config,
                          cooldown: Number(e.target.value) * 1_000_000_000,
                        })
                      }
                      style={{
                        width: "100%",
                        maxWidth: "100%",
                        display: "block",
                        boxSizing: "border-box",
                      }}
                    />
                    <div
                      style={{
                        fontSize: 10,
                        color: "var(--oc-text-dim)",
                        marginTop: 4,
                        lineHeight: 1.35,
                      }}
                    >
                      Decay window after motion stops before resetting (default:
                      3.5s)
                    </div>
                  </div>
                </div>

                <div
                  style={{
                    display: "flex",
                    justifyContent: "flex-end",
                    marginTop: 16,
                  }}
                >
                  <button
                    type="button"
                    className="oc-btn oc-btn--primary"
                    disabled={saving || !isSupported}
                    onClick={() => void handleSaveConfig()}
                  >
                    {saving ? "Saving..." : "Apply Motion Settings"}
                  </button>
                </div>
              </div>
            )}

            {/* Recent Events */}
            <div>
              <div
                style={{
                  display: "flex",
                  justifyContent: "space-between",
                  alignItems: "center",
                  marginBottom: 6,
                }}
              >
                <span className="oc-caps">Recent Motion Events</span>
                <button
                  type="button"
                  className="oc-btn oc-btn--outline oc-btn--sm"
                  onClick={() => void loadData()}
                  disabled={loading}
                >
                  Refresh Events
                </button>
              </div>

              {events.length === 0 ? (
                <div
                  className="oc-panel"
                  style={{
                    padding: 16,
                    textAlign: "center",
                    color: "var(--oc-label-3)",
                    fontSize: 12,
                  }}
                >
                  No motion events recorded yet for this camera.
                </div>
              ) : (
                <div
                  style={{
                    maxHeight: 180,
                    overflowY: "auto",
                    border: "1px solid var(--oc-rule)",
                    borderRadius: 4,
                  }}
                >
                  <table
                    className="oc-table"
                    style={{ width: "100%", fontSize: 12 }}
                  >
                    <thead>
                      <tr>
                        <th>Start Time</th>
                        <th>Duration</th>
                        <th>Peak Score</th>
                        <th>Clip</th>
                      </tr>
                    </thead>
                    <tbody>
                      {events.map((evt) => {
                        const st = new Date(evt.start_time);
                        const et = new Date(evt.end_time);
                        const durSec = (
                          (et.getTime() - st.getTime()) /
                          1000
                        ).toFixed(1);
                        return (
                          <tr key={evt.id}>
                            <td>{st.toLocaleTimeString()}</td>
                            <td>{durSec}s</td>
                            <td>
                              <div
                                style={{
                                  display: "flex",
                                  alignItems: "center",
                                  gap: 6,
                                }}
                              >
                                <div
                                  style={{
                                    width: 40,
                                    height: 5,
                                    background: "var(--oc-rule)",
                                    borderRadius: 3,
                                    overflow: "hidden",
                                  }}
                                >
                                  <div
                                    style={{
                                      width: `${Math.min(100, Math.round(evt.peak_score * 100))}%`,
                                      height: "100%",
                                      background: "var(--oc-amber, #f59e0b)",
                                    }}
                                  />
                                </div>
                                <span>
                                  {(evt.peak_score * 100).toFixed(0)}%
                                </span>
                              </div>
                            </td>
                            <td>
                              {evt.clip_id ? (
                                <span
                                  className="oc-pill"
                                  style={{
                                    borderColor: "var(--oc-target)",
                                    color: "var(--oc-target)",
                                  }}
                                >
                                  REC
                                </span>
                              ) : (
                                <span className="oc-url">—</span>
                              )}
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          </>
        )}

        {activeTab === "scheduled" && <ScheduledTab stream={stream} />}

        {activeTab === "display" && (
          <DisplayAudioTab
            stream={stream}
            fitMode={fitMode}
            onToggleFit={onToggleFit}
            isMuted={isMuted}
            onToggleMute={onToggleMute}
          />
        )}
      </div>
    </Modal>
  );
};

export const CameraSettingsModal = MotionSettingsModal;
