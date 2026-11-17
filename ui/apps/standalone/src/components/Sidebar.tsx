import React from "react";
import { Icon, CerberusMark, type IconName } from "@cerberus/core";
import type { ActiveViewType, NavigationIntent } from "@cerberus/core";

interface NavEntry {
  id: ActiveViewType;
  label: string;
  icon: IconName;
  intent: NavigationIntent;
  count?: number;
}

interface SidebarProps {
  activeView: ActiveViewType;
  onDispatchIntent: (intent: NavigationIntent) => void;
  streamCount: number;
  restreamCount: number;
  online: boolean;
  mobileOpen?: boolean;
  onCloseMobile?: () => void;
}

export const Sidebar: React.FC<SidebarProps> = ({
  activeView,
  onDispatchIntent,
  streamCount,
  restreamCount,
  online,
  mobileOpen = false,
  onCloseMobile,
}) => {
  const items: NavEntry[] = [
    {
      id: "wall",
      label: "Video Wall",
      icon: "wall",
      intent: { type: "NAVIGATE_WALL" },
    },
    {
      id: "timeline",
      label: "Timeline",
      icon: "timeline",
      intent: { type: "NAVIGATE_TIMELINE" },
    },
    {
      id: "library",
      label: "Clip Library",
      icon: "clips",
      intent: { type: "NAVIGATE_LIBRARY" },
    },
    {
      id: "streams",
      label: "Streams",
      icon: "streams",
      intent: { type: "NAVIGATE_STREAMS" },
      count: streamCount,
    },
    {
      id: "clients",
      label: "Restreams",
      icon: "restreams",
      intent: { type: "NAVIGATE_CLIENTS" },
      count: restreamCount,
    },
    {
      id: "settings",
      label: "Settings",
      icon: "settings",
      intent: { type: "NAVIGATE_SETTINGS" },
    },
  ];

  return (
    <aside className={`oc-sidebar${mobileOpen ? " is-open" : ""}`}>
      <div className="oc-sidebar__brand">
        <CerberusMark size={30} />
        <div className="oc-wordmark">CERBERUS</div>
      </div>

      <nav className="oc-sidebar__nav" aria-label="Primary">
        <div className="oc-rail" style={{ padding: "12px 20px 6px" }}>
          Operate
        </div>
        {items.map((item) => {
          const active =
            activeView === item.id ||
            (item.id === "wall" && activeView === "camera_detail");
          return (
            <button
              key={item.id}
              type="button"
              className="oc-nav-item"
              aria-current={active ? "page" : undefined}
              onClick={() => {
                onDispatchIntent(item.intent);
                onCloseMobile?.();
              }}
            >
              <Icon name={item.icon} size={20} />
              <span style={{ flex: 1 }}>{item.label}</span>
              {item.count !== undefined && (
                <span className="oc-nav-item__count">{item.count}</span>
              )}
            </button>
          );
        })}
      </nav>

      <div className="oc-sidebar__foot">
        <div style={{ display: "flex", alignItems: "flex-start", gap: 9 }}>
          <span
            className="oc-dot"
            style={{
              width: 7,
              height: 7,
              marginTop: 5,
              background: online ? "var(--oc-clear)" : "var(--oc-target)",
            }}
          />
          <div style={{ minWidth: 0, lineHeight: 1.4 }}>
            <div className="oc-caps" style={{ color: "var(--oc-label)" }}>
              {online ? "Server linked" : "Server offline"}
            </div>
            <div
              className="oc-mono"
              style={{ fontSize: 10, color: "var(--oc-label-3)" }}
            >
              cerberus-server :8080
            </div>
          </div>
        </div>
      </div>
    </aside>
  );
};
