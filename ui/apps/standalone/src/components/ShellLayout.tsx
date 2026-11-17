import React, { useState, useEffect, useMemo } from "react";
import {
  VideoWallCore,
  StreamManager,
  ActiveClientsViewer,
  TimelineScreen,
  ClipLibraryScreen,
  StandaloneNavigationAdapter,
  useCerberus,
  type PerformanceProfile,
  type NavigationIntent,
  type NavigationState,
  type ActiveViewType,
} from "@cerberus/core";
import { Header } from "./Header";
import { Sidebar } from "./Sidebar";
import { SettingsScreen } from "./SettingsScreen";

const THEME_KEY = "cerberus_theme_light";

/** Each view names itself in the header; the eyebrow keeps the operator located. */
const SECTION: Record<ActiveViewType, { eyebrow: string; title: string }> = {
  wall: { eyebrow: "Operations", title: "Video Wall" },
  camera_detail: { eyebrow: "Operations", title: "Camera Focus" },
  timeline: { eyebrow: "Investigation", title: "Event Timeline" },
  library: { eyebrow: "Archive", title: "Clip Library" },
  streams: { eyebrow: "Configuration", title: "Streams" },
  clients: { eyebrow: "Distribution", title: "Restreams" },
  settings: { eyebrow: "System", title: "Settings" },
};

export const ShellLayout: React.FC = () => {
  const [performanceProfile, setPerformanceProfile] =
    useState<PerformanceProfile>("wall");

  // One connection for the whole shell, shared with every screen, so a change
  // made on Streams is immediately visible on the wall.
  const data = useCerberus();

  const [isLight, setIsLight] = useState<boolean>(() => {
    try {
      return localStorage.getItem(THEME_KEY) === "1";
    } catch {
      return false;
    }
  });

  useEffect(() => {
    try {
      localStorage.setItem(THEME_KEY, isLight ? "1" : "0");
    } catch {
      // A viewer with site data blocked still gets a working theme, just not a remembered one.
    }
  }, [isLight]);

  const adapter = useMemo(() => new StandaloneNavigationAdapter(), []);
  const [routeState, setRouteState] = useState<NavigationState>(() =>
    adapter.getCurrentState(),
  );

  useEffect(() => {
    const unsubscribe = adapter.onRouteStateChange(setRouteState);
    return () => {
      unsubscribe();
      adapter.destroy();
    };
  }, [adapter]);

  const [mobileNavOpen, setMobileNavOpen] = useState(false);

  const dispatch = (intent: NavigationIntent) => {
    setMobileNavOpen(false);
    adapter.dispatch(intent);
  };
  const section = SECTION[routeState.activeView] ?? SECTION.wall;

  const peers = Object.values(data.restreams).reduce(
    (n, r) => n + (r.active_clients?.length ?? 0),
    0,
  );
  const faults = data.streams.filter(
    (s) => s.enabled && data.restreams[s.id ?? ""]?.upstream_active === false,
  ).length;

  const screen = () => {
    switch (routeState.activeView) {
      case "settings":
        return (
          <SettingsScreen
            performanceProfile={performanceProfile}
            onPerformanceProfileChange={setPerformanceProfile}
            isLight={isLight}
            onToggleTheme={() => setIsLight((v) => !v)}
            data={data}
          />
        );
      case "timeline":
        return (
          <TimelineScreen
            cameras={data.streams}
            selectedCameraId={routeState.selectedCameraId}
            initialTimestamp={routeState.timelineTimestamp}
            onDispatchIntent={dispatch}
            recordings={data.recordings}
          />
        );
      case "library":
        return (
          <ClipLibraryScreen
            cameras={data.streams}
            selectedCameraId={routeState.selectedCameraId}
            onDispatchIntent={dispatch}
          />
        );
      case "streams":
        return (
          <StreamManager
            data={data}
            onNavigateTimeline={(cameraId) =>
              dispatch({ type: "NAVIGATE_TIMELINE", cameraId })
            }
          />
        );
      case "clients":
        return <ActiveClientsViewer data={data} />;
      default:
        return (
          <VideoWallCore
            activeView={routeState.activeView}
            selectedCameraId={routeState.selectedCameraId}
            layout={routeState.layout}
            performanceProfile={performanceProfile}
            navigationAdapter={adapter}
          />
        );
    }
  };

  return (
    <div className={`oc-app${isLight ? " oc-light" : ""}`}>
      {mobileNavOpen && (
        <div
          className="oc-sidebar-scrim"
          onClick={() => setMobileNavOpen(false)}
        />
      )}
      <Sidebar
        activeView={routeState.activeView}
        onDispatchIntent={dispatch}
        streamCount={data.streams.length}
        restreamCount={Object.keys(data.restreams).length}
        online={data.online}
        mobileOpen={mobileNavOpen}
        onCloseMobile={() => setMobileNavOpen(false)}
      />

      <div
        style={{
          flex: 1,
          minWidth: 0,
          display: "flex",
          flexDirection: "column",
        }}
      >
        <Header
          eyebrow={section.eyebrow}
          title={section.title}
          backendConnected={data.online}
          alerts={faults}
          peers={peers}
          onToggleMobileMenu={() => setMobileNavOpen((v) => !v)}
          isMobileMenuOpen={mobileNavOpen}
        />
        <main className="oc-main">{screen()}</main>
      </div>
    </div>
  );
};
