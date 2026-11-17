import React, { useEffect, useState, useRef } from "react";
import { Icon } from "@cerberus/core";
import { useAuth } from "../context/AuthContext";

interface HeaderProps {
  eyebrow: string;
  title: string;
  backendConnected?: boolean;
  alerts: number;
  peers?: number;
  onToggleMobileMenu?: () => void;
  isMobileMenuOpen?: boolean;
}

const pad = (n: number) => String(n).padStart(2, "0");

export const Header: React.FC<HeaderProps> = ({
  eyebrow,
  title,
  alerts,
  onToggleMobileMenu,
  isMobileMenuOpen,
}) => {
  const { user, logout } = useAuth();
  const [now, setNow] = useState(() => new Date());
  const [showAlerts, setShowAlerts] = useState(false);
  const alertsRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const t = window.setInterval(() => setNow(new Date()), 1000);
    return () => window.clearInterval(t);
  }, []);

  useEffect(() => {
    if (!showAlerts) return;
    const handleClickOutside = (e: MouseEvent) => {
      if (alertsRef.current && !alertsRef.current.contains(e.target as Node)) {
        setShowAlerts(false);
      }
    };
    document.addEventListener("mousedown", handleClickOutside);
    return () => document.removeEventListener("mousedown", handleClickOutside);
  }, [showAlerts]);

  const clock = `${pad(now.getHours())}:${pad(now.getMinutes())}:${pad(now.getSeconds())}`;
  const date = now
    .toLocaleDateString("en-GB", {
      day: "numeric",
      month: "short",
      year: "numeric",
    })
    .replace(/,/g, "");

  return (
    <header className="oc-header">
      <div style={{ display: "flex", alignItems: "center", minWidth: 0 }}>
        {onToggleMobileMenu && (
          <button
            type="button"
            className="oc-mobile-menu-btn"
            aria-label={
              isMobileMenuOpen ? "Close menu" : "Open navigation menu"
            }
            onClick={onToggleMobileMenu}
          >
            <Icon name={isMobileMenuOpen ? "close" : "menu"} size={18} />
          </button>
        )}
        <div className="oc-header__id">
          <div className="oc-rail" style={{ color: "var(--oc-label-2)" }}>
            CERBERUS // {eyebrow}
          </div>
          <h1 className="oc-header__title">{title}</h1>
        </div>
      </div>

      <div className="oc-header__tools">
        <div style={{ textAlign: "right", lineHeight: 1.25 }}>
          <div className="oc-clock">{clock}</div>
          <div className="oc-caps" style={{ marginTop: 2 }}>
            {date}
          </div>
        </div>

        <div className="oc-divider-v" />

        <div style={{ position: "relative" }} ref={alertsRef}>
          <button
            type="button"
            className={`oc-icon-btn${showAlerts ? " is-active" : ""}`}
            aria-label={`Alerts (${alerts})`}
            onClick={() => setShowAlerts((v) => !v)}
            title="System notifications & alerts"
          >
            <Icon name="bell" size={18} />
          </button>
          {alerts > 0 && (
            <span
              style={{
                position: "absolute",
                top: 6,
                right: 6,
                width: 7,
                height: 7,
                borderRadius: "50%",
                background: "var(--oc-caution)",
                border: "1.5px solid var(--oc-void)",
                pointerEvents: "none",
              }}
            />
          )}

          {showAlerts && (
            <div
              className="oc-panel"
              style={{
                position: "absolute",
                top: "calc(100% + 8px)",
                right: 0,
                width: 280,
                zIndex: 100,
                boxShadow: "0 8px 24px rgba(0, 0, 0, 0.5)",
                padding: "12px 14px",
              }}
            >
              <div
                className="oc-caps"
                style={{
                  fontSize: 10,
                  color: "var(--oc-label)",
                  marginBottom: 8,
                  display: "flex",
                  justifyContent: "space-between",
                  alignItems: "center",
                }}
              >
                <span>System Alerts</span>
                <span className="oc-pill">{alerts}</span>
              </div>
              {alerts === 0 ? (
                <div style={{ fontSize: 12, color: "var(--oc-text-dim)" }}>
                  No active system alerts. All enabled cameras are operating
                  normally.
                </div>
              ) : (
                <div style={{ fontSize: 12, color: "var(--oc-caution)" }}>
                  {alerts} camera(s) or upstream stream(s) are reporting faults
                  or currently disconnected.
                </div>
              )}
            </div>
          )}
        </div>

        <div className="oc-divider-v" />

        {/* User identity & logout */}
        {user && (
          <div
            style={{
              display: "flex",
              alignItems: "center",
              gap: 8,
              minWidth: 0,
            }}
          >
            <div style={{ textAlign: "right", lineHeight: 1.25, minWidth: 0 }}>
              <div
                className="oc-caps"
                style={{
                  fontWeight: 600,
                  fontSize: 11,
                  color: "var(--oc-paper)",
                  overflow: "hidden",
                  textOverflow: "ellipsis",
                  whiteSpace: "nowrap",
                  maxWidth: 90,
                }}
                title={user.username}
              >
                {user.username}
              </div>
              <div
                className="oc-caps"
                style={{
                  fontSize: 9,
                  color: "var(--oc-label-2)",
                  marginTop: 1,
                }}
              >
                {user.role}
              </div>
            </div>
            <button
              id="logout-btn"
              type="button"
              className="oc-icon-btn"
              aria-label="Sign out"
              title="Sign out"
              onClick={logout}
              style={{ color: "var(--oc-caution)" }}
            >
              <Icon name="logout" size={17} />
            </button>
          </div>
        )}
      </div>
    </header>
  );
};
