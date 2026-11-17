import React, { useRef } from "react";
import {
  type Clip,
  clipDownloadUrl,
  clipStreamUrl,
  clipSnapshotUrl,
} from "../../api/client";
import { Icon } from "../Icon";

export interface ClipPlayerModalProps {
  clip: Clip;
  cameraName: string;
  onClose: () => void;
  onNavigateTimeline?: (cameraId: string, timestamp: string) => void;
}

export const ClipPlayerModal: React.FC<ClipPlayerModalProps> = ({
  clip,
  cameraName,
  onClose,
  onNavigateTimeline,
}) => {
  const videoRef = useRef<HTMLVideoElement>(null);

  const isImage =
    clip.type === "snapshot" ||
    clip.file_path.toLowerCase().endsWith(".jpg") ||
    clip.file_path.toLowerCase().endsWith(".jpeg") ||
    clip.file_path.toLowerCase().endsWith(".png");

  const mediaUrl = clipStreamUrl(clip.id);
  const downloadUrl = clipDownloadUrl(clip.id);

  const handleCaptureFrame = (format: "png" | "jpeg" = "png") => {
    const offset = videoRef.current
      ? Math.round(videoRef.current.currentTime * 100) / 100
      : 0;
    const url = clipSnapshotUrl(clip.id, { offset, format, download: true });
    const a = document.createElement("a");
    a.href = url;
    const safeName = (cameraName || clip.stream_id).replace(
      /[^a-zA-Z0-9_-]/g,
      "_",
    );
    a.download = `snapshot_${safeName}_${offset.toFixed(1)}s.${format === "png" ? "png" : "jpg"}`;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
  };

  const startDate = new Date(clip.start_time);
  const endDate = new Date(clip.end_time);

  const formatBytes = (bytes: number): string => {
    if (!bytes || bytes <= 0) return "0 B";
    const k = 1024;
    const sizes = ["B", "KB", "MB", "GB"];
    const i = Math.floor(Math.log(bytes) / Math.log(k));
    return `${(bytes / Math.pow(k, i)).toFixed(2)} ${sizes[i]}`;
  };

  const formatDuration = (sec: number): string => {
    if (!sec || isNaN(sec) || sec <= 0) return "0s";
    let s = sec;
    if (s >= 1_000_000) s = s / 1_000_000_000;
    const rounded = Math.round(s);
    const m = Math.floor(rounded / 60);
    const rem = rounded % 60;
    if (m >= 60) {
      const h = Math.floor(m / 60);
      const remM = m % 60;
      return `${h}h ${remM}m ${rem < 10 ? "0" : ""}${rem}s`;
    }
    if (m > 0) {
      return `${m}m ${rem < 10 ? "0" : ""}${rem}s`;
    }
    return `${rem}s`;
  };

  const displayName = clip.name || `${cameraName} - ${clip.id}`;

  return (
    <div
      className="oc-scrim"
      role="dialog"
      aria-modal="true"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        className="oc-modal oc-clip-player-modal"
        onClick={(e) => e.stopPropagation()}
        data-testid="clip-player-modal"
        style={{ maxWidth: 840, width: "95%" }}
      >
        <div className="oc-modal__head">
          <div
            className="oc-modal__title"
            style={{ display: "flex", alignItems: "center", gap: 8 }}
          >
            <Icon name={isImage ? "camera" : "play"} size={16} />
            <span
              style={{
                overflow: "hidden",
                textOverflow: "ellipsis",
                whiteSpace: "nowrap",
                maxWidth: 500,
              }}
            >
              {displayName}
            </span>
          </div>
          <button
            type="button"
            className="oc-btn oc-btn--ghost oc-btn--xs"
            onClick={onClose}
            aria-label="Close"
            data-testid="clip-player-close"
          >
            ✕
          </button>
        </div>

        <div className="oc-modal__body" style={{ padding: 0 }}>
          {/* Media Player / Viewer */}
          <div
            style={{
              width: "100%",
              aspectRatio: "16 / 9",
              backgroundColor: "#000",
              display: "flex",
              alignItems: "center",
              justifyContent: "center",
              position: "relative",
              overflow: "hidden",
            }}
          >
            {isImage ? (
              <img
                src={mediaUrl}
                alt={displayName}
                style={{
                  maxWidth: "100%",
                  maxHeight: "100%",
                  objectFit: "contain",
                }}
              />
            ) : (
              <video
                ref={videoRef}
                src={mediaUrl}
                controls
                autoPlay
                data-testid="clip-player-video"
                style={{ width: "100%", height: "100%", objectFit: "contain" }}
              />
            )}
          </div>

          {/* Clip Metadata Footer */}
          <div
            style={{
              padding: "16px 20px",
              display: "flex",
              flexDirection: "column",
              gap: 12,
            }}
          >
            <div
              style={{
                display: "flex",
                flexWrap: "wrap",
                justifyContent: "space-between",
                alignItems: "center",
                gap: 10,
              }}
            >
              <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                <span
                  className="oc-pill"
                  style={{
                    textTransform: "uppercase",
                    fontSize: 11,
                    fontWeight: 700,
                  }}
                >
                  {clip.type === "manual" ? "RECORDING" : clip.type}
                </span>
                {clip.protected && (
                  <span
                    className="oc-pill"
                    style={{
                      background: "rgba(235, 179, 56, 0.15)",
                      color: "var(--oc-warn, #ebb338)",
                      border: "1px solid var(--oc-warn, #ebb338)",
                      display: "flex",
                      alignItems: "center",
                      gap: 4,
                      fontSize: 11,
                      fontWeight: 700,
                    }}
                  >
                    <Icon name="lock" size={12} />
                    PROTECTED
                  </span>
                )}
                <span style={{ fontSize: 13, color: "var(--oc-text-2)" }}>
                  Camera:{" "}
                  <strong style={{ color: "var(--oc-text)" }}>
                    {cameraName}
                  </strong>
                </span>
              </div>

              <div style={{ display: "flex", gap: 8 }}>
                {!isImage && (
                  <button
                    type="button"
                    className="oc-btn oc-btn--secondary oc-btn--xs"
                    onClick={() => handleCaptureFrame("png")}
                    title="Capture current high-resolution frame (PNG)"
                    data-testid="player-snapshot-btn"
                    style={{ display: "flex", alignItems: "center", gap: 6 }}
                  >
                    <Icon name="camera" size={13} />
                    <span>Capture Frame</span>
                  </button>
                )}
                {onNavigateTimeline && (
                  <button
                    type="button"
                    className="oc-btn oc-btn--secondary oc-btn--xs"
                    onClick={() => {
                      onNavigateTimeline(clip.stream_id, clip.start_time);
                      onClose();
                    }}
                    style={{ display: "flex", alignItems: "center", gap: 6 }}
                    data-testid="player-timeline-btn"
                  >
                    <Icon name="timeline" size={13} />
                    <span>View on Timeline</span>
                  </button>
                )}
                <a
                  href={downloadUrl}
                  download={clip.name ? `${clip.name}.mp4` : undefined}
                  className="oc-btn oc-btn--primary oc-btn--xs"
                  style={{
                    display: "flex",
                    alignItems: "center",
                    gap: 6,
                    textDecoration: "none",
                  }}
                >
                  <Icon name="download" size={13} />
                  <span>Download</span>
                </a>
              </div>
            </div>

            <div
              style={{
                display: "grid",
                gridTemplateColumns: "repeat(auto-fit, minmax(140px, 1fr))",
                gap: 12,
                fontSize: 12,
                background: "var(--oc-surface)",
                padding: "10px 14px",
                borderRadius: 4,
                border: "1px solid var(--oc-border)",
                color: "var(--oc-text)",
              }}
            >
              <div>
                <span
                  style={{
                    color: "var(--oc-label-2)",
                    display: "block",
                    fontSize: 11,
                    fontWeight: 600,
                  }}
                >
                  START
                </span>
                <span
                  style={{
                    fontFamily: "var(--oc-font-mono)",
                    color: "var(--oc-text)",
                  }}
                >
                  {startDate.toLocaleString()}
                </span>
              </div>
              <div>
                <span
                  style={{
                    color: "var(--oc-label-2)",
                    display: "block",
                    fontSize: 11,
                    fontWeight: 600,
                  }}
                >
                  END
                </span>
                <span
                  style={{
                    fontFamily: "var(--oc-font-mono)",
                    color: "var(--oc-text)",
                  }}
                >
                  {endDate.toLocaleString()}
                </span>
              </div>
              <div>
                <span
                  style={{
                    color: "var(--oc-label-2)",
                    display: "block",
                    fontSize: 11,
                    fontWeight: 600,
                  }}
                >
                  DURATION
                </span>
                <span style={{ color: "var(--oc-text)", fontWeight: 500 }}>
                  {formatDuration(clip.duration)}
                </span>
              </div>
              <div>
                <span
                  style={{
                    color: "var(--oc-label-2)",
                    display: "block",
                    fontSize: 11,
                    fontWeight: 600,
                  }}
                >
                  FILE SIZE
                </span>
                <span style={{ color: "var(--oc-text)", fontWeight: 500 }}>
                  {formatBytes(clip.size_bytes)}
                </span>
              </div>
            </div>

            {clip.notes && (
              <div style={{ fontSize: 12 }}>
                <span
                  style={{
                    color: "var(--oc-label-2)",
                    display: "block",
                    fontSize: 11,
                    fontWeight: 600,
                    marginBottom: 2,
                  }}
                >
                  NOTES
                </span>
                <p style={{ margin: 0, color: "var(--oc-text)" }}>
                  {clip.notes}
                </p>
              </div>
            )}

            {clip.tags && clip.tags.length > 0 && (
              <div
                style={{
                  display: "flex",
                  alignItems: "center",
                  gap: 6,
                  flexWrap: "wrap",
                }}
              >
                <span
                  style={{
                    color: "var(--oc-label-2)",
                    fontSize: 11,
                    fontWeight: 600,
                  }}
                >
                  TAGS:
                </span>
                {clip.tags.map((tag) => (
                  <span key={tag} className="oc-clip-card__tag">
                    #{tag}
                  </span>
                ))}
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
