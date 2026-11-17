import React from "react";
import { Icon } from "../Icon";

export interface TrimRange {
  inTime: Date;
  outTime: Date;
}

interface TrimBarProps {
  trimRange: TrimRange;
  onChangeTrimRange: (range: TrimRange) => void;
  currentTime: Date;
  isLooping: boolean;
  onToggleLoop: () => void;
  onExport: () => void;
  onClose: () => void;
}

export const TrimBar: React.FC<TrimBarProps> = ({
  trimRange,
  onChangeTrimRange,
  currentTime,
  isLooping,
  onToggleLoop,
  onExport,
  onClose,
}) => {
  const durationMs = Math.max(
    0,
    trimRange.outTime.getTime() - trimRange.inTime.getTime(),
  );
  const durSec = Math.floor(durationMs / 1000);
  const m = Math.floor(durSec / 60);
  const s = durSec % 60;
  const ms = durationMs % 1000;
  const durationStr = `${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}.${String(Math.floor(ms / 100)).padStart(1, "0")}s`;

  const formatTime = (d: Date) =>
    d.toLocaleTimeString([], {
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
    });

  const handleSetInToCurrent = () => {
    if (currentTime.getTime() < trimRange.outTime.getTime()) {
      onChangeTrimRange({ inTime: currentTime, outTime: trimRange.outTime });
    }
  };

  const handleSetOutToCurrent = () => {
    if (currentTime.getTime() > trimRange.inTime.getTime()) {
      onChangeTrimRange({ inTime: trimRange.inTime, outTime: currentTime });
    }
  };

  return (
    <div className="oc-trim-bar" data-testid="trim-bar">
      <div className="oc-trim-bar__left">
        <span className="oc-trim-bar__tag">
          <Icon name="scissors" size={13} />
          TRIM SELECTION
        </span>

        {/* IN point */}
        <div className="oc-trim-bar__point">
          <span className="oc-trim-bar__point-label oc-trim-bar__point-label--in">
            IN
          </span>
          <span className="oc-trim-bar__point-value">
            {formatTime(trimRange.inTime)}
          </span>
          <button
            type="button"
            className="oc-btn oc-btn--outline oc-btn--xs"
            onClick={handleSetInToCurrent}
            title="Set IN point to current playhead position"
          >
            Set IN
          </button>
        </div>

        {/* OUT point */}
        <div className="oc-trim-bar__point">
          <span className="oc-trim-bar__point-label oc-trim-bar__point-label--out">
            OUT
          </span>
          <span className="oc-trim-bar__point-value">
            {formatTime(trimRange.outTime)}
          </span>
          <button
            type="button"
            className="oc-btn oc-btn--outline oc-btn--xs"
            onClick={handleSetOutToCurrent}
            title="Set OUT point to current playhead position"
          >
            Set OUT
          </button>
        </div>

        {/* Duration */}
        <div className="oc-trim-bar__duration" title="Total trimmed duration">
          <span>DURATION:</span>
          <span className="oc-trim-bar__duration-val">{durationStr}</span>
        </div>
      </div>

      <div className="oc-trim-bar__right">
        <button
          type="button"
          className={`oc-btn oc-btn--xs ${isLooping ? "oc-btn--primary" : "oc-btn--outline"}`}
          onClick={onToggleLoop}
          title="Loop playback between IN and OUT markers"
        >
          <Icon name="play" size={12} />
          {isLooping ? "LOOPING" : "LOOP PREVIEW"}
        </button>

        <button
          type="button"
          className="oc-btn oc-btn--primary oc-btn--xs"
          onClick={onExport}
          title="Export the trimmed range"
        >
          <Icon name="download" size={12} />
          EXPORT SELECTION
        </button>

        <button
          type="button"
          className="oc-btn oc-btn--ghost oc-btn--xs"
          onClick={onClose}
          title="Close trimming bar"
          aria-label="Close trimming"
        >
          ✕
        </button>
      </div>
    </div>
  );
};
