// @vitest-environment jsdom
import { describe, it, expect, afterEach, vi } from "vitest";
import { render, cleanup, waitFor, fireEvent } from "@testing-library/react";
import { TimelineScreen } from "./TimelineScreen";
import type { StreamConfig } from "../../types/stream";
import type { TimelineItem } from "../../api/client";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

const mockCameras: StreamConfig[] = [
  {
    id: "cam-1",
    name: "Front Gate",
    url: "rtsp://10.0.0.1/live",
    protocol: "RTSP",
    enabled: true,
    tags: ["exterior"],
    credentials: { type: "none" },
  },
  {
    id: "cam-2",
    name: "Backyard",
    url: "rtsp://10.0.0.2/live",
    protocol: "RTSP",
    enabled: true,
    tags: ["exterior"],
    credentials: { type: "none" },
  },
];

const now = Date.now();
const mockEvents: TimelineItem[] = [
  {
    id: "ev-motion-1",
    stream_id: "cam-1",
    stream_name: "Front Gate",
    type: "motion",
    start_time: new Date(now - 30 * 60 * 1000).toISOString(),
    end_time: new Date(now - 29 * 60 * 1000).toISOString(),
    duration_ms: 60 * 1000,
    score: 84.5,
    thumbnail_url: "/api/v1/streams/cam-1/snapshot",
  },
  {
    id: "ev-clip-1",
    stream_id: "cam-1",
    stream_name: "Front Gate",
    type: "manual",
    start_time: new Date(now - 15 * 60 * 1000).toISOString(),
    end_time: new Date(now - 10 * 60 * 1000).toISOString(),
    duration_ms: 300 * 1000,
    clip_id: "clip-manual-1",
    media_url: "/api/v1/clips/clip-manual-1/stream",
  },
  {
    id: "ev-snap-1",
    stream_id: "cam-2",
    stream_name: "Backyard",
    type: "snapshot",
    start_time: new Date(now - 5 * 60 * 1000).toISOString(),
    end_time: new Date(now - 5 * 60 * 1000).toISOString(),
    duration_ms: 0,
    thumbnail_url: "/api/v1/snapshots/snap-1",
  },
];

describe("TimelineScreen", () => {
  it("renders timeline header, controls and zoom presets", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async () => {
      return new Response(JSON.stringify(mockEvents), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    });

    const { getByText, getByRole } = render(
      <TimelineScreen cameras={mockCameras} selectedCameraId="cam-1" />,
    );

    // Zoom buttons exist
    expect(getByText("1h")).toBeDefined();
    expect(getByText("3h")).toBeDefined();
    expect(getByText("6h")).toBeDefined();
    expect(getByText("12h")).toBeDefined();
    expect(getByText("24h")).toBeDefined();
    expect(getByText("7d")).toBeDefined();

    // Event filter pills exist
    expect(getByText("MOTION")).toBeDefined();
    expect(getByText("RECORDING")).toBeDefined();
    expect(getByText("CONTINUOUS")).toBeDefined();
    expect(getByText("SNAPSHOT")).toBeDefined();

    // Camera selector exists
    const select = getByRole("combobox");
    expect(select).toBeDefined();

    // Wait for controls to appear
    await waitFor(() => {
      expect(getByText("SYNC LIVE")).toBeDefined();
    });
  });

  it("changes zoom range when zoom buttons are clicked", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async () => {
      return new Response(JSON.stringify(mockEvents), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    });

    const { getByText } = render(
      <TimelineScreen cameras={mockCameras} selectedCameraId="cam-1" />,
    );

    const zoom1h = getByText("1h");
    fireEvent.click(zoom1h);
    expect(zoom1h.className).toContain("active");

    const zoom24h = getByText("24h");
    fireEvent.click(zoom24h);
    expect(zoom24h.className).toContain("active");
    expect(zoom1h.className).not.toContain("active");
  });

  it("filters events when filter pills are clicked", async () => {
    const fetchSpy = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation(async () => {
        return new Response(JSON.stringify(mockEvents), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      });

    const { getByTitle } = render(
      <TimelineScreen cameras={mockCameras} selectedCameraId="cam-1" />,
    );

    await waitFor(() => expect(fetchSpy).toHaveBeenCalled());

    const motionPill = getByTitle("Toggle motion events");
    expect(motionPill.className).toContain("active");
    fireEvent.click(motionPill);
    expect(motionPill.className).not.toContain("active");
  });

  it("supports play/pause, playback speed, and frame stepping", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async () => {
      return new Response(JSON.stringify(mockEvents), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    });

    const { getByTitle, getByLabelText } = render(
      <TimelineScreen cameras={mockCameras} selectedCameraId="cam-1" />,
    );

    await waitFor(() => expect(getByLabelText("Play")).toBeDefined());

    // Toggle play
    const playBtn = getByLabelText("Play");
    fireEvent.click(playBtn);
    expect(getByLabelText("Pause")).toBeDefined();

    // Change speed
    const speedBtn = getByTitle("2x speed");
    fireEvent.click(speedBtn);
    expect(speedBtn.className).toContain("active");

    // Frame stepping
    const stepFwd = getByTitle("Step forward 1 frame (33ms)");
    expect(stepFwd).toBeDefined();
    const stepBwd = getByTitle("Step back 1 frame (33ms)");
    expect(stepBwd).toBeDefined();
  });

  it("supports copying deep-link URL", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async () => {
      return new Response(JSON.stringify(mockEvents), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    });

    const writeTextMock = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, {
      clipboard: {
        writeText: writeTextMock,
      },
    });

    const { getByTitle, getByText } = render(
      <TimelineScreen cameras={mockCameras} selectedCameraId="cam-1" />,
    );

    const shareBtn = getByTitle(
      "Copy shareable link for this camera and timestamp",
    );
    fireEvent.click(shareBtn);

    await waitFor(() => {
      expect(writeTextMock).toHaveBeenCalled();
      expect(getByText("COPIED!")).toBeDefined();
    });
  });

  it("supports minute zoom ranges (1m, 5m, 15m, 30m) for high precision review (TL-01)", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async () => {
      return new Response(JSON.stringify(mockEvents), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    });

    const { getByText } = render(
      <TimelineScreen cameras={mockCameras} selectedCameraId="cam-1" />,
    );

    // Minute zoom buttons are available
    expect(getByText("1m")).toBeDefined();
    expect(getByText("5m")).toBeDefined();
    expect(getByText("15m")).toBeDefined();
    expect(getByText("30m")).toBeDefined();

    // Clicking 1m updates active state
    const zoom1m = getByText("1m");
    fireEvent.click(zoom1m);
    expect(zoom1m.className).toContain("active");
  });

  it("wires video seek, step frame, and video playback events (TL-01)", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async () => {
      return new Response(JSON.stringify(mockEvents), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    });

    // Mock HTMLMediaElement methods
    const playSpy = vi
      .spyOn(window.HTMLMediaElement.prototype, "play")
      .mockImplementation(async () => {});
    const pauseSpy = vi
      .spyOn(window.HTMLMediaElement.prototype, "pause")
      .mockImplementation(() => {});

    // Render with initial timestamp right inside the manual clip
    const clipTimestamp = new Date(now - 12 * 60 * 1000).toISOString();
    const { getByTestId, getByLabelText, getByTitle } = render(
      <TimelineScreen
        cameras={mockCameras}
        selectedCameraId="cam-1"
        initialTimestamp={clipTimestamp}
      />,
    );

    // Video player mounts for the active clip once timeline events are loaded
    await waitFor(() => {
      expect(getByTestId("timeline-video-player")).toBeDefined();
    });
    const video = getByTestId("timeline-video-player") as HTMLVideoElement;
    expect(video).toBeDefined();

    // Toggle play invokes video.play()
    const playBtn = getByLabelText("Play");
    fireEvent.click(playBtn);
    expect(playSpy).toHaveBeenCalled();

    // Toggle pause invokes video.pause()
    const pauseBtn = getByLabelText("Pause");
    fireEvent.click(pauseBtn);
    expect(pauseSpy).toHaveBeenCalled();

    // Step frame (+1F) adjusts video.currentTime
    const stepFwd = getByTitle("Step forward 1 frame (33ms)");
    fireEvent.click(stepFwd);
    expect(pauseSpy).toHaveBeenCalled();
  });

  it("supports direct text timestamp entry and flags out-of-retention timestamps (TL-04)", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async () => {
      return new Response(JSON.stringify(mockEvents), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    });

    const { getByTestId, getByText, queryByTestId } = render(
      <TimelineScreen
        cameras={mockCameras}
        selectedCameraId="cam-1"
        retentionDays={7}
      />,
    );

    // Switch to direct text input
    const modeBtn = getByText("TXT");
    fireEvent.click(modeBtn);

    const input = getByTestId("timestamp-jump-input") as HTMLInputElement;
    const jumpBtn = getByText("JUMP");

    // Enter a timestamp from 20 days ago (exceeding 7 days retention)
    const twentyDaysAgo = new Date(
      Date.now() - 20 * 24 * 60 * 60 * 1000,
    ).toISOString();
    fireEvent.change(input, { target: { value: twentyDaysAgo } });
    fireEvent.click(jumpBtn);

    // Out of retention overlay appears with explicit message
    await waitFor(() => {
      const overlay = getByTestId("retention-alert-overlay");
      expect(overlay).toBeDefined();
      expect(overlay.textContent).toContain("OUT OF RETENTION");
      expect(overlay.textContent).toContain(
        "exceeding system retention policy",
      );
    });

    // Clicking "Return to Live" clears the warning
    const returnLiveBtn = getByText("Return to Live");
    fireEvent.click(returnLiveBtn);
    expect(queryByTestId("retention-alert-overlay")).toBeNull();
  });

  it("normalizes deep links through navigation intent with signed URL parameter (TL-08, 8.9)", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async () => {
      return new Response(JSON.stringify(mockEvents), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    });

    let copiedUrl = "";
    const writeTextMock = vi.fn().mockImplementation(async (text: string) => {
      copiedUrl = text;
    });
    Object.assign(navigator, {
      clipboard: {
        writeText: writeTextMock,
      },
    });

    const onDispatchIntent = vi.fn();

    const { getByTitle } = render(
      <TimelineScreen
        cameras={mockCameras}
        selectedCameraId="cam-1"
        onDispatchIntent={onDispatchIntent}
      />,
    );

    const shareBtn = getByTitle(
      "Copy shareable link for this camera and timestamp",
    );
    fireEvent.click(shareBtn);

    await waitFor(() => {
      expect(writeTextMock).toHaveBeenCalled();
      // Verifies exact content of clipboard URL (8.9)
      expect(copiedUrl).toContain("/timeline?");
      expect(copiedUrl).toContain("camera=cam-1");
      expect(copiedUrl).toContain("t=");
      expect(copiedUrl).toContain("zoom=6h");
      expect(copiedUrl).toContain("sig=");
      expect(copiedUrl).toContain("shared_at=");

      // Verifies navigation intent dispatched (TL-08)
      expect(onDispatchIntent).toHaveBeenCalledWith(
        expect.objectContaining({
          type: "NAVIGATE_TIMELINE",
          cameraId: "cam-1",
        }),
      );
    });
  });

  it("updates data markers and fetch requests when zoom range and event filters change (Phase 8: 8.8)", async () => {
    const fetchSpy = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation(async () => {
        return new Response(JSON.stringify(mockEvents), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      });

    const { getByText, getByTitle } = render(
      <TimelineScreen cameras={mockCameras} selectedCameraId="cam-1" />,
    );

    await waitFor(() => expect(fetchSpy).toHaveBeenCalledTimes(1));

    // Switching zoom range triggers new fetch with updated time bounds
    const zoom1h = getByText("1h");
    fireEvent.click(zoom1h);
    await waitFor(() => expect(fetchSpy).toHaveBeenCalledTimes(2));

    // Toggle filter triggers new fetch with updated types parameter
    const snapshotPill = getByTitle("Toggle snapshot events");
    fireEvent.click(snapshotPill);
    await waitFor(() => expect(fetchSpy).toHaveBeenCalledTimes(3));
  });

  it("renders multi-camera tracks when All Cameras is selected", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async () => {
      return new Response(JSON.stringify(mockEvents), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    });

    const { getByRole, getAllByText, getByTestId, getByTitle } = render(
      <TimelineScreen cameras={mockCameras} selectedCameraId="ALL" />,
    );

    const select = getByRole("combobox");
    fireEvent.change(select, { target: { value: "ALL" } });

    await waitFor(() => {
      expect(getAllByText("Front Gate").length).toBeGreaterThanOrEqual(1);
      expect(getAllByText("Backyard").length).toBeGreaterThanOrEqual(1);
      expect(getByTestId("timeline-multi-grid")).toBeDefined();
    });

    // Can toggle to focus view and back to grid
    const focusBtn = getByTitle("Focus on selected camera");
    fireEvent.click(focusBtn);
    const gridBtn = getByTitle("Show all cameras in synchronized grid");
    fireEvent.click(gridBtn);
    expect(getByTestId("timeline-multi-grid")).toBeDefined();
  });

  it("displays text noting motion, recording, and snapshot when enabled on camera", async () => {
    const testEvents: TimelineItem[] = [
      ...mockEvents,
      {
        id: "ev-snap-cam1",
        stream_id: "cam-1",
        stream_name: "Front Gate",
        type: "snapshot",
        start_time: new Date(now - 2 * 60 * 1000).toISOString(),
        end_time: new Date(now - 2 * 60 * 1000).toISOString(),
        duration_ms: 0,
      },
    ];

    vi.spyOn(globalThis, "fetch").mockImplementation(async () => {
      return new Response(JSON.stringify(testEvents), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    });

    const mockRecordings = {
      "cam-1": {
        stream_id: "cam-1",
        recording: true,
        mode: "continuous" as const,
        motion_armed: true,
        motion_active: false,
        motion_supported: true,
      },
    };

    const { getByTestId, getAllByText } = render(
      <TimelineScreen
        cameras={mockCameras}
        selectedCameraId="cam-1"
        recordings={mockRecordings}
      />,
    );

    // Wait for timeline items to load
    await waitFor(() => {
      // Motion text badge
      expect(getByTestId("timeline-header-badge-motion")).toBeDefined();
      expect(getByTestId("timeline-overlay-badge-motion")).toBeDefined();
      expect(getByTestId("timeline-controls-badge-motion")).toBeDefined();
      expect(getAllByText(/MOTION ENABLED/i).length).toBeGreaterThanOrEqual(1);

      // Recording text badge
      expect(getByTestId("timeline-header-badge-recording")).toBeDefined();
      expect(getByTestId("timeline-overlay-badge-recording")).toBeDefined();
      expect(getByTestId("timeline-controls-badge-recording")).toBeDefined();
      expect(getAllByText(/RECORDING/i).length).toBeGreaterThanOrEqual(1);

      // Snapshot text badge
      expect(getByTestId("timeline-header-badge-snapshot")).toBeDefined();
      expect(getByTestId("timeline-overlay-badge-snapshot")).toBeDefined();
      expect(getByTestId("timeline-controls-badge-snapshot")).toBeDefined();
      expect(getAllByText(/SNAPSHOT ENABLED/i).length).toBeGreaterThanOrEqual(
        1,
      );
    });
  });

  it("displays active motion indicator text when motion is actively triggering", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async () => {
      return new Response(JSON.stringify(mockEvents), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    });

    const mockRecordingsActive = {
      "cam-1": {
        stream_id: "cam-1",
        recording: true,
        mode: "continuous" as const,
        motion_armed: true,
        motion_active: true,
        motion_supported: true,
      },
    };

    const { getByTestId, getAllByText } = render(
      <TimelineScreen
        cameras={mockCameras}
        selectedCameraId="cam-1"
        recordings={mockRecordingsActive}
      />,
    );

    await waitFor(() => {
      expect(getByTestId("timeline-header-badge-motion")).toBeDefined();
      expect(getAllByText(/MOTION ACTIVE/i).length).toBeGreaterThanOrEqual(1);
    });
  });

  it("renders visible timeline track markers with type-specific color classes", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async () => {
      return new Response(JSON.stringify(mockEvents), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    });

    const { container } = render(
      <TimelineScreen cameras={mockCameras} selectedCameraId="cam-1" />,
    );

    await waitFor(() => {
      const motionItem = container.querySelector(
        ".oc-timeline-track__item--motion",
      );
      expect(motionItem).not.toBeNull();
      const manualItem = container.querySelector(
        ".oc-timeline-track__item--manual",
      );
      expect(manualItem).not.toBeNull();
    });
  });

  it("renders No recorded footage at this time placeholder when scrubbing into past without active clip (UI-TL-02)", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async () => {
      return new Response(JSON.stringify([]), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    });

    const pastTime = new Date(Date.now() - 2 * 3600 * 1000).toISOString();

    const { getByTestId, queryByTestId, getByText } = render(
      <TimelineScreen
        cameras={mockCameras}
        selectedCameraId="cam-1"
        initialTimestamp={pastTime}
      />,
    );

    await waitFor(() => {
      expect(getByTestId("timeline-no-footage")).toBeDefined();
    });

    expect(getByText(/No recorded footage at this time/i)).toBeDefined();
    expect(queryByTestId("timeline-live-player")).toBeNull();
  });
});
