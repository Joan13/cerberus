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
];

const now = Date.now();
const mockEvents: TimelineItem[] = [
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
];

describe("TimelineScreen Trimming & Export", () => {
  it("toggles trim mode, displays TrimBar and overlay, and sets IN/OUT markers", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(
      async (input: RequestInfo | URL) => {
        const url =
          typeof input === "string"
            ? input
            : input instanceof URL
              ? input.href
              : input.url;
        if (url.includes("/timeline")) {
          return new Response(JSON.stringify(mockEvents), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          });
        }
        return new Response("not found", { status: 404 });
      },
    );

    const { getByTestId, queryByTestId, getByText, getByTitle } = render(
      <TimelineScreen cameras={mockCameras} selectedCameraId="cam-1" />,
    );

    // Initially TrimBar is not present
    expect(queryByTestId("trim-bar")).toBeNull();
    expect(queryByTestId("timeline-trim-overlay")).toBeNull();

    // Toggle trim mode
    const trimToggle = getByTestId("trim-mode-toggle");
    fireEvent.click(trimToggle);

    // TrimBar and overlay are now visible
    expect(getByTestId("trim-bar")).toBeDefined();
    expect(getByTestId("timeline-trim-overlay")).toBeDefined();
    expect(getByTestId("trim-handle-in")).toBeDefined();
    expect(getByTestId("trim-handle-out")).toBeDefined();

    // Set IN and OUT points to current playhead
    const setInBtn = getByTitle("Set IN point to current playhead position");
    fireEvent.click(setInBtn);

    // Loop preview toggle
    const loopBtn = getByTitle("Loop playback between IN and OUT markers");
    fireEvent.click(loopBtn);
    expect(getByText("LOOPING")).toBeDefined();

    // Close trim mode
    const closeBtn = getByTitle("Close trimming bar");
    fireEvent.click(closeBtn);
    expect(queryByTestId("trim-bar")).toBeNull();
  });

  it("opens ExportModal, initiates export and shows progress", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(
      async (input: RequestInfo | URL) => {
        const url =
          typeof input === "string"
            ? input
            : input instanceof URL
              ? input.href
              : input.url;
        if (url.includes("/timeline")) {
          return new Response(JSON.stringify(mockEvents), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          });
        }
        if (url.includes("/export") && !url.includes("exp-test-1")) {
          return new Response(
            JSON.stringify({
              id: "exp-test-1",
              stream_id: "cam-1",
              start_time: new Date(now - 60000).toISOString(),
              end_time: new Date(now).toISOString(),
              duration_seconds: 60,
              format: "mp4",
              mode: "copy",
              status: "processing",
              progress: 50,
              download_url: "/api/v1/export/exp-test-1/download",
              created_at: new Date().toISOString(),
            }),
            { status: 202, headers: { "Content-Type": "application/json" } },
          );
        }
        if (url.includes("exp-test-1")) {
          return new Response(
            JSON.stringify({
              id: "exp-test-1",
              stream_id: "cam-1",
              start_time: new Date(now - 60000).toISOString(),
              end_time: new Date(now).toISOString(),
              duration_seconds: 60,
              format: "mp4",
              mode: "copy",
              status: "completed",
              progress: 100,
              size_bytes: 1048576,
              download_url: "/api/v1/export/exp-test-1/download",
              created_at: new Date().toISOString(),
              completed_at: new Date().toISOString(),
            }),
            { status: 200, headers: { "Content-Type": "application/json" } },
          );
        }
        return new Response("not found", { status: 404 });
      },
    );

    const { getByTestId, getByText } = render(
      <TimelineScreen cameras={mockCameras} selectedCameraId="cam-1" />,
    );

    // Open Trim Mode
    fireEvent.click(getByTestId("trim-mode-toggle"));

    // Click Export Selection
    fireEvent.click(getByText("EXPORT SELECTION"));

    // Export modal is displayed
    const modal = getByTestId("export-modal");
    expect(modal).toBeDefined();
    expect(getByText("CONTAINER FORMAT")).toBeDefined();

    // Check burn overlay option
    const burnCheckbox = getByTestId("burn-overlay-checkbox");
    expect(burnCheckbox).toBeDefined();
    fireEvent.click(burnCheckbox);

    // Click Start Export
    const startExportBtn = getByText("Start Export");
    fireEvent.click(startExportBtn);

    // Verify modal transitions to progress view
    await waitFor(() => {
      expect(modal.textContent).toMatch(/PROCESSING|COMPLETED|Processing/i);
    });
  });
});
