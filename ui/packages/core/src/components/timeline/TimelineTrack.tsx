import React, { useRef, useCallback } from "react";
import type { TimelineItem, RecordingStatus } from "../../api/client";
import type { StreamConfig } from "../../types/stream";
import type { ZoomRange } from "./types";
export type { ZoomRange };

interface TimelineTrackProps {
  items: TimelineItem[];
  cameras: StreamConfig[];
  selectedCameraId?: string | null;
  windowStart: Date;
  windowEnd: Date;
  currentTime: Date;
  onSeekTime: (time: Date) => void;
  onHoverItem: (item: TimelineItem | null, x: number, y: number) => void;
  isMultiCamera?: boolean;
  onSelectCamera?: (cameraId: string) => void;
  trimRange?: { inTime: Date; outTime: Date } | null;
  onChangeTrimRange?: (range: { inTime: Date; outTime: Date }) => void;
  recordings?: Record<string, RecordingStatus>;
}

export const TimelineTrack: React.FC<TimelineTrackProps> = ({
  items,
  cameras,
  selectedCameraId,
  windowStart,
  windowEnd,
  currentTime,
  onSeekTime,
  onHoverItem,
  isMultiCamera = false,
  onSelectCamera,
  trimRange = null,
  onChangeTrimRange,
  recordings,
}) => {
  const trackRef = useRef<HTMLDivElement>(null);
  const isDraggingRef = useRef<boolean>(false);

  const totalMs = windowEnd.getTime() - windowStart.getTime();

  // Convert time to percentage on track
  const timeToPercent = useCallback(
    (t: Date | number) => {
      const ms = typeof t === "number" ? t : t.getTime();
      const p = ((ms - windowStart.getTime()) / totalMs) * 100;
      return Math.max(0, Math.min(100, p));
    },
    [windowStart, totalMs],
  );

  // Convert clientX to Date
  const clientXToTime = useCallback(
    (clientX: number) => {
      if (!trackRef.current) return new Date();
      const rect = trackRef.current.getBoundingClientRect();
      const x = Math.max(0, Math.min(rect.width, clientX - rect.left));
      const fraction = x / rect.width;
      return new Date(windowStart.getTime() + fraction * totalMs);
    },
    [windowStart, totalMs],
  );

  const handleMouseDown = (e: React.MouseEvent) => {
    isDraggingRef.current = true;
    const t = clientXToTime(e.clientX);
    onSeekTime(t);

    const handleMouseMove = (ev: MouseEvent) => {
      if (isDraggingRef.current) {
        onSeekTime(clientXToTime(ev.clientX));
      }
    };

    const handleMouseUp = () => {
      isDraggingRef.current = false;
      window.removeEventListener("mousemove", handleMouseMove);
      window.removeEventListener("mouseup", handleMouseUp);
    };

    window.addEventListener("mousemove", handleMouseMove);
    window.addEventListener("mouseup", handleMouseUp);
  };

  // Generate ruler ticks (every N intervals depending on totalMs)
  const ticks = React.useMemo(() => {
    const list: { time: Date; label: string; percent: number }[] = [];
    const count = 8;
    const step = totalMs / count;

    for (let i = 0; i <= count; i++) {
      const tickMs = windowStart.getTime() + i * step;
      const d = new Date(tickMs);
      const percent = (i / count) * 100;

      const label =
        totalMs > 24 * 60 * 60 * 1000
          ? `${d.getMonth() + 1}/${d.getDate()} ${String(d.getHours()).padStart(2, "0")}:00`
          : totalMs <= 5 * 60 * 1000
            ? `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}:${String(d.getSeconds()).padStart(2, "0")}`
            : `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;

      list.push({ time: d, label, percent });
    }
    return list;
  }, [windowStart, totalMs]);

  // Determine track lanes
  const activeCameras = React.useMemo(() => {
    if (!isMultiCamera) {
      const single = cameras.find((c) => c.id === selectedCameraId);
      return single ? [single] : cameras.slice(0, 1);
    }
    return cameras.filter((c) => c.enabled);
  }, [cameras, selectedCameraId, isMultiCamera]);

  const playheadPercent = timeToPercent(currentTime);
  const trimInPercent = trimRange ? timeToPercent(trimRange.inTime) : 0;
  const trimOutPercent = trimRange ? timeToPercent(trimRange.outTime) : 0;

  const handleInMouseDown = (e: React.MouseEvent) => {
    e.stopPropagation();
    if (!trimRange || !onChangeTrimRange) return;

    const handleMouseMove = (ev: MouseEvent) => {
      const newIn = clientXToTime(ev.clientX);
      if (newIn.getTime() < trimRange.outTime.getTime() - 500) {
        onChangeTrimRange({ inTime: newIn, outTime: trimRange.outTime });
      }
    };

    const handleMouseUp = () => {
      window.removeEventListener("mousemove", handleMouseMove);
      window.removeEventListener("mouseup", handleMouseUp);
    };

    window.addEventListener("mousemove", handleMouseMove);
    window.addEventListener("mouseup", handleMouseUp);
  };

  const handleOutMouseDown = (e: React.MouseEvent) => {
    e.stopPropagation();
    if (!trimRange || !onChangeTrimRange) return;

    const handleMouseMove = (ev: MouseEvent) => {
      const newOut = clientXToTime(ev.clientX);
      if (newOut.getTime() > trimRange.inTime.getTime() + 500) {
        onChangeTrimRange({ inTime: trimRange.inTime, outTime: newOut });
      }
    };

    const handleMouseUp = () => {
      window.removeEventListener("mousemove", handleMouseMove);
      window.removeEventListener("mouseup", handleMouseUp);
    };

    window.addEventListener("mousemove", handleMouseMove);
    window.addEventListener("mouseup", handleMouseUp);
  };

  return (
    <div
      className="oc-timeline-track"
      ref={trackRef}
      onMouseDown={handleMouseDown}
      data-testid="timeline-track"
    >
      {/* Time Ruler with graduations */}
      <div className="oc-timeline-track__ruler">
        {ticks.map((t, idx) => (
          <div
            key={idx}
            className="oc-timeline-track__tick"
            style={{ left: `${t.percent}%` }}
          >
            <span className="oc-timeline-track__tick-label">{t.label}</span>
          </div>
        ))}
      </div>

      {/* Lanes per camera */}
      <div className="oc-timeline-track__lanes">
        {activeCameras.map((cam) => {
          const camItems = items.filter((it) => it.stream_id === cam.id);
          const isSelected = selectedCameraId === cam.id;

          return (
            <div
              key={cam.id}
              className={`oc-timeline-track__lane${isSelected ? " is-active" : ""}`}
              data-testid={`timeline-lane-${cam.id}`}
            >
              {isMultiCamera && (
                <button
                  type="button"
                  className={`oc-timeline-track__lane-header${isSelected ? " is-active" : ""}`}
                  onClick={(e) => {
                    e.stopPropagation();
                    if (cam.id) {
                      onSelectCamera?.(cam.id);
                    }
                  }}
                  title={`Focus on ${cam.name}`}
                  aria-label={`Select ${cam.name}`}
                >
                  <span
                    className="oc-dot"
                    style={{
                      width: 6,
                      height: 6,
                      background: isSelected
                        ? "var(--oc-clear)"
                        : "var(--oc-label)",
                    }}
                  />
                  <span className="oc-timeline-track__lane-name">
                    {cam.name}
                  </span>
                  {(() => {
                    const camRec = recordings?.[cam.id || ""];
                    const camMotion =
                      camRec?.motion_armed || camRec?.motion_active;
                    const camRecording = camRec?.recording || !!camRec?.mode;
                    const camSnapshot = camItems.some(
                      (it) => it.type === "snapshot",
                    );
                    return (
                      <>
                        {camMotion && (
                          <span
                            className="oc-badge oc-badge--motion"
                            style={{
                              fontSize: 8,
                              padding: "1px 4px",
                              marginLeft: 4,
                            }}
                            title="Motion enabled"
                          >
                            MOTION
                          </span>
                        )}
                        {camRecording && (
                          <span
                            className="oc-badge oc-badge--rec"
                            style={{
                              fontSize: 8,
                              padding: "1px 4px",
                              marginLeft: 2,
                            }}
                            title="Recording enabled"
                          >
                            REC
                          </span>
                        )}
                        {camSnapshot && (
                          <span
                            className="oc-badge oc-badge--snapshot"
                            style={{
                              fontSize: 8,
                              padding: "1px 4px",
                              marginLeft: 2,
                            }}
                            title="Snapshot available"
                          >
                            SNAP
                          </span>
                        )}
                      </>
                    );
                  })()}
                  <span className="oc-timeline-track__lane-badge">
                    {isSelected ? "ACTIVE" : "FOCUS"}
                  </span>
                </button>
              )}

              <div className="oc-timeline-track__lane-ground">
                {camItems.map((item) => {
                  const startMs = new Date(item.start_time).getTime();
                  const endMs = new Date(item.end_time).getTime();

                  const leftP = timeToPercent(startMs);
                  const rightP = timeToPercent(Math.max(endMs, startMs + 1000));
                  const widthP = Math.max(0.4, rightP - leftP);

                  const colorClass = `oc-timeline-track__item--${item.type}`;

                  return (
                    <div
                      key={item.id}
                      className={`oc-timeline-track__item ${colorClass}`}
                      style={{
                        left: `${leftP}%`,
                        width: `${widthP}%`,
                      }}
                      onMouseEnter={(e) => {
                        const rect = e.currentTarget.getBoundingClientRect();
                        onHoverItem(item, rect.left + rect.width / 2, rect.top);
                      }}
                      onMouseLeave={() => onHoverItem(null, 0, 0)}
                      onClick={(e) => {
                        e.stopPropagation();
                        onSeekTime(new Date(startMs));
                      }}
                    />
                  );
                })}
              </div>
            </div>
          );
        })}
      </div>

      {/* Trim Range Overlay and In/Out Handles */}
      {trimRange && (
        <div
          className="oc-timeline-track__trim-container"
          data-testid="timeline-trim-overlay"
        >
          {/* Dimmed outside left */}
          <div
            className="oc-timeline-track__trim-dim"
            style={{ left: 0, width: `${trimInPercent}%` }}
          />
          {/* Highlighted active selection */}
          <div
            className="oc-timeline-track__trim-selection"
            style={{
              left: `${trimInPercent}%`,
              width: `${Math.max(0, trimOutPercent - trimInPercent)}%`,
            }}
          />
          {/* Dimmed outside right */}
          <div
            className="oc-timeline-track__trim-dim"
            style={{ left: `${trimOutPercent}%`, right: 0 }}
          />

          {/* IN Handle */}
          <div
            className="oc-timeline-track__trim-handle oc-timeline-track__trim-handle--in"
            style={{ left: `${trimInPercent}%` }}
            onMouseDown={handleInMouseDown}
            title="Drag to adjust IN point"
            data-testid="trim-handle-in"
          >
            <div className="oc-timeline-track__trim-badge">IN</div>
            <div className="oc-timeline-track__trim-line" />
          </div>

          {/* OUT Handle */}
          <div
            className="oc-timeline-track__trim-handle oc-timeline-track__trim-handle--out"
            style={{ left: `${trimOutPercent}%` }}
            onMouseDown={handleOutMouseDown}
            title="Drag to adjust OUT point"
            data-testid="trim-handle-out"
          >
            <div className="oc-timeline-track__trim-badge">OUT</div>
            <div className="oc-timeline-track__trim-line" />
          </div>
        </div>
      )}

      {/* Draggable Playhead needle */}
      <div
        className="oc-timeline-track__playhead"
        style={{ left: `${playheadPercent}%` }}
        data-testid="timeline-playhead"
      >
        <div className="oc-timeline-track__playhead-head" />
        <div className="oc-timeline-track__playhead-line" />
      </div>
    </div>
  );
};
