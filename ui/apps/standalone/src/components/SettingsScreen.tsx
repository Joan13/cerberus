import React, { useEffect, useState } from "react";
import {
  api,
  Modal,
  type PerformanceProfile,
  type CerberusData,
  type SnapshotRecord,
  type StorageStats,
} from "@cerberus/core";

interface SettingsScreenProps {
  performanceProfile: PerformanceProfile;
  onPerformanceProfileChange: (p: PerformanceProfile) => void;
  isLight: boolean;
  onToggleTheme: () => void;
  data: CerberusData;
}

const formatBytes = (bytes: number): string => {
  if (bytes < 1024 * 1024) {
    return `${(bytes / 1024).toFixed(1)} KB`;
  }
  if (bytes < 1024 * 1024 * 1024) {
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
};

const Row: React.FC<{
  label: string;
  hint: string;
  children: React.ReactNode;
}> = ({ label, hint, children }) => (
  <div className="oc-row" style={{ alignItems: "flex-start", gap: 24 }}>
    <div style={{ flex: 1, minWidth: 0 }}>
      <div style={{ fontSize: 14, color: "var(--oc-text)", fontWeight: 600 }}>
        {label}
      </div>
      <div
        style={{ fontSize: 13, color: "var(--oc-text-muted)", marginTop: 2 }}
      >
        {hint}
      </div>
    </div>
    <div style={{ flex: "none", paddingTop: 2 }}>{children}</div>
  </div>
);

const Fact: React.FC<{ label: string; value: React.ReactNode }> = ({
  label,
  value,
}) => (
  <div className="oc-row">
    <span className="oc-caps" style={{ width: 170, flex: "none" }}>
      {label}
    </span>
    <span
      className="oc-mono"
      style={{ fontSize: 12, color: "var(--oc-text-2)" }}
    >
      {value}
    </span>
  </div>
);

export const SettingsScreen: React.FC<SettingsScreenProps> = ({
  performanceProfile,
  onPerformanceProfileChange,
  isLight,
  onToggleTheme,
  data,
}) => {
  const [snapshots, setSnapshots] = useState<SnapshotRecord[]>([]);
  const [storageStats, setStorageStats] = useState<StorageStats | null>(null);
  const [showPurgeModal, setShowPurgeModal] = useState(false);
  const [purgeInput, setPurgeInput] = useState("");
  const [isPurging, setIsPurging] = useState(false);
  const [purgeError, setPurgeError] = useState<string | null>(null);
  const [purgeSuccess, setPurgeSuccess] = useState<string | null>(null);

  const loadStorageStats = () => {
    api
      .getStorageStats()
      .then(setStorageStats)
      .catch(() => undefined);
  };

  useEffect(() => {
    let alive = true;
    api
      .listSnapshots()
      .then((s) => alive && setSnapshots(s))
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [data.snapshotEpoch]);

  useEffect(() => {
    loadStorageStats();
  }, [data.clips.length, data.snapshotEpoch]);

  const recording = Object.values(data.recordings).filter((r) => r.recording);
  const connected = Object.values(data.ingest).filter(
    (i) => i.state === "connected",
  ).length;

  const handlePurgeConfirm = async () => {
    if (purgeInput !== "PURGE" || isPurging) return;
    setIsPurging(true);
    setPurgeError(null);
    try {
      const res = await api.purgeStorage();
      setPurgeSuccess(
        `Purge complete: ${res.deleted_clips} un-protected clips deleted, ${formatBytes(res.bytes_freed)} space freed.`,
      );
      setShowPurgeModal(false);
      setPurgeInput("");
      loadStorageStats();
    } catch (err) {
      setPurgeError(err instanceof Error ? err.message : String(err));
    } finally {
      setIsPurging(false);
    }
  };

  return (
    <div style={{ maxWidth: 820 }}>
      <div className="oc-panel">
        <div className="oc-panel__head">
          <div>
            <div className="oc-rail">Section</div>
            <div
              style={{
                fontSize: 16,
                fontWeight: 700,
                color: "var(--oc-paper)",
                marginTop: 2,
              }}
            >
              Playback &amp; Decoding
            </div>
          </div>
        </div>

        <Row
          label="Performance profile"
          hint="Wall decodes every tile at full rate. Embedded caps the roster to four tiles for a host page that is sharing the decoder."
        >
          <div
            className="oc-segmented"
            role="group"
            aria-label="Performance profile"
          >
            {(["wall", "embedded"] as PerformanceProfile[]).map((p) => (
              <button
                key={p}
                type="button"
                className="oc-segmented__opt"
                aria-pressed={performanceProfile === p}
                onClick={() => onPerformanceProfileChange(p)}
              >
                {p === "wall" ? "Wall" : "Embedded"}
              </button>
            ))}
          </div>
        </Row>

        <Row
          label="Light theme"
          hint="The control room runs dark. Light is for daylight desks and printed handover sheets."
        >
          <button
            type="button"
            className="oc-toggle"
            role="switch"
            aria-checked={isLight}
            aria-label="Toggle light theme"
            onClick={onToggleTheme}
          >
            <span className="oc-toggle__knob" />
          </button>
        </Row>
      </div>

      <div className="oc-panel" style={{ marginTop: 18 }}>
        <div className="oc-panel__head">
          <div>
            <div className="oc-rail">Section</div>
            <div
              style={{
                fontSize: 16,
                fontWeight: 700,
                color: "var(--oc-paper)",
                marginTop: 2,
              }}
            >
              Server
            </div>
          </div>
          <span
            className="oc-pill"
            style={{
              color: data.online ? "var(--oc-clear)" : "var(--oc-target)",
            }}
          >
            {data.online ? "Linked" : "Offline"}
          </span>
        </div>
        <Fact label="Endpoint" value="/api/v1 → cerberus-server :8080" />
        <Fact label="Cameras" value={data.streams.length} />
        <Fact
          label="Cameras ingesting"
          value={`${connected} / ${Object.keys(data.ingest).length}`}
        />
        <Fact label="Restreams" value={Object.keys(data.restreams).length} />
        <Fact
          label="Recording now"
          value={
            recording.length
              ? recording.map((r) => `${r.mode}`).join(", ")
              : "none"
          }
        />
      </div>

      <div className="oc-panel" style={{ marginTop: 18 }}>
        <div className="oc-panel__head">
          <div>
            <div className="oc-rail">Section</div>
            <div
              style={{
                fontSize: 16,
                fontWeight: 700,
                color: "var(--oc-paper)",
                marginTop: 2,
              }}
            >
              Storage &amp; Retention
            </div>
          </div>
          <span
            className="oc-pill"
            style={{
              color: "var(--oc-clear)",
            }}
          >
            {storageStats?.retention_days ?? 7}-day retention active
          </span>
        </div>

        {purgeSuccess && (
          <div
            className="oc-row"
            style={{
              color: "var(--oc-clear)",
              fontSize: 13,
              background: "rgba(16, 185, 129, 0.1)",
              borderLeft: "3px solid var(--oc-clear)",
            }}
          >
            {purgeSuccess}
          </div>
        )}

        {storageStats ? (
          <>
            <Fact
              label="Total recorded volume"
              value={formatBytes(storageStats.total_bytes)}
            />
            <Fact
              label="Disk capacity"
              value={`${formatBytes(storageStats.disk_available_bytes)} available / ${formatBytes(storageStats.disk_total_bytes)} total`}
            />
            <Fact
              label="Indexed clips"
              value={`${storageStats.total_clips} clips`}
            />
            <Fact
              label="Stills stored"
              value={`${snapshots.length} snapshots`}
            />
            <Fact
              label="Retention policy"
              value={`Rolling ${storageStats.retention_days ?? 7}-day window (protected & active files preserved)`}
            />
            <Fact
              label="Disk endurance"
              value={
                storageStats.days_remaining > 0
                  ? `${storageStats.days_remaining.toFixed(1)} days remaining`
                  : "Stable"
              }
            />
          </>
        ) : (
          <Fact
            label="Storage stats"
            value="Loading filesystem statistics..."
          />
        )}

        <Row
          label="Purge unprotected storage"
          hint="Permanently evict all un-protected recordings and snapshots. Protected clips and active recordings are safely preserved."
        >
          <button
            type="button"
            className="oc-btn oc-btn--danger"
            onClick={() => {
              setPurgeSuccess(null);
              setPurgeError(null);
              setPurgeInput("");
              setShowPurgeModal(true);
            }}
          >
            Purge storage
          </button>
        </Row>
      </div>

      {showPurgeModal && (
        <Modal
          eyebrow="Destructive"
          title="Purge Unprotected Storage"
          onClose={() => {
            setShowPurgeModal(false);
            setPurgeInput("");
            setPurgeError(null);
          }}
          footer={
            <>
              <button
                type="button"
                className="oc-btn oc-btn--ghost"
                onClick={() => {
                  setShowPurgeModal(false);
                  setPurgeInput("");
                  setPurgeError(null);
                }}
              >
                Cancel
              </button>
              <button
                type="button"
                className="oc-btn oc-btn--danger"
                onClick={handlePurgeConfirm}
                disabled={purgeInput !== "PURGE" || isPurging}
              >
                {isPurging ? "Purging..." : "Confirm Purge"}
              </button>
            </>
          }
        >
          {purgeError && <div className="oc-error">{purgeError}</div>}
          <p
            style={{
              fontSize: 14,
              color: "var(--oc-text-2)",
              marginBottom: 16,
              lineHeight: 1.5,
            }}
          >
            This action permanently deletes all recorded clips and snapshots
            that are <strong>not marked as protected</strong>. Protected clips
            and ongoing recording sessions will not be deleted.
          </p>
          <div style={{ marginBottom: 12 }}>
            <label
              htmlFor="purge-confirm-input"
              style={{
                display: "block",
                fontSize: 12,
                fontWeight: 600,
                color: "var(--oc-text)",
                marginBottom: 6,
              }}
            >
              Type <strong style={{ color: "var(--oc-danger)" }}>PURGE</strong>{" "}
              to confirm:
            </label>
            <input
              id="purge-confirm-input"
              type="text"
              className="oc-input"
              value={purgeInput}
              onChange={(e) => setPurgeInput(e.target.value)}
              placeholder="PURGE"
              autoFocus
            />
          </div>
        </Modal>
      )}
    </div>
  );
};
