export type NavigationIntent =
  | { type: "SELECT_CAMERA"; cameraId: string }
  | {
      type: "CHANGE_LAYOUT";
      layout: "grid-1x1" | "grid-2x2" | "grid-3x3" | "grid-4x4";
    }
  | { type: "NAVIGATE_WALL" }
  | { type: "NAVIGATE_STREAMS" }
  | { type: "NAVIGATE_CLIENTS" }
  | { type: "NAVIGATE_SETTINGS" }
  | {
      type: "NAVIGATE_TIMELINE";
      cameraId?: string;
      timestamp?: string;
      zoom?: string;
      sharedAt?: number;
    }
  | { type: "NAVIGATE_LIBRARY"; cameraId?: string };

export type ActiveViewType =
  | "wall"
  | "streams"
  | "clients"
  | "timeline"
  | "library"
  | "settings"
  | "camera_detail";
export type GridLayoutType = "grid-1x1" | "grid-2x2" | "grid-3x3" | "grid-4x4";
export type PerformanceProfile = "wall" | "embedded";

export interface NavigationState {
  activeView: ActiveViewType;
  selectedCameraId?: string | null;
  layout?: GridLayoutType;
  timelineTimestamp?: string;
  timelineZoom?: string;
}

export interface NavigationIntentAdapter {
  dispatch(intent: NavigationIntent): void;
  subscribe(callback: (intent: NavigationIntent) => void): () => void;
  getCurrentState?(): NavigationState;
}

export interface HostCallbacks {
  onCameraSelect?: (cameraId: string) => void;
  onLayoutChange?: (layout: GridLayoutType) => void;
  onNavigateView?: (view: ActiveViewType) => void;
  onIntent?: (intent: NavigationIntent) => void;
}
