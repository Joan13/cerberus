import React from "react";
import { Icon } from "../Icon";

interface TimelineControlsProps {
  isPlaying: boolean;
  onTogglePlay: () => void;
  onPrevEvent: () => void;
  onNextEvent: () => void;
  onStepFrame: (frames: number) => void;
  playbackRate: number;
  onChangeRate: (rate: number) => void;
  currentTime: Date;
  isLive: boolean;
  onGoLive: () => void;
  hasMedia: boolean;
  isMotionEnabled?: boolean;
  isRecordingEnabled?: boolean;
  isSnapshotEnabled?: boolean;
}

const RATES = [0.25, 0.5, 1, 2, 4, 8];

export const TimelineControls: React.FC<TimelineControlsProps> = ({
  isPlaying,
  onTogglePlay,
  onPrevEvent,
  onNextEvent,
  onStepFrame,
  playbackRate,
  onChangeRate,
  currentTime,
  isLive,
  onGoLive,
  hasMedia,
  isMotionEnabled,
  isRecordingEnabled,
  isSnapshotEnabled,
}) => {
  const pad = (n: number, z = 2) => String(n).padStart(z, "0");
  const timecode = `${pad(currentTime.getHours())}:${pad(currentTime.getMinutes())}:${pad(currentTime.getSeconds())}.${pad(currentTime.getMilliseconds(), 3)}`;
  const datecode = `${currentTime.getFullYear()}-${pad(currentTime.getMonth() + 1)}-${pad(currentTime.getDate())}`;

  return (
    <div className="oc-timeline-controls" data-testid="timeline-controls">
      {/* Left: Next/Prev event & Frame Stepping */}
      <div className="oc-timeline-controls__group">
        <button
          type="button"
          className="oc-btn oc-btn--sm oc-btn--outline"
          onClick={onPrevEvent}
          title="Jump to previous event"
          aria-label="Previous Event"
        >
          <Icon name="step-backward" size={14} />
          <span>PREV</span>
        </button>

        <button
          type="button"
          className="oc-btn oc-btn--sm oc-btn--outline"
          onClick={() => onStepFrame(-1)}
          disabled={isPlaying || !hasMedia}
          title="Step back 1 frame (33ms)"
          aria-label="Step back 1 frame"
        >
          <span>-1F</span>
        </button>

        <button
          type="button"
          className={`oc-btn oc-btn--sm ${isPlaying ? "oc-btn--primary" : "oc-btn--outline"}`}
          onClick={onTogglePlay}
          title={isPlaying ? "Pause playback" : "Start playback"}
          aria-label={isPlaying ? "Pause" : "Play"}
        >
          <Icon name={isPlaying ? "pause" : "play"} size={14} />
          <span>{isPlaying ? "PAUSE" : "PLAY"}</span>
        </button>

        <button
          type="button"
          className="oc-btn oc-btn--sm oc-btn--outline"
          onClick={() => onStepFrame(1)}
          disabled={isPlaying || !hasMedia}
          title="Step forward 1 frame (33ms)"
          aria-label="Step forward 1 frame"
        >
          <span>+1F</span>
        </button>

        <button
          type="button"
          className="oc-btn oc-btn--sm oc-btn--outline"
          onClick={onNextEvent}
          title="Jump to next event"
          aria-label="Next Event"
        >
          <span>NEXT</span>
          <Icon name="step-forward" size={14} />
        </button>
      </div>

      {/* Center: Precision Timecode Display */}
      <div
        className="oc-timeline-controls__timecode"
        data-testid="timecode-display"
      >
        <span className="oc-timeline-controls__date">{datecode}</span>
        <span className="oc-timeline-controls__clock">{timecode}</span>
        {isLive && (
          <span className="oc-timeline-controls__live-badge">
            <span
              className="oc-dot"
              style={{ background: "var(--oc-clear)" }}
            />
            LIVE
          </span>
        )}
        {isMotionEnabled && (
          <span
            className="oc-badge oc-badge--motion"
            data-testid="timeline-controls-badge-motion"
          >
            MOTION ENABLED
          </span>
        )}
        {isRecordingEnabled && (
          <span
            className="oc-badge oc-badge--rec"
            data-testid="timeline-controls-badge-recording"
          >
            <i />
            RECORDING
          </span>
        )}
        {isSnapshotEnabled && (
          <span
            className="oc-badge oc-badge--snapshot"
            data-testid="timeline-controls-badge-snapshot"
          >
            SNAPSHOT
          </span>
        )}
      </div>

      {/* Right: Playback Speed Selector & Return to Live button */}
      <div className="oc-timeline-controls__group">
        <div className="oc-timeline-controls__speeds">
          {RATES.map((r) => (
            <button
              key={r}
              type="button"
              className={`oc-timeline-controls__speed-btn ${playbackRate === r ? "active" : ""}`}
              onClick={() => onChangeRate(r)}
              title={`${r}x speed`}
            >
              {r}x
            </button>
          ))}
        </div>

        <button
          type="button"
          className={`oc-btn oc-btn--sm ${isLive ? "oc-btn--primary" : "oc-btn--outline"}`}
          onClick={onGoLive}
          title="Jump playhead to present live stream"
        >
          <Icon name="wall" size={14} />
          <span>SYNC LIVE</span>
        </button>
      </div>
    </div>
  );
};
