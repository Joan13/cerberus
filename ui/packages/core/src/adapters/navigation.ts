import type {
  NavigationIntent,
  NavigationIntentAdapter,
  HostCallbacks,
  NavigationState,
} from "../types/navigation";

/**
 * EmbeddedNavigationAdapter
 * Used when mounting <VideoWallCore /> inside third-party host applications.
 * Does NOT modify browser URL or window history. Invokes host callbacks directly.
 */
export class EmbeddedNavigationAdapter implements NavigationIntentAdapter {
  private listeners: Set<(intent: NavigationIntent) => void> = new Set();
  private callbacks: HostCallbacks;
  private currentState: NavigationState;

  constructor(
    callbacks: HostCallbacks = {},
    initialState?: Partial<NavigationState>,
  ) {
    this.callbacks = callbacks;
    this.currentState = {
      activeView: initialState?.activeView || "wall",
      selectedCameraId: initialState?.selectedCameraId || null,
      layout: initialState?.layout || "grid-2x2",
    };
  }

  public dispatch(intent: NavigationIntent): void {
    // Update internal state representation
    switch (intent.type) {
      case "SELECT_CAMERA":
        this.currentState = {
          ...this.currentState,
          activeView: "camera_detail",
          selectedCameraId: intent.cameraId,
        };
        this.callbacks.onCameraSelect?.(intent.cameraId);
        break;

      case "CHANGE_LAYOUT":
        this.currentState = {
          ...this.currentState,
          layout: intent.layout,
        };
        this.callbacks.onLayoutChange?.(intent.layout);
        break;

      case "NAVIGATE_WALL":
        this.currentState = {
          ...this.currentState,
          activeView: "wall",
          selectedCameraId: null,
        };
        this.callbacks.onNavigateView?.("wall");
        break;

      case "NAVIGATE_STREAMS":
        this.currentState = {
          ...this.currentState,
          activeView: "streams",
        };
        this.callbacks.onNavigateView?.("streams");
        break;

      case "NAVIGATE_CLIENTS":
        this.currentState = {
          ...this.currentState,
          activeView: "clients",
        };
        this.callbacks.onNavigateView?.("clients");
        break;

      case "NAVIGATE_SETTINGS":
        this.currentState = {
          ...this.currentState,
          activeView: "settings",
        };
        this.callbacks.onNavigateView?.("settings");
        break;

      case "NAVIGATE_TIMELINE":
        this.currentState = {
          ...this.currentState,
          activeView: "timeline",
          selectedCameraId: intent.cameraId || null,
          timelineTimestamp: intent.timestamp,
          timelineZoom: intent.zoom,
        };
        this.callbacks.onNavigateView?.("timeline");
        break;

      case "NAVIGATE_LIBRARY":
        this.currentState = {
          ...this.currentState,
          activeView: "library",
          selectedCameraId: intent.cameraId || null,
        };
        this.callbacks.onNavigateView?.("library");
        break;
    }

    this.callbacks.onIntent?.(intent);

    // Notify subscribed components
    this.listeners.forEach((listener) => listener(intent));
  }

  public subscribe(callback: (intent: NavigationIntent) => void): () => void {
    this.listeners.add(callback);
    return () => {
      this.listeners.delete(callback);
    };
  }

  public getCurrentState(): NavigationState {
    return { ...this.currentState };
  }
}

/**
 * StandaloneNavigationAdapter
 * Used in the standalone app shell. Maps navigation intents to browser routes / URL changes.
 */
export class StandaloneNavigationAdapter implements NavigationIntentAdapter {
  private listeners: Set<(intent: NavigationIntent) => void> = new Set();
  private routeChangeHandlers: Set<(state: NavigationState) => void> =
    new Set();
  private currentState: NavigationState;

  constructor() {
    this.currentState = this.parseRouteFromUrl();
    if (typeof window !== "undefined") {
      window.addEventListener("popstate", this.handlePopState);
      window.addEventListener("hashchange", this.handlePopState);
    }
  }

  private handlePopState = (): void => {
    this.currentState = this.parseRouteFromUrl();
    this.routeChangeHandlers.forEach((handler) => handler(this.currentState));
  };

  private parseRouteFromUrl(): NavigationState {
    if (typeof window === "undefined") {
      return { activeView: "wall", layout: "grid-2x2" };
    }

    const path = window.location.pathname.replace(/\/$/, "") || "/";
    const hash = window.location.hash.replace(/^#\/?/, "");

    // Check hash or path
    const target = hash || path;

    if (target.startsWith("cameras/") || target.startsWith("/cameras/")) {
      const parts = target.split("/");
      const cameraId = parts[parts.length - 1];
      return {
        activeView: "camera_detail",
        selectedCameraId: cameraId,
        layout: "grid-2x2",
      };
    }

    if (target.includes("timeline")) {
      const search =
        typeof window !== "undefined" ? window.location.search : "";
      const urlParams = new URLSearchParams(search);
      const cam = urlParams.get("camera") || undefined;
      const t = urlParams.get("t") || undefined;
      const zoom = urlParams.get("zoom") || undefined;
      return {
        activeView: "timeline",
        selectedCameraId: cam,
        timelineTimestamp: t,
        timelineZoom: zoom,
        layout: "grid-2x2",
      };
    }

    if (target.includes("library") || target.includes("clips")) {
      const search =
        typeof window !== "undefined" ? window.location.search : "";
      const urlParams = new URLSearchParams(search);
      const cam = urlParams.get("camera") || undefined;
      return {
        activeView: "library",
        selectedCameraId: cam,
        layout: "grid-2x2",
      };
    }

    return { activeView: "wall", selectedCameraId: null, layout: "grid-2x2" };
  }

  public dispatch(intent: NavigationIntent): void {
    let url = "/";

    switch (intent.type) {
      case "SELECT_CAMERA":
        url = `/cameras/${intent.cameraId}`;
        this.currentState = {
          ...this.currentState,
          activeView: "camera_detail",
          selectedCameraId: intent.cameraId,
        };
        break;

      case "CHANGE_LAYOUT":
        this.currentState = {
          ...this.currentState,
          layout: intent.layout,
        };
        break;

      case "NAVIGATE_WALL":
        url = "/wall";
        this.currentState = {
          ...this.currentState,
          activeView: "wall",
          selectedCameraId: null,
        };
        break;

      case "NAVIGATE_STREAMS":
        url = "/streams";
        this.currentState = {
          ...this.currentState,
          activeView: "streams",
        };
        break;

      case "NAVIGATE_CLIENTS":
        url = "/clients";
        this.currentState = {
          ...this.currentState,
          activeView: "clients",
        };
        break;

      case "NAVIGATE_SETTINGS":
        url = "/settings";
        this.currentState = {
          ...this.currentState,
          activeView: "settings",
        };
        break;

      case "NAVIGATE_TIMELINE": {
        const params = new URLSearchParams();
        if (intent.cameraId) params.set("camera", intent.cameraId);
        if (intent.timestamp) params.set("t", intent.timestamp);
        if (intent.zoom) params.set("zoom", intent.zoom);
        const query = params.toString();
        url = query ? `/timeline?${query}` : "/timeline";
        this.currentState = {
          ...this.currentState,
          activeView: "timeline",
          selectedCameraId: intent.cameraId || null,
          timelineTimestamp: intent.timestamp,
          timelineZoom: intent.zoom,
        };
        break;
      }

      case "NAVIGATE_LIBRARY":
        url = intent.cameraId
          ? `/library?camera=${encodeURIComponent(intent.cameraId)}`
          : "/library";
        this.currentState = {
          ...this.currentState,
          activeView: "library",
          selectedCameraId: intent.cameraId || null,
        };
        break;
    }

    if (typeof window !== "undefined" && intent.type !== "CHANGE_LAYOUT") {
      window.history.pushState({}, "", url);
    }

    this.listeners.forEach((listener) => listener(intent));
    this.routeChangeHandlers.forEach((handler) => handler(this.currentState));
  }

  public subscribe(callback: (intent: NavigationIntent) => void): () => void {
    this.listeners.add(callback);
    return () => {
      this.listeners.delete(callback);
    };
  }

  public onRouteStateChange(
    handler: (state: NavigationState) => void,
  ): () => void {
    this.routeChangeHandlers.add(handler);
    return () => {
      this.routeChangeHandlers.delete(handler);
    };
  }

  public getCurrentState(): NavigationState {
    return { ...this.currentState };
  }

  public destroy(): void {
    if (typeof window !== "undefined") {
      window.removeEventListener("popstate", this.handlePopState);
      window.removeEventListener("hashchange", this.handlePopState);
    }
  }
}
