import React, { useMemo, useState } from "react";
import type { CerberusData } from "../api/useCerberus";
import { useCerberus } from "../api/useCerberus";
import { Icon } from "./Icon";

export interface ActiveClientsViewerProps {
  data?: CerberusData;
}

const kb = (bytes: number) => {
  if (bytes >= 1024 * 1024 * 1024)
    return `${(bytes / 1024 ** 3).toFixed(1)} GB`;
  if (bytes >= 1024 * 1024) return `${(bytes / 1024 ** 2).toFixed(1)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(0)} KB`;
  return `${bytes} B`;
};

const since = (iso: string) => {
  const t = new Date(iso).getTime();
  if (Number.isNaN(t)) return "—";
  const mins = Math.max(0, Math.floor((Date.now() - t) / 60000));
  if (mins < 60) return `${mins}m`;
  const h = Math.floor(mins / 60);
  return `${h}h ${mins % 60}m`;
};

export const ActiveClientsViewer: React.FC<ActiveClientsViewerProps> = ({
  data,
}) => {
  const own = useCerberus(5000, !data);
  const store = data ?? own;
  const [filter, setFilter] = useState("all");
  const [busy, setBusy] = useState<string | null>(null);
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const getRestreamUrl = (streamId: string) => {
    const host = window.location.hostname || "localhost";
    return `${window.location.protocol}//${host}:8080/api/v1/streams/${streamId}/live.mjpeg`;
  };

  const copyUrl = (id: string, url: string) => {
    navigator.clipboard?.writeText(url);
    setCopiedId(id);
    setTimeout(() => setCopiedId(null), 2000);
  };

  const nameOf = (streamId: string) =>
    store.streams.find((s) => s.id === streamId)?.name ?? streamId;

  const restreams = useMemo(
    () => Object.values(store.restreams),
    [store.restreams],
  );

  const peers = useMemo(
    () =>
      restreams
        .filter((r) => filter === "all" || r.stream_id === filter)
        .flatMap((r) =>
          (r.active_clients ?? []).map((c) => ({ client: c, restream: r })),
        ),
    [restreams, filter],
  );

  const totalBitrate = peers.reduce(
    (sum, p) => sum + (p.client.bitrate_kbps || 0),
    0,
  );

  const drop = async (streamId: string, clientId: string) => {
    setBusy(clientId);
    try {
      await store.disconnectPeer(streamId, clientId);
    } catch {
      // surfaced by the banner
    } finally {
      setBusy(null);
    }
  };

  // Even with nobody watching, an operator needs the endpoint list: these are
  // the URLs they hand out.
  const endpointTable = restreams.length > 0 && (
    <div className="oc-panel oc-table-wrap">
      <table className="oc-table">
        <thead>
          <tr>
            <th>Camera</th>
            <th>Endpoint</th>
            <th>Upstream</th>
            <th style={{ textAlign: "right" }}>Total connections</th>
          </tr>
        </thead>
        <tbody>
          {restreams.map((r) => (
            <tr key={r.stream_id}>
              <td>
                <span className="oc-name">{nameOf(r.stream_id)}</span>
              </td>
              <td>
                <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                  <span className="oc-url" style={{ wordBreak: "break-all" }}>
                    {getRestreamUrl(r.stream_id)}
                  </span>
                  <button
                    type="button"
                    className="oc-btn oc-btn--ghost oc-btn--xs"
                    onClick={() =>
                      copyUrl(r.stream_id, getRestreamUrl(r.stream_id))
                    }
                    title="Copy full restream URL"
                    style={{
                      padding: "2px 8px",
                      fontSize: 11,
                      cursor: "pointer",
                    }}
                  >
                    {copiedId === r.stream_id ? "Copied!" : "Copy"}
                  </button>
                </div>
              </td>
              <td>
                <span style={{ display: "flex", alignItems: "center", gap: 7 }}>
                  <span
                    className="oc-dot"
                    style={{
                      width: 7,
                      height: 7,
                      background: r.upstream_active
                        ? "var(--oc-clear)"
                        : "var(--oc-target)",
                    }}
                  />
                  {r.upstream_active ? "Active" : r.upstream_error || "Down"}
                </span>
              </td>
              <td style={{ textAlign: "right" }} className="oc-mono">
                {r.total_connections}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );

  return (
    <div>
      {store.error && (
        <div className="oc-alert" role="alert">
          <Icon name="alert" size={16} />
          <span>{store.error}</span>
          <button
            type="button"
            className="oc-btn oc-btn--outline oc-btn--sm"
            onClick={() => void store.refresh()}
          >
            Retry
          </button>
        </div>
      )}

      <div className="oc-health" style={{ marginTop: 0, marginBottom: 18 }}>
        <div className="oc-health__cell">
          <span
            className="oc-dot"
            style={{ width: 8, height: 8, background: "var(--oc-clear)" }}
          />
          <span className="oc-health__val">{restreams.length}</span>
          <span className="oc-caps">Restreams</span>
        </div>
        <div className="oc-health__cell">
          <span
            className="oc-dot"
            style={{ width: 8, height: 8, background: "var(--oc-caution)" }}
          />
          <span className="oc-health__val">{peers.length}</span>
          <span className="oc-caps">Connected peers</span>
        </div>
        <div className="oc-health__cell">
          <span
            className="oc-dot"
            style={{ width: 8, height: 8, background: "var(--oc-clear)" }}
          />
          <span className="oc-health__val">
            {(totalBitrate / 1024).toFixed(1)}
          </span>
          <span className="oc-caps">Mbps outbound</span>
        </div>
      </div>

      <div className="oc-toolbar">
        <select
          className="oc-select"
          style={{ width: "auto", minWidth: 200 }}
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          aria-label="Filter by camera"
        >
          <option value="all">All restreams</option>
          {restreams.map((r) => (
            <option key={r.stream_id} value={r.stream_id}>
              {nameOf(r.stream_id)}
            </option>
          ))}
        </select>
        <div className="oc-toolbar__spacer" />
        <button
          type="button"
          className="oc-btn oc-btn--outline oc-btn--sm"
          onClick={() => void store.refresh()}
        >
          Refresh
        </button>
      </div>

      {endpointTable}

      <div style={{ marginTop: endpointTable ? 22 : 0 }}>
        <div className="oc-rail" style={{ marginBottom: 8 }}>
          Connected Peers
        </div>
        {peers.length === 0 ? (
          <div className="oc-empty" style={{ marginBottom: 18 }}>
            <div className="oc-caps" style={{ marginBottom: 6 }}>
              {store.loading
                ? "Loading peers"
                : "No downstream peers connected"}
            </div>
            <div style={{ fontSize: 13 }}>
              A peer appears here as soon as a client pulls one of the endpoints
              above.
            </div>
          </div>
        ) : (
          <div className="oc-panel oc-table-wrap">
            <table className="oc-table">
              <thead>
                <tr>
                  <th>Camera</th>
                  <th>Endpoint</th>
                  <th>Peer</th>
                  <th>Connected</th>
                  <th>Sent</th>
                  <th>Bitrate</th>
                  <th style={{ textAlign: "right" }}>Action</th>
                </tr>
              </thead>
              <tbody>
                {peers.map(({ client, restream }) => (
                  <tr key={client.client_id}>
                    <td>
                      <span className="oc-name">
                        {nameOf(restream.stream_id)}
                      </span>
                    </td>
                    <td>
                      <span className="oc-url">
                        :{restream.port}
                        {restream.slug}
                      </span>
                    </td>
                    <td className="oc-mono" style={{ fontSize: 12 }}>
                      {client.identity}
                    </td>
                    <td>{since(client.connected_at)}</td>
                    <td className="oc-mono" style={{ fontSize: 12 }}>
                      {kb(client.bytes_sent)}
                    </td>
                    <td className="oc-mono" style={{ fontSize: 12 }}>
                      {client.bitrate_kbps >= 1000
                        ? `${(client.bitrate_kbps / 1000).toFixed(1)} Mbps`
                        : `${Math.round(client.bitrate_kbps)} kbps`}
                    </td>
                    <td>
                      <div className="oc-table__actions">
                        <button
                          type="button"
                          className="oc-btn oc-btn--danger oc-btn--sm"
                          onClick={() =>
                            drop(restream.stream_id, client.client_id)
                          }
                          disabled={busy === client.client_id}
                        >
                          {busy === client.client_id
                            ? "Dropping"
                            : "Disconnect"}
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
};
