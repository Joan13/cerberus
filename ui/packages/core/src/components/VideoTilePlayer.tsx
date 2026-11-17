import React, { useState, useEffect, useRef, useCallback } from "react";

export interface VideoTilePlayerProps {
  streamId?: string;
  name: string;
  liveUrl: string;
  snapshotUrl: string;
  playable: boolean;
  dead: boolean;
  deadMsg: string;
  detail?: string;
  dot?: string;
  fitMode: "contain" | "cover";
  muted: boolean;
  onToggleMute?: () => void;
  onToggleFit?: () => void;
  compact?: boolean;
  showTimestamp?: boolean;
  lastFrameAt?: string;
}

export const VideoTilePlayer: React.FC<VideoTilePlayerProps> = ({
  name,
  liveUrl,
  snapshotUrl,
  playable,
  dead,
  deadMsg,
  detail,
  fitMode,
  muted,
  compact = false,
}) => {
  const [reconnectAttempt, setReconnectAttempt] = useState(0);
  const [reconnectCountdown, setReconnectCountdown] = useState<number | null>(
    null,
  );
  const [reloadEpoch, setReloadEpoch] = useState(() => Date.now());
  const reconnectTimerRef = useRef<number | null>(null);
  const countdownIntervalRef = useRef<number | null>(null);

  const clearTimers = useCallback(() => {
    if (reconnectTimerRef.current !== null) {
      window.clearTimeout(reconnectTimerRef.current);
      reconnectTimerRef.current = null;
    }
    if (countdownIntervalRef.current !== null) {
      window.clearInterval(countdownIntervalRef.current);
      countdownIntervalRef.current = null;
    }
    setReconnectCountdown(null);
  }, []);

  const triggerReconnect = useCallback(() => {
    clearTimers();
    const nextAttempt = reconnectAttempt + 1;
    setReconnectAttempt(nextAttempt);

    // Exponential backoff: 1s, 2s, 4s, 8s, 16s, max 30s
    const delaySec = Math.min(30, Math.pow(2, Math.min(nextAttempt - 1, 5)));
    setReconnectCountdown(delaySec);

    countdownIntervalRef.current = window.setInterval(() => {
      setReconnectCountdown((prev) => {
        if (prev === null || prev <= 1) {
          return 0;
        }
        return prev - 1;
      });
    }, 1000);

    reconnectTimerRef.current = window.setTimeout(() => {
      clearTimers();
      setReloadEpoch(Date.now());
    }, delaySec * 1000);
  }, [clearTimers, reconnectAttempt]);

  const handleManualRetry = useCallback(
    (e: React.MouseEvent) => {
      e.stopPropagation();
      clearTimers();
      setReconnectAttempt(0);
      setReloadEpoch(Date.now());
    },
    [clearTimers],
  );

  useEffect(() => {
    return () => clearTimers();
  }, [clearTimers]);

  // Reset reconnect state when camera goes online or playable changes
  useEffect(() => {
    if (!dead && playable) {
      clearTimers();
      setReconnectAttempt(0);
    }
  }, [dead, playable, clearTimers]);

  const handleMediaSuccess = () => {
    clearTimers();
    setReconnectAttempt(0);
  };

  const handleMediaError = () => {
    if (!dead) {
      triggerReconnect();
    }
  };

  const effectiveLiveSrc = `${liveUrl}${liveUrl.includes("?") ? "&" : "?"}_r=${reloadEpoch}`;
  const effectiveSnapshotSrc = `${snapshotUrl}${snapshotUrl.includes("?") ? "&" : "?"}_r=${reloadEpoch}`;

  return (
    <div
      className="oc-tile-player"
      data-muted={muted}
      style={{ position: "absolute", inset: 0, overflow: "hidden" }}
    >
      {/* Audio element when unmuted (VW-11) */}
      {!dead && !muted && playable && (
        <audio
          src={effectiveLiveSrc}
          autoPlay
          muted={muted}
          style={{ display: "none" }}
        />
      )}
      {/* Background signal / raster */}
      <span className="oc-tile__signal" />

      {/* Dead / Disabled State Overlay */}
      {dead && (
        <div className="oc-tile__dead">
          <span className="oc-tile__dead-msg" style={{ color: "#fff" }}>
            {deadMsg}
          </span>
          {!compact && detail && (
            <span className="oc-caps" style={{ color: "#fff" }}>
              {detail}
            </span>
          )}
        </div>
      )}

      {/* Reconnection Backoff Overlay */}
      {!dead && reconnectCountdown !== null && reconnectCountdown >= 0 && (
        <div
          className="oc-tile__reconnect-overlay"
          style={{
            position: "absolute",
            inset: 0,
            zIndex: 3,
            background: "rgba(10, 12, 16, 0.88)",
            display: "flex",
            flexDirection: "column",
            alignItems: "center",
            justifyContent: "center",
            gap: 10,
            padding: 12,
            textAlign: "center",
            backdropFilter: "blur(4px)",
          }}
          onClick={(e) => e.stopPropagation()}
        >
          <div
            className="oc-rail"
            style={{
              color: "#fff",
              fontSize: 10,
              letterSpacing: "var(--oc-track-rail)",
            }}
          >
            SIGNAL INTERRUPTED // ATTEMPT {reconnectAttempt}
          </div>
          <div className="oc-mono" style={{ fontSize: 12, color: "#fff" }}>
            Reconnecting in{" "}
            <span style={{ color: "#fff", fontWeight: 700 }}>
              {reconnectCountdown}s
            </span>
          </div>
          <span
            role="button"
            tabIndex={0}
            className="oc-btn oc-btn--sm oc-btn--outline"
            style={{
              marginTop: 4,
              height: 26,
              fontSize: 10,
              cursor: "pointer",
              display: "inline-flex",
              alignItems: "center",
              justifyContent: "center",
              color: "#fff",
              borderColor: "rgba(255, 255, 255, 0.45)",
              background: "rgba(0, 0, 0, 0.55)",
            }}
            onClick={handleManualRetry}
            onKeyDown={(e) => {
              if (e.key === "Enter" || e.key === " ") {
                e.preventDefault();
                handleManualRetry(e as unknown as React.MouseEvent);
              }
            }}
          >
            Retry Now
          </span>
        </div>
      )}

      {/* Live Video / MJPEG Element */}
      {!dead && (
        <img
          className="oc-tile__frame"
          src={playable ? effectiveLiveSrc : effectiveSnapshotSrc}
          alt={name}
          style={{
            objectFit: fitMode,
            width: "100%",
            height: "100%",
            position: "absolute",
            inset: 0,
            display: "block",
            transition: "object-fit var(--oc-dur-fast) var(--oc-ease)",
          }}
          onLoad={handleMediaSuccess}
          onError={handleMediaError}
        />
      )}
    </div>
  );
};
