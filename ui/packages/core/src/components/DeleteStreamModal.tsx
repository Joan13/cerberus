import React, { useState } from "react";
import type { StreamConfig } from "../types/stream";
import { Modal } from "./Modal";

interface DeleteStreamModalProps {
  stream: StreamConfig;
  onConfirm: (purgeStorage: boolean) => Promise<void> | void;
  onClose: () => void;
}

export const DeleteStreamModal: React.FC<DeleteStreamModalProps> = ({
  stream,
  onConfirm,
  onClose,
}) => {
  const [purge, setPurge] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const confirm = async () => {
    setBusy(true);
    setError(null);
    try {
      await onConfirm(purge);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setBusy(false);
    }
  };

  return (
    <Modal
      eyebrow="Destructive"
      title={`Delete ${stream.name}?`}
      onClose={onClose}
      footer={
        <>
          <button
            type="button"
            className="oc-btn oc-btn--ghost"
            onClick={onClose}
          >
            Cancel
          </button>
          <button
            type="button"
            className="oc-btn oc-btn--danger"
            onClick={confirm}
            disabled={busy}
          >
            {busy ? "Deleting" : "Delete camera"}
          </button>
        </>
      }
    >
      {error && <div className="oc-error">{error}</div>}
      <p style={{ fontSize: 14, color: "var(--oc-text-2)", marginBottom: 16 }}>
        This removes the camera from the wall and stops its restream. The action
        cannot be undone.
      </p>
      <div className="oc-panel" style={{ marginBottom: 18 }}>
        <div className="oc-row">
          <span className="oc-caps" style={{ width: 90, flex: "none" }}>
            Source
          </span>
          <span className="oc-url">{stream.url}</span>
        </div>
      </div>
      <label className="oc-check">
        <input
          type="checkbox"
          checked={purge}
          onChange={(e) => setPurge(e.target.checked)}
        />
        <span>
          Also purge recorded footage and snapshots for this camera. Leave
          unchecked to keep the archive on disk.
        </span>
      </label>
    </Modal>
  );
};
