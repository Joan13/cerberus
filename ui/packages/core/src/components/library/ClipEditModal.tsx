import React, { useState } from "react";
import type { Clip } from "../../api/client";
import { Icon } from "../Icon";

export interface ClipEditModalProps {
  clip: Clip;
  cameraName: string;
  onSave: (update: {
    name?: string;
    protected?: boolean;
    notes?: string;
    tags?: string[];
  }) => Promise<void>;
  onClose: () => void;
}

export const ClipEditModal: React.FC<ClipEditModalProps> = ({
  clip,
  cameraName,
  onSave,
  onClose,
}) => {
  const [name, setName] = useState(clip.name || "");
  const [isProtected, setIsProtected] = useState(clip.protected || false);
  const [notes, setNotes] = useState(clip.notes || "");
  const [tagsInput, setTagsInput] = useState((clip.tags || []).join(", "));
  const [isSaving, setIsSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setIsSaving(true);
    setError(null);
    try {
      const tags = tagsInput
        .split(",")
        .map((t) => t.trim())
        .filter(Boolean);

      await onSave({
        name: name.trim() || undefined,
        protected: isProtected,
        notes: notes.trim() || undefined,
        tags,
      });
      onClose();
    } catch (err: unknown) {
      setError(
        err instanceof Error ? err.message : "Failed to save clip metadata",
      );
    } finally {
      setIsSaving(false);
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
        className="oc-modal oc-clip-edit-modal"
        onClick={(e) => e.stopPropagation()}
        data-testid="clip-edit-modal"
        style={{ maxWidth: 520, width: "90%" }}
      >
        <div className="oc-modal__head">
          <div
            className="oc-modal__title"
            style={{ display: "flex", alignItems: "center", gap: 8 }}
          >
            <Icon name="edit" size={16} />
            <span>EDIT CLIP METADATA</span>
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

        <form
          onSubmit={handleSubmit}
          className="oc-modal__body"
          style={{ display: "flex", flexDirection: "column", gap: 16 }}
        >
          {error && <div className="oc-alert oc-alert--danger">{error}</div>}

          <div
            style={{
              fontSize: 12,
              color: "var(--oc-muted)",
              display: "flex",
              gap: 16,
            }}
          >
            <div>
              <strong>Camera:</strong> {cameraName}
            </div>
            <div>
              <strong>ID:</strong> {clip.id}
            </div>
            <div>
              <strong>Type:</strong>{" "}
              <span className="oc-caps">{clip.type}</span>
            </div>
          </div>

          <div className="oc-field">
            <label className="oc-label" htmlFor="clip-name-input">
              Clip Name / Title
            </label>
            <input
              id="clip-name-input"
              type="text"
              className="oc-input"
              placeholder="e.g. Gate Incident, Delivery Truck"
              value={name}
              onChange={(e) => setName(e.target.value)}
              autoFocus
            />
          </div>

          <div className="oc-field">
            <label className="oc-label" htmlFor="clip-notes-input">
              Notes & Description
            </label>
            <textarea
              id="clip-notes-input"
              className="oc-input"
              rows={3}
              placeholder="Add investigator notes or incident summary..."
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
              style={{ resize: "vertical" }}
            />
          </div>

          <div className="oc-field">
            <label className="oc-label" htmlFor="clip-tags-input">
              Tags (comma separated)
            </label>
            <input
              id="clip-tags-input"
              type="text"
              className="oc-input"
              placeholder="e.g. security, suspect, delivery"
              value={tagsInput}
              onChange={(e) => setTagsInput(e.target.value)}
            />
          </div>

          <div
            style={{
              display: "flex",
              alignItems: "center",
              gap: 12,
              padding: "12px 14px",
              background: isProtected
                ? "rgba(235, 179, 56, 0.12)"
                : "var(--oc-surface-alt, rgba(255, 255, 255, 0.03))",
              border: `1px solid ${isProtected ? "var(--oc-warn, #ebb338)" : "var(--oc-border)"}`,
              borderRadius: 6,
              cursor: "pointer",
              transition: "all 0.15s ease",
            }}
            onClick={() => setIsProtected(!isProtected)}
          >
            <input
              type="checkbox"
              id="clip-protected-checkbox"
              checked={isProtected}
              onChange={(e) => setIsProtected(e.target.checked)}
              style={{ width: 16, height: 16, cursor: "pointer" }}
              onClick={(e) => e.stopPropagation()}
            />
            <div style={{ flex: 1 }}>
              <label
                htmlFor="clip-protected-checkbox"
                style={{
                  display: "flex",
                  alignItems: "center",
                  gap: 6,
                  fontWeight: 600,
                  fontSize: 13,
                  cursor: "pointer",
                  color: isProtected ? "var(--oc-warn, #ebb338)" : "inherit",
                }}
              >
                <Icon name={isProtected ? "lock" : "unlock"} size={14} />
                <span>Protect from automatic retention deletion</span>
              </label>
              <div
                style={{ fontSize: 11, color: "var(--oc-muted)", marginTop: 2 }}
              >
                Protected clips are permanently preserved and will never be
                pruned by disk quotas or age limits.
              </div>
            </div>
          </div>

          <div
            className="oc-modal__actions"
            style={{
              display: "flex",
              justifyContent: "flex-end",
              gap: 10,
              marginTop: 8,
            }}
          >
            <button
              type="button"
              className="oc-btn oc-btn--ghost oc-btn--sm"
              onClick={onClose}
              disabled={isSaving}
            >
              Cancel
            </button>
            <button
              type="submit"
              className="oc-btn oc-btn--primary oc-btn--sm"
              disabled={isSaving}
            >
              {isSaving ? "Saving..." : "Save Changes"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
