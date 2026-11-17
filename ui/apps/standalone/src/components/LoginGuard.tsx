import React, { useEffect, useState } from "react";
import { CerberusMark, Icon } from "@cerberus/core";
import { useAuth } from "../context/AuthContext";

// The quick-fill demo shortcuts are only rendered in development/test mode.
const isDev = Boolean(
  (import.meta as unknown as { env?: Record<string, unknown> }).env?.DEV,
);

export const LoginGuard: React.FC<{ children: React.ReactNode }> = ({
  children,
}) => {
  const { isAuthenticated, login, loginError } = useAuth();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [loading, setLoading] = useState(false);
  const [now, setNow] = useState(() => new Date());

  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 1000);
    return () => window.clearInterval(timer);
  }, []);

  if (isAuthenticated) {
    return <>{children}</>;
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!username.trim()) return;
    setLoading(true);
    await login(username.trim(), password);
    setLoading(false);
  };

  const handleQuickFill = (roleUser: string) => {
    setUsername(roleUser);
    if (roleUser === "admin") setPassword("cerberus123");
    else if (roleUser === "operator") setPassword("operator123");
    else if (roleUser === "viewer") setPassword("viewer123");
    else setPassword(roleUser);
  };

  const pad = (n: number) => String(n).padStart(2, "0");
  const clock = `${pad(now.getHours())}:${pad(now.getMinutes())}:${pad(now.getSeconds())}`;

  return (
    <div
      style={{
        minHeight: "100vh",
        display: "flex",
        flexDirection: "column",
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: "var(--oc-void)",
        backgroundImage: "var(--oc-grid-overlay)",
        backgroundSize: "var(--oc-grid-size) var(--oc-grid-size)",
        padding: "24px 16px",
        position: "relative",
        overflow: "hidden",
        boxSizing: "border-box",
      }}
    >
      {/* Ambient background glow vignette */}
      <div
        style={{
          position: "absolute",
          top: "50%",
          left: "50%",
          transform: "translate(-50%, -50%)",
          width: "600px",
          height: "600px",
          borderRadius: "50%",
          background:
            "radial-gradient(circle, rgba(255, 255, 255, 0.03) 0%, rgba(0, 0, 0, 0) 70%)",
          pointerEvents: "none",
        }}
      />

      {/* Outer wrapper */}
      <div
        style={{
          width: "100%",
          maxWidth: "460px",
          display: "flex",
          flexDirection: "column",
          gap: "16px",
          position: "relative",
          zIndex: 1,
        }}
      >
        {/* Top telemetry banner */}
        <div
          style={{
            display: "flex",
            alignItems: "center",
            justifyContent: "space-between",
            padding: "0 4px",
            fontSize: "11px",
            color: "var(--oc-label-2)",
          }}
        >
          <div
            className="oc-rail"
            style={{
              display: "flex",
              alignItems: "center",
              gap: "8px",
              letterSpacing: "var(--oc-track-rail)",
            }}
          >
            <span
              className="oc-dot"
              style={{
                width: 6,
                height: 6,
                background: "var(--oc-clear)",
                boxShadow: "0 0 8px var(--oc-clear)",
              }}
            />
            GATEWAY // ACTIVE
          </div>
          <div
            className="oc-mono"
            style={{ fontSize: "11px", color: "var(--oc-text-dim)" }}
          >
            {clock}
          </div>
        </div>

        {/* Primary Login Box */}
        <div
          style={{
            backgroundColor: "var(--oc-panel)",
            border: "1px solid var(--oc-border-strong)",
            boxShadow: "var(--oc-shadow-card)",
          }}
        >
          {/* Card Header with Cerberus branding */}
          <div
            style={{
              padding: "24px 28px 20px",
              borderBottom: "1px solid var(--oc-rule)",
              display: "flex",
              alignItems: "center",
              justifyContent: "space-between",
            }}
          >
            <div style={{ display: "flex", alignItems: "center", gap: "14px" }}>
              <div
                style={{
                  display: "flex",
                  alignItems: "center",
                  justifyContent: "center",
                  width: 44,
                  height: 44,
                  backgroundColor: "var(--oc-surface)",
                  border: "1px solid var(--oc-border-strong)",
                }}
              >
                <CerberusMark size={32} />
              </div>
              <div>
                <div
                  className="oc-wordmark"
                  style={{
                    fontSize: "20px",
                    letterSpacing: "0.08em",
                    lineHeight: 1.1,
                  }}
                >
                  CERBERUS
                </div>
                <div
                  className="oc-caps"
                  style={{
                    fontSize: "9px",
                    color: "var(--oc-label-2)",
                    marginTop: "3px",
                    letterSpacing: "var(--oc-track-caps)",
                  }}
                >
                  Control Center &amp; Stream Gateway
                </div>
              </div>
            </div>

            <div
              className="oc-mono"
              style={{
                fontSize: "10px",
                padding: "3px 7px",
                border: "1px solid var(--oc-border)",
                backgroundColor: "var(--oc-surface)",
                color: "var(--oc-text-muted)",
              }}
            >
              SEC-LVL 4
            </div>
          </div>

          {/* Card Body / Form */}
          <div style={{ padding: "26px 28px" }}>
            <div
              className="oc-rail"
              style={{
                color: "var(--oc-label-3)",
                marginBottom: "16px",
                fontSize: "9px",
              }}
            >
              AUTHENTICATION // OPERATOR CREDENTIALS
            </div>

            {/* Error notice */}
            {loginError && (
              <div
                className="oc-error"
                style={{
                  display: "flex",
                  alignItems: "center",
                  gap: "10px",
                  marginBottom: "20px",
                }}
              >
                <Icon name="alert" size={16} />
                <span style={{ flex: 1 }}>{loginError}</span>
              </div>
            )}

            <form
              onSubmit={handleSubmit}
              style={{ display: "flex", flexDirection: "column", gap: "18px" }}
            >
              {/* Username field */}
              <div className="oc-field" style={{ margin: 0 }}>
                <label
                  htmlFor="login-username"
                  className="oc-field__label"
                  style={{ display: "flex", justifyContent: "space-between" }}
                >
                  <span>Operator Identity</span>
                  <span
                    className="oc-mono"
                    style={{ fontSize: "9px", color: "var(--oc-label-3)" }}
                  >
                    ID / USERNAME
                  </span>
                </label>
                <div style={{ position: "relative" }}>
                  <input
                    id="login-username"
                    type="text"
                    value={username}
                    onChange={(e) => setUsername(e.target.value)}
                    placeholder="Enter identity (e.g. admin)"
                    className="oc-input"
                    autoComplete="username"
                    autoFocus
                    required
                    style={{
                      fontFamily: "var(--oc-font-mono)",
                      fontSize: "13px",
                      letterSpacing: "0.02em",
                    }}
                  />
                </div>
              </div>

              {/* Password field */}
              <div className="oc-field" style={{ margin: 0 }}>
                <label
                  htmlFor="login-password"
                  className="oc-field__label"
                  style={{ display: "flex", justifyContent: "space-between" }}
                >
                  <span>Access Credential</span>
                  <span
                    className="oc-mono"
                    style={{ fontSize: "9px", color: "var(--oc-label-3)" }}
                  >
                    TOKEN / PASS
                  </span>
                </label>
                <input
                  id="login-password"
                  type="password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder="••••••••••••"
                  className="oc-input"
                  autoComplete="current-password"
                  required
                  style={{
                    fontFamily: "var(--oc-font-mono)",
                    fontSize: "13px",
                    letterSpacing: "0.05em",
                  }}
                />
              </div>

              {/* Submit button */}
              <button
                id="login-submit"
                type="submit"
                disabled={loading}
                className="oc-btn oc-btn--primary"
                style={{
                  width: "100%",
                  height: "44px",
                  marginTop: "6px",
                  fontSize: "12px",
                  letterSpacing: "0.14em",
                  display: "flex",
                  alignItems: "center",
                  justifyContent: "center",
                  gap: "10px",
                }}
              >
                {loading ? (
                  <>
                    <span
                      className="oc-dot"
                      style={{
                        width: 8,
                        height: 8,
                        background: "var(--oc-caution)",
                        boxShadow: "0 0 6px var(--oc-caution)",
                      }}
                    />
                    VERIFYING CREDENTIALS...
                  </>
                ) : (
                  <>
                    <Icon name="lock" size={16} />
                    AUTHENTICATE &amp; ENTER
                  </>
                )}
              </button>
            </form>

            {/* Demo / Quick credentials selector (Development / Demo only - stripped in production) */}
            {isDev && (
              <div
                style={{
                  marginTop: "24px",
                  paddingTop: "16px",
                  borderTop: "1px solid var(--oc-rule)",
                }}
              >
                <div
                  className="oc-caps"
                  style={{
                    fontSize: "9px",
                    color: "var(--oc-label-3)",
                    marginBottom: "8px",
                    display: "flex",
                    justifyContent: "space-between",
                  }}
                >
                  <span>DEMO ENVIRONMENT PROFILES</span>
                  <span>CLICK TO FILL</span>
                </div>
                <div style={{ display: "flex", gap: "6px" }}>
                  {[
                    { name: "admin", role: "Full Access" },
                    { name: "operator", role: "PTZ & Streams" },
                    { name: "viewer", role: "Read-Only" },
                  ].map((item) => (
                    <button
                      key={item.name}
                      type="button"
                      onClick={() => handleQuickFill(item.name)}
                      className="oc-btn oc-btn--outline oc-btn--sm"
                      style={{
                        flex: 1,
                        height: "32px",
                        padding: "0 6px",
                        fontSize: "9px",
                        display: "flex",
                        flexDirection: "column",
                        alignItems: "center",
                        justifyContent: "center",
                        gap: 0,
                        lineHeight: 1.15,
                      }}
                      title={`Click to fill ${item.name}`}
                    >
                      <span
                        style={{ fontWeight: 700, color: "var(--oc-paper)" }}
                      >
                        {item.name}
                      </span>
                      <span
                        style={{
                          fontSize: "8px",
                          color: "var(--oc-label-2)",
                          textTransform: "none",
                        }}
                      >
                        {item.role}
                      </span>
                    </button>
                  ))}
                </div>
              </div>
            )}
          </div>

          {/* Technical Security Footer */}
          <div
            style={{
              padding: "12px 28px",
              backgroundColor: "var(--oc-surface)",
              borderTop: "1px solid var(--oc-rule)",
              display: "flex",
              alignItems: "center",
              justifyContent: "space-between",
              fontSize: "10px",
              color: "var(--oc-label-2)",
            }}
          >
            <div
              className="oc-mono"
              style={{ display: "flex", alignItems: "center", gap: "6px" }}
            >
              <Icon name="check" size={12} />
              <span>HMAC-SHA256 SESSION</span>
            </div>
            <div className="oc-mono" style={{ color: "var(--oc-text-dim)" }}>
              AUDIT LOGGED
            </div>
          </div>
        </div>

        {/* Sub-card security warning note */}
        <div
          className="oc-mono"
          style={{
            fontSize: "10px",
            color: "var(--oc-label-3)",
            textAlign: "center",
            letterSpacing: "0.03em",
            padding: "4px 8px",
            lineHeight: 1.4,
          }}
        >
          RESTRICTED SYSTEM // FOR AUTHORIZED OPERATORS ONLY.
          <br />
          ALL CONNECTION ATTEMPTS AND ACTIONS ARE RECORDED IN AUDIT LOGS.
        </div>
      </div>
    </div>
  );
};
