import React, { useCallback, useEffect, useState } from "react";
import type { DiscoveredDevice, StreamConfig } from "../types/stream";
import { Modal } from "./Modal";
import { Icon } from "./Icon";
import * as api from "../api/client";

interface OnvifDiscoveryModalProps {
  onAdd: (cfg: Partial<StreamConfig>) => Promise<void> | void;
  onClose: () => void;
}

export const OnvifDiscoveryModal: React.FC<OnvifDiscoveryModalProps> = ({
  onAdd,
  onClose,
}) => {
  const [devices, setDevices] = useState<DiscoveredDevice[]>([]);
  const [scanning, setScanning] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [added, setAdded] = useState<Record<string, boolean>>({});
  const [scanned, setScanned] = useState(false);

  const runScan = useCallback(async () => {
    setError(null);
    try {
      setDevices(await api.discoverOnvif());
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setScanning(false);
      setScanned(true);
    }
  }, []);

  const scan = () => {
    setScanning(true);
    void runScan();
  };

  useEffect(() => {
    // Discovery starts as the dialog opens; the state it writes lands after the
    // network round trip, not synchronously during the effect.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    void runScan();
  }, [runScan]);

  const add = async (d: DiscoveredDevice) => {
    await onAdd({
      name: d.name || d.model || d.address,
      url: d.rtsp_url,
      protocol: "RTSP",
      enabled: true,
      tags: d.manufacturer ? [d.manufacturer.toLowerCase()] : [],
      credentials: { type: "none" },
    });
    setAdded((prev) => ({ ...prev, [d.id]: true }));
  };

  return (
    <Modal
      eyebrow="Discovery"
      title="ONVIF devices on the network"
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
          <button
            type="button"
            className="oc-btn oc-btn--outline"
            onClick={scan}
            disabled={scanning}
          >
            <Icon name="search-devices" size={14} />
            {scanning ? "Scanning" : "Scan again"}
          </button>
        </>
      }
    >
      {error && <div className="oc-error">{error}</div>}

      {scanning && <div className="oc-caps">Probing the local network</div>}

      {!scanning && scanned && devices.length === 0 && !error && (
        <div className="oc-empty">
          <div className="oc-caps" style={{ marginBottom: 6 }}>
            No devices answered
          </div>
          <div style={{ fontSize: 13 }}>
            ONVIF discovery uses multicast on the server's own network. Cameras
            on another subnet have to be added by URL.
          </div>
        </div>
      )}

      {devices.length > 0 && (
        <div className="oc-table-wrap">
          <table className="oc-table">
            <thead>
              <tr>
                <th>Device</th>
                <th>Address</th>
                <th>RTSP URL</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {devices.map((d) => (
                <tr key={d.id}>
                  <td>
                    <div className="oc-name">
                      {d.name || d.model || "Unnamed"}
                    </div>
                    <div style={{ fontSize: 11, color: "var(--oc-label-2)" }}>
                      {[d.manufacturer, d.model].filter(Boolean).join(" · ")}
                    </div>
                  </td>
                  <td className="oc-mono" style={{ fontSize: 12 }}>
                    {d.address}
                  </td>
                  <td>
                    <span className="oc-url">{d.rtsp_url}</span>
                  </td>
                  <td className="oc-table__actions">
                    <button
                      type="button"
                      className="oc-btn oc-btn--outline oc-btn--sm"
                      onClick={() => add(d)}
                      disabled={added[d.id]}
                    >
                      {added[d.id] ? (
                        <Icon name="check" size={14} />
                      ) : (
                        <Icon name="plus" size={14} />
                      )}
                      {added[d.id] ? "Added" : "Add"}
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Modal>
  );
};
