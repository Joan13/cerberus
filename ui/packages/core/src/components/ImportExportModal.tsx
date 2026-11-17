import React, { useState } from "react";
import { Modal } from "./Modal";
import { Icon } from "./Icon";
import * as api from "../api/client";
import type { ExportFormat } from "../api/client";

interface ImportExportModalProps {
  onDone: () => void;
  onClose: () => void;
}

const FORMATS: ExportFormat[] = ["json", "yaml", "csv"];

export const ImportExportModal: React.FC<ImportExportModalProps> = ({
  onDone,
  onClose,
}) => {
  const [tab, setTab] = useState<"export" | "import">("export");
  const [format, setFormat] = useState<ExportFormat>("json");
  const [includeCredentials, setIncludeCredentials] = useState(false);
  const [payload, setPayload] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const doExport = async () => {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const text = await api.exportStreams(format, includeCredentials);
      setPayload(text);
      setNotice(
        includeCredentials
          ? "Exported with credentials. This text contains real passwords."
          : "Exported with credentials redacted. This file cannot be re-imported as is.",
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const download = () => {
    const blob = new Blob([payload], { type: "text/plain" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = `streams.${format}`;
    a.click();
    URL.revokeObjectURL(a.href);
  };

  const doImport = async () => {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await api.importStreams(payload, format);
      setNotice(`Imported ${res.imported_count} camera(s).`);
      onDone();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      eyebrow="Configuration"
      title="Import / Export streams"
      onClose={onClose}
      wide
      footer={
        <>
          <button
            type="button"
            className="oc-btn oc-btn--ghost"
            onClick={onClose}
          >
            Close
          </button>
          {tab === "export" ? (
            <>
              <button
                type="button"
                className="oc-btn oc-btn--outline"
                onClick={download}
                disabled={!payload}
              >
                <Icon name="download" size={14} />
                Download
              </button>
              <button
                type="button"
                className="oc-btn oc-btn--primary"
                onClick={doExport}
                disabled={busy}
              >
                {busy ? "Exporting" : "Export"}
              </button>
            </>
          ) : (
            <button
              type="button"
              className="oc-btn oc-btn--primary"
              onClick={doImport}
              disabled={busy || !payload.trim()}
            >
              {busy ? "Importing" : "Import"}
            </button>
          )}
        </>
      }
    >
      <div
        className="oc-segmented"
        style={{ marginBottom: 18 }}
        role="group"
        aria-label="Mode"
      >
        {(["export", "import"] as const).map((t) => (
          <button
            key={t}
            type="button"
            className="oc-segmented__opt"
            aria-pressed={tab === t}
            onClick={() => {
              setTab(t);
              setError(null);
              setNotice(null);
            }}
          >
            {t === "export" ? "Export" : "Import"}
          </button>
        ))}
      </div>

      {error && <div className="oc-error">{error}</div>}

      <div className="oc-field">
        <label className="oc-field__label" htmlFor="f-format">
          Format
        </label>
        <select
          id="f-format"
          className="oc-select"
          value={format}
          onChange={(e) => setFormat(e.target.value as ExportFormat)}
        >
          {FORMATS.map((f) => (
            <option key={f} value={f}>
              {f.toUpperCase()}
            </option>
          ))}
        </select>
      </div>

      {tab === "export" && (
        <label className="oc-check" style={{ marginBottom: 16 }}>
          <input
            type="checkbox"
            checked={includeCredentials}
            onChange={(e) => setIncludeCredentials(e.target.checked)}
          />
          <span>
            Include credentials. Required if you intend to re-import this file,
            because a redacted export restores cameras without their passwords.
            The file will hold secrets in clear text, so treat it accordingly.
          </span>
        </label>
      )}

      {notice && (
        <div
          className="oc-caps"
          style={{
            marginBottom: 12,
            color: includeCredentials ? "var(--oc-caution)" : "var(--oc-label)",
          }}
        >
          {notice}
        </div>
      )}

      <div className="oc-field">
        <label className="oc-field__label" htmlFor="f-payload">
          {tab === "export" ? "Exported payload" : "Paste configuration"}
        </label>
        <textarea
          id="f-payload"
          className="oc-textarea"
          value={payload}
          onChange={(e) => setPayload(e.target.value)}
          placeholder={
            tab === "export"
              ? "Press Export to generate"
              : "Paste JSON, YAML or CSV here"
          }
          spellCheck={false}
        />
      </div>
    </Modal>
  );
};
