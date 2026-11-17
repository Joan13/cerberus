import React, { useState } from "react";
import type {
  StreamConfig,
  StreamProtocol,
  CredentialType,
} from "../types/stream";
import { Modal } from "./Modal";

interface AddEditStreamModalProps {
  stream?: StreamConfig | null;
  onSave: (cfg: Partial<StreamConfig>) => Promise<void> | void;
  onClose: () => void;
}

const PROTOCOLS: StreamProtocol[] = ["RTSP", "RTSPS", "MJPEG"];
const CRED_TYPES: CredentialType[] = [
  "none",
  "basic",
  "digest",
  "bearer",
  "in_url",
];

/** Infer protocol from URL scheme so the user doesn't have to pick manually. */
function detectProtocol(rawUrl: string): StreamProtocol | null {
  try {
    const scheme = new URL(rawUrl).protocol.replace(":", "").toLowerCase();
    if (scheme === "rtsps") return "RTSPS";
    if (scheme === "http" || scheme === "https") return "MJPEG";
    if (scheme === "rtsp") return "RTSP";
  } catch {
    /* invalid URL, ignore */
  }
  return null;
}

export const AddEditStreamModal: React.FC<AddEditStreamModalProps> = ({
  stream,
  onSave,
  onClose,
}) => {
  const editing = !!stream?.id;
  const [name, setName] = useState(stream?.name ?? "");
  const [url, setUrl] = useState(stream?.url ?? "");
  const [protocol, setProtocol] = useState<StreamProtocol>(
    stream?.protocol ?? "RTSP",
  );
  // Track whether the user explicitly chose a protocol so auto-detection
  // only overrides the default, never a deliberate choice.
  const [protocolTouched, setProtocolTouched] = useState(editing);

  const handleUrlChange = (value: string) => {
    setUrl(value);
    if (!protocolTouched) {
      const detected = detectProtocol(value);
      if (detected) setProtocol(detected);
    }
  };
  const [enabled, setEnabled] = useState(stream?.enabled ?? true);
  const [tags, setTags] = useState((stream?.tags ?? []).join(", "));
  const [credType, setCredType] = useState<CredentialType>(
    stream?.credentials?.type ?? "none",
  );
  const [username, setUsername] = useState(stream?.credentials?.username ?? "");
  const [password, setPassword] = useState(stream?.credentials?.password ?? "");
  const [token, setToken] = useState(stream?.credentials?.token ?? "");
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);

    if (!name.trim()) return setError("Name is required.");
    if (!url.trim()) return setError("Source URL is required.");

    setSaving(true);
    try {
      await onSave({
        name: name.trim(),
        url: url.trim(),
        protocol,
        enabled,
        tags: tags
          .split(",")
          .map((t) => t.trim())
          .filter(Boolean),
        credentials: {
          type: credType,
          username: username || undefined,
          // The server keeps the stored secret when it sees the redaction
          // sentinel, so an untouched field never overwrites a real password.
          password: password || undefined,
          token: token || undefined,
        },
      });
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      eyebrow={editing ? "Edit camera" : "New camera"}
      title={editing ? name || "Edit camera" : "Add camera stream"}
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
            type="submit"
            form="stream-form"
            className="oc-btn oc-btn--primary"
            disabled={saving}
          >
            {saving ? "Saving" : editing ? "Save changes" : "Add camera"}
          </button>
        </>
      }
    >
      <form id="stream-form" onSubmit={submit}>
        {error && <div className="oc-error">{error}</div>}

        <div className="oc-field">
          <label className="oc-field__label" htmlFor="f-name">
            Name
          </label>
          <input
            id="f-name"
            className="oc-input"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="North Gate"
          />
        </div>

        <div className="oc-field">
          <label className="oc-field__label" htmlFor="f-url">
            Source URL
          </label>
          <input
            id="f-url"
            className="oc-input"
            value={url}
            onChange={(e) => handleUrlChange(e.target.value)}
            placeholder="rtsp://192.168.1.100:554/stream"
          />
        </div>

        <div className="oc-grid-2">
          <div className="oc-field">
            <label className="oc-field__label" htmlFor="f-proto">
              Protocol
            </label>
            <select
              id="f-proto"
              className="oc-select"
              value={protocol}
              onChange={(e) => {
                setProtocol(e.target.value as StreamProtocol);
                setProtocolTouched(true);
              }}
            >
              {PROTOCOLS.map((p) => (
                <option key={p} value={p}>
                  {p}
                </option>
              ))}
            </select>
          </div>

          <div className="oc-field">
            <label className="oc-field__label" htmlFor="f-cred">
              Authentication
            </label>
            <select
              id="f-cred"
              className="oc-select"
              value={credType}
              onChange={(e) => setCredType(e.target.value as CredentialType)}
            >
              {CRED_TYPES.map((c) => (
                <option key={c} value={c}>
                  {c}
                </option>
              ))}
            </select>
          </div>
        </div>

        {(credType === "basic" ||
          credType === "digest" ||
          credType === "in_url") && (
          <div className="oc-grid-2">
            <div className="oc-field">
              <label className="oc-field__label" htmlFor="f-user">
                Username
              </label>
              <input
                id="f-user"
                className="oc-input"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                autoComplete="off"
              />
            </div>
            <div className="oc-field">
              <label className="oc-field__label" htmlFor="f-pass">
                Password
              </label>
              <input
                id="f-pass"
                className="oc-input"
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                autoComplete="new-password"
              />
              {editing && (
                <div className="oc-field__hint">
                  Leave as it is to keep the stored password.
                </div>
              )}
            </div>
          </div>
        )}

        {credType === "bearer" && (
          <div className="oc-field">
            <label className="oc-field__label" htmlFor="f-token">
              Bearer token
            </label>
            <input
              id="f-token"
              className="oc-input"
              type="password"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              autoComplete="off"
            />
          </div>
        )}

        <div className="oc-field">
          <label className="oc-field__label" htmlFor="f-tags">
            Tags
          </label>
          <input
            id="f-tags"
            className="oc-input"
            value={tags}
            onChange={(e) => setTags(e.target.value)}
            placeholder="perimeter, exterior"
          />
          <div className="oc-field__hint">
            Comma separated. Tags drive the wall presets and filters.
          </div>
        </div>

        <label className="oc-check">
          <input
            type="checkbox"
            checked={enabled}
            onChange={(e) => setEnabled(e.target.checked)}
          />
          <span>
            Enabled. A disabled camera stays configured but leaves the wall
            rotation.
          </span>
        </label>
      </form>
    </Modal>
  );
};
