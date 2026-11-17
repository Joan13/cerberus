import React from "react";
import type { TimelineItem } from "../../api/client";

interface TimelineTooltipProps {
  item: TimelineItem;
  x: number;
  y: number;
}

export const TimelineTooltip: React.FC<TimelineTooltipProps> = ({
  item,
  x,
  y,
}) => {
  const formatTime = (iso: string) => {
    try {
      const d = new Date(iso);
      return d.toLocaleTimeString([], {
        hour: "2-digit",
        minute: "2-digit",
        second: "2-digit",
      });
    } catch {
      return iso;
    }
  };

  const badgeColor =
    item.type === "motion"
      ? "var(--oc-caution)"
      : item.type === "manual"
        ? "var(--oc-target)"
        : item.type === "continuous"
          ? "#3b82f6"
          : "var(--oc-clear)";

  return (
    <div
      className="oc-timeline-tooltip"
      style={{
        position: "fixed",
        left: Math.max(10, Math.min(x - 110, window.innerWidth - 240)),
        top: Math.max(10, y - 180),
        zIndex: 9999,
        pointerEvents: "none",
      }}
    >
      <div className="oc-timeline-tooltip__card">
        {item.thumbnail_url && (
          <div className="oc-timeline-tooltip__thumb">
            <img
              src={item.thumbnail_url}
              alt=""
              onError={(e) => {
                e.currentTarget.style.display = "none";
              }}
            />
          </div>
        )}
        <div className="oc-timeline-tooltip__body">
          <div className="oc-timeline-tooltip__header">
            <span
              className="oc-timeline-tooltip__badge"
              style={{ color: badgeColor }}
            >
              {item.type === "manual" ? "RECORDING" : item.type.toUpperCase()}
            </span>
            <span className="oc-timeline-tooltip__cam">
              {item.stream_name || item.stream_id}
            </span>
          </div>
          <div className="oc-timeline-tooltip__time">
            {formatTime(item.start_time)}
            {item.duration_ms > 0 && (
              <span> · {(item.duration_ms / 1000).toFixed(1)}s</span>
            )}
          </div>
          {item.score !== undefined && item.score > 0 && (
            <div className="oc-timeline-tooltip__meta">
              Score: {(item.score * 100).toFixed(1)}%
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
