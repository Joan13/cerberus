// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import {
  EmbeddedNavigationAdapter,
  StandaloneNavigationAdapter,
} from "./navigation";
import type { NavigationIntent, NavigationState } from "../types/navigation";

afterEach(() => {
  if (typeof window !== "undefined") {
    window.history.pushState({}, "", "/");
  }
});

describe("NavigationIntentAdapter Suite", () => {
  describe("EmbeddedNavigationAdapter", () => {
    it("invokes host callbacks and updates state without touching browser history", () => {
      const onCameraSelect = vi.fn();
      const onLayoutChange = vi.fn();
      const onNavigateView = vi.fn();
      const onIntent = vi.fn();
      const pushStateSpy = vi.spyOn(window.history, "pushState");

      const adapter = new EmbeddedNavigationAdapter({
        onCameraSelect,
        onLayoutChange,
        onNavigateView,
        onIntent,
      });

      expect(adapter.getCurrentState()).toEqual({
        activeView: "wall",
        selectedCameraId: null,
        layout: "grid-2x2",
      });

      // Dispatch SELECT_CAMERA
      adapter.dispatch({ type: "SELECT_CAMERA", cameraId: "cam-42" });
      expect(onCameraSelect).toHaveBeenCalledWith("cam-42");
      expect(onIntent).toHaveBeenCalledWith({
        type: "SELECT_CAMERA",
        cameraId: "cam-42",
      });
      expect(adapter.getCurrentState()).toEqual({
        activeView: "camera_detail",
        selectedCameraId: "cam-42",
        layout: "grid-2x2",
      });

      // Dispatch CHANGE_LAYOUT
      adapter.dispatch({ type: "CHANGE_LAYOUT", layout: "grid-4x4" });
      expect(onLayoutChange).toHaveBeenCalledWith("grid-4x4");
      expect(adapter.getCurrentState().layout).toBe("grid-4x4");

      // Dispatch NAVIGATE_STREAMS
      adapter.dispatch({ type: "NAVIGATE_STREAMS" });
      expect(onNavigateView).toHaveBeenCalledWith("streams");
      expect(adapter.getCurrentState().activeView).toBe("streams");

      // Dispatch NAVIGATE_CLIENTS
      adapter.dispatch({ type: "NAVIGATE_CLIENTS" });
      expect(onNavigateView).toHaveBeenCalledWith("clients");
      expect(adapter.getCurrentState().activeView).toBe("clients");

      // Dispatch NAVIGATE_SETTINGS
      adapter.dispatch({ type: "NAVIGATE_SETTINGS" });
      expect(onNavigateView).toHaveBeenCalledWith("settings");
      expect(adapter.getCurrentState().activeView).toBe("settings");

      // Dispatch NAVIGATE_WALL
      adapter.dispatch({ type: "NAVIGATE_WALL" });
      expect(onNavigateView).toHaveBeenCalledWith("wall");
      expect(adapter.getCurrentState()).toEqual({
        activeView: "wall",
        selectedCameraId: null,
        layout: "grid-4x4",
      });

      // Verify zero calls to window.history.pushState
      expect(pushStateSpy).not.toHaveBeenCalled();

      pushStateSpy.mockRestore();
    });

    it("notifies subscribers when intents are dispatched", () => {
      const adapter = new EmbeddedNavigationAdapter();
      const receivedIntents: NavigationIntent[] = [];

      const unsubscribe = adapter.subscribe((intent) => {
        receivedIntents.push(intent);
      });

      adapter.dispatch({ type: "NAVIGATE_SETTINGS" });
      adapter.dispatch({ type: "CHANGE_LAYOUT", layout: "grid-1x1" });

      expect(receivedIntents.length).toBe(2);
      expect(receivedIntents[0]).toEqual({ type: "NAVIGATE_SETTINGS" });
      expect(receivedIntents[1]).toEqual({
        type: "CHANGE_LAYOUT",
        layout: "grid-1x1",
      });

      unsubscribe();

      adapter.dispatch({ type: "NAVIGATE_WALL" });
      expect(receivedIntents.length).toBe(2); // no new intents after unsubscribe
    });
  });

  describe("StandaloneNavigationAdapter", () => {
    let adapter: StandaloneNavigationAdapter;

    beforeEach(() => {
      window.history.pushState({}, "", "/");
      adapter = new StandaloneNavigationAdapter();
    });

    afterEach(() => {
      adapter.destroy();
    });

    it("translates navigation intents into browser URL route changes", () => {
      const pushStateSpy = vi.spyOn(window.history, "pushState");

      adapter.dispatch({ type: "NAVIGATE_WALL" });
      expect(pushStateSpy).toHaveBeenCalledWith({}, "", "/wall");

      adapter.dispatch({ type: "SELECT_CAMERA", cameraId: "cam-77" });
      expect(pushStateSpy).toHaveBeenCalledWith({}, "", "/cameras/cam-77");

      adapter.dispatch({ type: "NAVIGATE_STREAMS" });
      expect(pushStateSpy).toHaveBeenCalledWith({}, "", "/streams");

      adapter.dispatch({ type: "NAVIGATE_CLIENTS" });
      expect(pushStateSpy).toHaveBeenCalledWith({}, "", "/clients");

      adapter.dispatch({ type: "NAVIGATE_SETTINGS" });
      expect(pushStateSpy).toHaveBeenCalledWith({}, "", "/settings");

      pushStateSpy.mockRestore();
    });

    it("notifies route state change handlers on navigation", () => {
      const stateHistory: NavigationState[] = [];
      const unsubscribe = adapter.onRouteStateChange((state) => {
        stateHistory.push(state);
      });

      adapter.dispatch({ type: "SELECT_CAMERA", cameraId: "cam-101" });
      adapter.dispatch({ type: "NAVIGATE_SETTINGS" });

      expect(stateHistory.length).toBe(2);
      expect(stateHistory[0].activeView).toBe("camera_detail");
      expect(stateHistory[0].selectedCameraId).toBe("cam-101");
      expect(stateHistory[1].activeView).toBe("settings");

      unsubscribe();
    });
  });

  describe("State Parity Between Embedded and Standalone Modes", () => {
    it("resolves to identical internal state representations for identical intent inputs", () => {
      window.history.pushState({}, "", "/");
      const embeddedAdapter = new EmbeddedNavigationAdapter();
      const standaloneAdapter = new StandaloneNavigationAdapter();

      const intentSequence: NavigationIntent[] = [
        { type: "CHANGE_LAYOUT", layout: "grid-3x3" },
        { type: "SELECT_CAMERA", cameraId: "cam-alpha" },
        { type: "NAVIGATE_STREAMS" },
        { type: "NAVIGATE_SETTINGS" },
        { type: "NAVIGATE_WALL" },
      ];

      intentSequence.forEach((intent) => {
        embeddedAdapter.dispatch(intent);
        standaloneAdapter.dispatch(intent);

        expect(embeddedAdapter.getCurrentState()).toEqual(
          standaloneAdapter.getCurrentState(),
        );
      });

      standaloneAdapter.destroy();
    });
  });
});
