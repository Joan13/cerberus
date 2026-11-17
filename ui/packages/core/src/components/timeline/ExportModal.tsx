import React, { useState, useEffect } from "react";
import { Icon } from "../Icon";
import {
  createExport,
  getExportJob,
  exportDownloadUrl,
  type MediaContainerFormat,
  type ExportMode,
  type ExportCodec,
  type ExportQuality,
  type ExportJob,
} from "../../api/client";

interface ExportModalProps {
  streamId: string;
  cameraName: string;
  startTime: Date;
  endTime: Date;
  clipId?: string;
  onClose: () => void;
}

export const ExportModal: React.FC<ExportModalProps> = ({
  streamId,
  cameraName,
  startTime,
  endTime,
  clipId,
  onClose,
}) => {
  const [format, setFormat] = useState<MediaContainerFormat>("mp4");
  const [mode, setMode] = useState<ExportMode>("copy");
  const [codec, setCodec] = useState<ExportCodec>("h264");
  const [quality, setQuality] = useState<ExportQuality>("medium");
  const [burnOverlay, setBurnOverlay] = useState(false);

  const [job, setJob] = useState<ExportJob | null>(null);
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const durationSec = Math.max(
    1,
    Math.round((endTime.getTime() - startTime.getTime()) / 1000),
  );
  const m = Math.floor(durationSec / 60);
  const s = durationSec % 60;
  const durationStr = `${m}m ${s}s (${durationSec}s)`;

  // Estimated file size calculation (approximate bitrates)
  const estSizeMb = React.useMemo(() => {
    let mbps = 4.0; // stream copy estimate
    if (mode === "reencode") {
      if (quality === "high") mbps = 6.0;
      else if (quality === "medium") mbps = 3.0;
      else mbps = 1.5;
      if (codec === "h265") mbps *= 0.65;
    }
    const totalMb = (mbps * durationSec) / 8;
    return totalMb < 1 ? "< 1 MB" : `~${totalMb.toFixed(1)} MB`;
  }, [mode, quality, codec, durationSec]);

  // Poll active export job progress
  useEffect(() => {
    if (!job || job.status === "completed" || job.status === "failed") {
      return;
    }

    const timer = setInterval(async () => {
      try {
        const updated = await getExportJob(job.id);
        setJob(updated);
        if (updated.status === "failed") {
          setError(updated.error || "Export failed on server");
        }
      } catch (err) {
        console.error("Failed to poll export job:", err);
      }
    }, 800);

    return () => clearInterval(timer);
  }, [job]);

  const handleStartExport = async () => {
    setIsSubmitting(true);
    setError(null);
    try {
      const res = await createExport({
        stream_id: streamId,
        clip_id: clipId,
        start_time: startTime.toISOString(),
        end_time: endTime.toISOString(),
        format,
        mode: burnOverlay ? "reencode" : mode,
        codec: burnOverlay || mode === "reencode" ? codec : undefined,
        quality: burnOverlay || mode === "reencode" ? quality : undefined,
        burn_overlay: burnOverlay,
      });
      setJob(res);
    } catch (err: unknown) {
      const msg =
        err instanceof Error ? err.message : "Failed to initiate export";
      setError(msg);
    } finally {
      setIsSubmitting(false);
    }
  };

  const handleDownload = () => {
    if (job?.id) {
      const link = document.createElement("a");
      link.href = exportDownloadUrl(job.id);
      const safeName = (cameraName || "clip").replace(/[^a-zA-Z0-9_-]/g, "_");
      link.download = `${safeName}_${job.id}.${job.format}`;
      document.body.appendChild(link);
      link.click();
      document.body.removeChild(link);
    }
  };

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
        className="oc-modal oc-export-modal"
        onClick={(e) => e.stopPropagation()}
        data-testid="export-modal"
      >
        <div className="oc-modal__head">
          <div
            className="oc-modal__title"
            style={{ display: "flex", alignItems: "center", gap: 8 }}
          >
            <Icon name="download" size={16} />
            <span>EXPORT VIDEO CLIP</span>
          </div>
          <button
            type="button"
            className="oc-btn oc-btn--ghost oc-btn--xs"
            onClick={onClose}
            aria-label="Close"
          >
            ✕
          </button>
        </div>

        <div className="oc-modal__body">
          {/* Metadata summary */}
          <div className="oc-export-modal__summary">
            <div className="oc-export-modal__summary-item">
              <span className="oc-label">CAMERA:</span>
              <span className="oc-val">{cameraName}</span>
            </div>
            <div className="oc-export-modal__summary-item">
              <span className="oc-label">DURATION:</span>
              <span className="oc-val oc-text--clear">{durationStr}</span>
            </div>
            <div className="oc-export-modal__summary-item">
              <span className="oc-label">START:</span>
              <span className="oc-val">{startTime.toLocaleTimeString()}</span>
            </div>
            <div className="oc-export-modal__summary-item">
              <span className="oc-label">END:</span>
              <span className="oc-val">{endTime.toLocaleTimeString()}</span>
            </div>
          </div>

          {!job && (
            <>
              {/* Container format */}
              <div className="oc-form-group">
                <label className="oc-form-label">CONTAINER FORMAT</label>
                <div className="oc-btn-group">
                  <button
                    type="button"
                    className={`oc-btn oc-btn--sm ${format === "mp4" ? "oc-btn--primary" : "oc-btn--outline"}`}
                    onClick={() => setFormat("mp4")}
                  >
                    MP4 (Web & Player Compatible)
                  </button>
                  <button
                    type="button"
                    className={`oc-btn oc-btn--sm ${format === "mkv" ? "oc-btn--primary" : "oc-btn--outline"}`}
                    onClick={() => setFormat("mkv")}
                  >
                    MKV (Matroska)
                  </button>
                </div>
              </div>

              {/* Mode */}
              <div className="oc-form-group">
                <label className="oc-form-label">EXPORT MODE</label>
                <div className="oc-btn-group">
                  <button
                    type="button"
                    className={`oc-btn oc-btn--sm ${mode === "copy" ? "oc-btn--primary" : "oc-btn--outline"}`}
                    onClick={() => setMode("copy")}
                    title="Fastest, lossless stream copy without re-encoding"
                  >
                    ⚡ Stream-Copy (Lossless)
                  </button>
                  <button
                    type="button"
                    className={`oc-btn oc-btn--sm ${mode === "reencode" ? "oc-btn--primary" : "oc-btn--outline"}`}
                    onClick={() => setMode("reencode")}
                    title="Re-encode to adjust bitrate, codec, or size"
                  >
                    🛠 Re-encode & Compress
                  </button>
                </div>
              </div>

              {/* Re-encode options */}
              {mode === "reencode" && (
                <div className="oc-export-modal__reencode-box">
                  <div className="oc-form-group">
                    <label className="oc-form-label">CODEC</label>
                    <div className="oc-btn-group">
                      <button
                        type="button"
                        className={`oc-btn oc-btn--xs ${codec === "h264" ? "oc-btn--primary" : "oc-btn--outline"}`}
                        onClick={() => setCodec("h264")}
                      >
                        H.264 (Universal)
                      </button>
                      <button
                        type="button"
                        className={`oc-btn oc-btn--xs ${codec === "h265" ? "oc-btn--primary" : "oc-btn--outline"}`}
                        onClick={() => setCodec("h265")}
                      >
                        H.265 / HEVC (Compact)
                      </button>
                    </div>
                  </div>

                  <div className="oc-form-group">
                    <label className="oc-form-label">QUALITY PRESET</label>
                    <div className="oc-btn-group">
                      {(["high", "medium", "low"] as ExportQuality[]).map(
                        (q) => (
                          <button
                            key={q}
                            type="button"
                            className={`oc-btn oc-btn--xs ${quality === q ? "oc-btn--primary" : "oc-btn--outline"}`}
                            onClick={() => setQuality(q)}
                          >
                            {q.toUpperCase()}
                          </button>
                        ),
                      )}
                    </div>
                  </div>
                </div>
              )}

              {/* Burn-in Overlay Watermark */}
              <div className="oc-form-group" style={{ marginTop: 12 }}>
                <label
                  className="oc-form-label"
                  style={{
                    display: "flex",
                    alignItems: "center",
                    gap: 8,
                    cursor: "pointer",
                    textTransform: "none",
                  }}
                >
                  <input
                    type="checkbox"
                    data-testid="burn-overlay-checkbox"
                    checked={burnOverlay}
                    onChange={(e) => {
                      setBurnOverlay(e.target.checked);
                      if (e.target.checked && mode === "copy") {
                        setMode("reencode");
                      }
                    }}
                    style={{
                      accentColor: "var(--oc-accent)",
                      width: 16,
                      height: 16,
                      cursor: "pointer",
                    }}
                  />
                  <span style={{ fontWeight: 600, color: "var(--oc-text)" }}>
                    Burn-in Camera & Timestamp Overlay
                  </span>
                </label>
                <div
                  style={{
                    fontSize: "0.75rem",
                    color: "var(--oc-text-3)",
                    marginLeft: 24,
                    marginTop: 2,
                  }}
                >
                  Overlays camera name and legal timestamp directly on top of
                  video frames (forces re-encoding).
                </div>
              </div>

              {/* Size estimate */}
              <div className="oc-export-modal__estimate">
                <span>ESTIMATED FILE SIZE:</span>
                <strong>{estSizeMb}</strong>
              </div>
            </>
          )}

          {/* Job progress view */}
          {job && (
            <div className="oc-export-modal__progress-view">
              <div className="oc-export-modal__status-line">
                <span>Status:</span>
                <strong className={`oc-status--${job.status}`}>
                  {job.status.toUpperCase()}
                </strong>
              </div>

              {job.status !== "failed" && (
                <div className="oc-progress-bar">
                  <div
                    className="oc-progress-bar__fill"
                    style={{ width: `${job.progress}%` }}
                  />
                </div>
              )}

              <div className="oc-export-modal__progress-text">
                {job.status === "completed"
                  ? `Completed! File ready (${(job.size_bytes ? job.size_bytes / 1024 / 1024 : 0).toFixed(2)} MB)`
                  : job.status === "processing"
                    ? `Processing export... ${job.progress}%`
                    : "Initializing export job..."}
              </div>
            </div>
          )}

          {error && <div className="oc-alert oc-alert--error">{error}</div>}
        </div>

        <div className="oc-modal__foot">
          {!job ? (
            <>
              <button
                type="button"
                className="oc-btn oc-btn--outline"
                onClick={onClose}
              >
                Cancel
              </button>
              <button
                type="button"
                className="oc-btn oc-btn--primary"
                onClick={handleStartExport}
                disabled={isSubmitting}
              >
                {isSubmitting ? "Starting..." : "Start Export"}
              </button>
            </>
          ) : job.status === "completed" ? (
            <>
              <button
                type="button"
                className="oc-btn oc-btn--primary"
                onClick={handleDownload}
              >
                <Icon name="download" size={14} />
                Download {job.format.toUpperCase()}
              </button>
              <button
                type="button"
                className="oc-btn oc-btn--outline"
                onClick={onClose}
              >
                Done
              </button>
            </>
          ) : (
            <button
              type="button"
              className="oc-btn oc-btn--outline"
              onClick={onClose}
            >
              Close Window (Continues in Background)
            </button>
          )}
        </div>
      </div>
    </div>
  );
};
