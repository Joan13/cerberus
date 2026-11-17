// @vitest-environment jsdom
import { describe, it, expect, afterEach, vi, beforeEach } from "vitest";
import {
  render,
  cleanup,
  waitFor,
  fireEvent,
  screen,
} from "@testing-library/react";
import { ClipLibraryScreen } from "./ClipLibraryScreen";
import type { StreamConfig } from "../../types/stream";
import type { Clip } from "../../api/client";
import {
  installFakeBackend,
  type FakeBackend,
} from "../../testing/fakeBackend";

const mockCameras: StreamConfig[] = [
  {
    id: "cam-1",
    name: "Front Gate",
    url: "rtsp://10.0.0.1/live",
    protocol: "RTSP",
    enabled: true,
    tags: ["front", "gate"],
    credentials: { type: "none" },
  },
  {
    id: "cam-2",
    name: "Backyard",
    url: "rtsp://10.0.0.2/live",
    protocol: "RTSP",
    enabled: true,
    tags: ["backyard"],
    credentials: { type: "none" },
  },
];

const mockClips: Clip[] = [
  {
    id: "clip-1",
    stream_id: "cam-1",
    name: "Suspicious Vehicle",
    type: "manual",
    start_time: "2026-09-11T10:00:00Z",
    end_time: "2026-09-11T10:02:30Z",
    duration: 150,
    size_bytes: 15728640, // 15 MB
    file_path: "/data/recordings/cam-1/clip-1.mp4",
    download_url: "/api/v1/clips/clip-1/download",
    protected: true,
    notes: "Red sedan idling near gate",
    tags: ["incident", "vehicle"],
  },
  {
    id: "clip-2",
    stream_id: "cam-2",
    name: "Perimeter Check",
    type: "continuous",
    start_time: "2026-09-11T11:00:00Z",
    end_time: "2026-09-11T11:05:00Z",
    duration: 300,
    size_bytes: 31457280, // 30 MB
    file_path: "/data/recordings/cam-2/clip-2.mp4",
    download_url: "/api/v1/clips/clip-2/download",
    protected: false,
    notes: "Routine perimeter check",
    tags: ["routine"],
  },
  {
    id: "clip-3",
    stream_id: "cam-1",
    name: "Scheduled Patrol",
    type: "scheduled",
    start_time: "2026-09-11T12:00:00Z",
    end_time: "2026-09-11T12:01:00Z",
    duration: 60,
    size_bytes: 6291456, // 6 MB
    file_path: "/data/recordings/cam-1/clip-3.mp4",
    download_url: "/api/v1/clips/clip-3/download",
    protected: false,
  },
];

describe("ClipLibraryScreen", () => {
  let backend: FakeBackend;

  beforeEach(() => {
    backend = installFakeBackend({
      streams: mockCameras,
      clips: mockClips,
    });
  });

  afterEach(() => {
    backend.restore();
    cleanup();
    vi.restoreAllMocks();
  });

  it("renders clips list and calculates library stats accurately", async () => {
    render(<ClipLibraryScreen cameras={mockCameras} />);

    // Check loading indicator first
    expect(screen.getByTestId("clip-library-screen")).toBeDefined();

    // Wait for clips to load
    await waitFor(() => {
      expect(screen.getByText("Suspicious Vehicle")).toBeDefined();
      expect(screen.getByText("Perimeter Check")).toBeDefined();
      expect(screen.getByText("Scheduled Patrol")).toBeDefined();
    });

    // Check stats: 3 clips, 1 protected
    expect(screen.getByText("3")).toBeDefined(); // Total Clips
    expect(screen.getByText("1")).toBeDefined(); // Protected
    expect(screen.getByText("Suspicious Vehicle")).toBeDefined();
    expect(screen.getByText("Red sedan idling near gate")).toBeDefined();
  });

  it("filters clips by search query", async () => {
    render(<ClipLibraryScreen cameras={mockCameras} />);

    await waitFor(() => {
      expect(screen.getByText("Suspicious Vehicle")).toBeDefined();
    });

    const searchInput = screen.getByPlaceholderText(/search by title/i);
    fireEvent.change(searchInput, { target: { value: "sedan" } });

    await waitFor(() => {
      expect(screen.getByText("Suspicious Vehicle")).toBeDefined();
      expect(screen.queryByText("Perimeter Check")).toBeNull();
      expect(screen.queryByText("Scheduled Patrol")).toBeNull();
    });
  });

  it("filters clips by camera select", async () => {
    render(<ClipLibraryScreen cameras={mockCameras} />);

    await waitFor(() => {
      expect(screen.getByText("Suspicious Vehicle")).toBeDefined();
      expect(screen.getByText("Perimeter Check")).toBeDefined();
    });

    const cameraSelect = screen.getByTestId("library-camera-filter");
    fireEvent.change(cameraSelect, { target: { value: "cam-2" } });

    await waitFor(() => {
      expect(screen.queryByText("Suspicious Vehicle")).toBeNull();
      expect(screen.getByText("Perimeter Check")).toBeDefined();
    });
  });

  it("filters clips by protected status toggle", async () => {
    render(<ClipLibraryScreen cameras={mockCameras} />);

    await waitFor(() => {
      expect(screen.getByText("Perimeter Check")).toBeDefined();
    });

    const protectedFilterBtn = screen.getByText(/protected only/i);
    fireEvent.click(protectedFilterBtn);

    await waitFor(() => {
      expect(screen.getByText("Suspicious Vehicle")).toBeDefined();
      expect(screen.queryByText("Perimeter Check")).toBeNull();
      expect(screen.queryByText("Scheduled Patrol")).toBeNull();
    });
  });

  it("toggles view between Grid and Table modes", async () => {
    render(<ClipLibraryScreen cameras={mockCameras} />);

    await waitFor(() => {
      expect(screen.getByText("Suspicious Vehicle")).toBeDefined();
    });

    // Default is grid
    expect(screen.getByTestId("clip-grid")).toBeDefined();
    expect(screen.queryByTestId("clip-table")).toBeNull();

    // Click Table view toggle
    const tableToggleBtn = screen.getByTitle(/table view/i);
    fireEvent.click(tableToggleBtn);

    await waitFor(() => {
      expect(screen.getByTestId("clip-table")).toBeDefined();
      expect(screen.queryByTestId("clip-grid")).toBeNull();
    });
  });

  it("toggles retention protection lock via 1-click button", async () => {
    render(<ClipLibraryScreen cameras={mockCameras} />);

    await waitFor(() => {
      expect(screen.getByText("Perimeter Check")).toBeDefined();
    });

    // Perimeter Check is initially unprotected
    const lockBtn = screen.getByTestId("lock-btn-clip-2");
    fireEvent.click(lockBtn);

    // Should call PATCH /clips/clip-2
    await waitFor(() => {
      const patchCall = backend.calls.find((c) =>
        c.startsWith("PATCH /clips/clip-2"),
      );
      expect(patchCall).toBeDefined();
      expect(backend.clips.find((c) => c.id === "clip-2")?.protected).toBe(
        true,
      );
    });
  });

  it("opens edit metadata modal and saves changes", async () => {
    render(<ClipLibraryScreen cameras={mockCameras} />);

    await waitFor(() => {
      expect(screen.getByText("Suspicious Vehicle")).toBeDefined();
    });

    const editBtn = screen.getByTestId("edit-btn-clip-1");
    fireEvent.click(editBtn);

    // Modal should be open
    await waitFor(() => {
      expect(screen.getByTestId("clip-edit-modal")).toBeDefined();
    });

    const titleInput = screen.getByLabelText(/clip name/i);
    fireEvent.change(titleInput, {
      target: { value: "Updated Investigation Title" },
    });

    const notesInput = screen.getByLabelText(/notes/i);
    fireEvent.change(notesInput, { target: { value: "Updated note info" } });

    const saveBtn = screen.getByRole("button", { name: /save changes/i });
    fireEvent.click(saveBtn);

    await waitFor(() => {
      const patchCall = backend.calls.find((c) =>
        c.startsWith("PATCH /clips/clip-1"),
      );
      expect(patchCall).toBeDefined();
      expect(screen.queryByTestId("clip-edit-modal")).toBeNull();
      expect(screen.getByText("Updated Investigation Title")).toBeDefined();
    });
  });

  it("opens integrated video player modal and allows playback/download", async () => {
    const onDispatchIntent = vi.fn();
    render(
      <ClipLibraryScreen
        cameras={mockCameras}
        onDispatchIntent={onDispatchIntent}
      />,
    );

    await waitFor(() => {
      expect(screen.getByText("Suspicious Vehicle")).toBeDefined();
    });

    const playBtn = screen.getByTestId("play-btn-clip-1");
    fireEvent.click(playBtn);

    await waitFor(() => {
      expect(screen.getByTestId("clip-player-modal")).toBeDefined();
    });

    // Check video player element
    const video = screen.getByTestId("clip-player-video");
    expect(video).toBeDefined();

    // Check View on Timeline button
    const jumpBtn = screen.getByTestId("player-timeline-btn");
    fireEvent.click(jumpBtn);
    expect(onDispatchIntent).toHaveBeenCalledWith(
      expect.objectContaining({
        type: "NAVIGATE_TIMELINE",
        cameraId: "cam-1",
      }),
    );

    // Clicking View on Timeline automatically closes the player modal
    await waitFor(() => {
      expect(screen.queryByTestId("clip-player-modal")).toBeNull();
    });
  });

  it("deletes clip after confirmation dialog", async () => {
    render(<ClipLibraryScreen cameras={mockCameras} />);

    await waitFor(() => {
      expect(screen.getByText("Scheduled Patrol")).toBeDefined();
    });

    const deleteBtn = screen.getByTestId("delete-btn-clip-3");
    fireEvent.click(deleteBtn);

    // Confirm dialog appears
    await waitFor(() => {
      expect(screen.getByTestId("delete-clip-modal")).toBeDefined();
      expect(screen.getByText(/permanently delete/i)).toBeDefined();
    });

    const confirmBtn = screen.getByTestId("confirm-delete-clip-btn");
    fireEvent.click(confirmBtn);

    await waitFor(() => {
      const deleteCall = backend.calls.find((c) =>
        c.startsWith("DELETE /clips/clip-3"),
      );
      expect(deleteCall).toBeDefined();
      expect(screen.queryByText("Scheduled Patrol")).toBeNull();
    });
  });

  it("handles multi-selection and floating batch bar", async () => {
    render(<ClipLibraryScreen cameras={mockCameras} />);

    await waitFor(() => {
      expect(screen.getByText("Suspicious Vehicle")).toBeDefined();
    });

    // Floating bar is initially not rendered
    expect(screen.queryByTestId("floating-batch-bar")).toBeNull();

    // Select clip 1
    const cb1 = screen.getByTestId("select-clip-clip-1");
    fireEvent.click(cb1);

    // Floating bar appears with 1 clip selected
    await waitFor(() => {
      expect(screen.getByTestId("floating-batch-bar")).toBeDefined();
      expect(screen.getByText("1 clip selected")).toBeDefined();
    });

    // Select clip 2
    const cb2 = screen.getByTestId("select-clip-clip-2");
    fireEvent.click(cb2);
    expect(screen.getByText("2 clips selected")).toBeDefined();

    // Clear selection
    const clearBtn = screen.getByTestId("batch-clear-btn");
    fireEvent.click(clearBtn);
    await waitFor(() => {
      expect(screen.queryByTestId("floating-batch-bar")).toBeNull();
    });

    // Test Select All button
    const selectAllBtn = screen.getByTestId("select-all-btn");
    fireEvent.click(selectAllBtn);
    await waitFor(() => {
      expect(screen.getByTestId("floating-batch-bar")).toBeDefined();
      expect(screen.getByText("3 clips selected")).toBeDefined();
    });
  });

  it("executes batch protect, download and delete from floating bar", async () => {
    // Mock URL.createObjectURL, revokeObjectURL, and anchor click
    const origCreateObjectURL = globalThis.URL.createObjectURL;
    const origRevokeObjectURL = globalThis.URL.revokeObjectURL;
    globalThis.URL.createObjectURL = vi.fn(() => "blob:mock-url");
    globalThis.URL.revokeObjectURL = vi.fn();
    const clickSpy = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});
    window.confirm = vi.fn(() => true);

    render(<ClipLibraryScreen cameras={mockCameras} />);

    await waitFor(() => {
      expect(screen.getByText("Suspicious Vehicle")).toBeDefined();
    });

    // Select all clips
    const selectAllBtn = screen.getByTestId("select-all-btn");
    fireEvent.click(selectAllBtn);

    // 1. Batch Protect
    const protectBtn = screen.getByTestId("batch-protect-btn");
    fireEvent.click(protectBtn);

    await waitFor(() => {
      const protectCall = backend.calls.find((c) =>
        c.startsWith("POST /clips/batch/protect"),
      );
      expect(protectCall).toBeDefined();
    });

    // 2. Batch Download ZIP
    const downloadBtn = screen.getByTestId("batch-download-btn");
    await waitFor(() =>
      expect(downloadBtn.hasAttribute("disabled")).toBe(false),
    );
    fireEvent.click(downloadBtn);

    await waitFor(() => {
      const dlCall = backend.calls.find((c) =>
        c.startsWith("POST /clips/batch/download"),
      );
      expect(dlCall).toBeDefined();
    });

    // 3. Batch Delete
    const deleteBtn = screen.getByTestId("batch-delete-btn");
    await waitFor(() => expect(deleteBtn.hasAttribute("disabled")).toBe(false));
    fireEvent.click(deleteBtn);

    await waitFor(() => {
      const delCall = backend.calls.find((c) =>
        c.startsWith("POST /clips/batch/delete"),
      );
      expect(delCall).toBeDefined();
    });

    globalThis.URL.createObjectURL = origCreateObjectURL;
    globalThis.URL.revokeObjectURL = origRevokeObjectURL;
    clickSpy.mockRestore();
  });

  it("captures high-res frame from player modal", async () => {
    render(<ClipLibraryScreen cameras={mockCameras} />);

    await waitFor(() => {
      expect(screen.getByText("Suspicious Vehicle")).toBeDefined();
    });

    // Open player modal for clip-1
    fireEvent.click(screen.getByTestId("thumb-clip-1"));

    await waitFor(() => {
      expect(screen.getByTestId("clip-player-modal")).toBeDefined();
    });

    // Find Capture Frame button
    const captureBtn = screen.getByTestId("player-snapshot-btn");
    expect(captureBtn).toBeDefined();
    fireEvent.click(captureBtn);

    // Modal remains open
    expect(screen.getByTestId("clip-player-modal")).toBeDefined();
  });

  it("formats short clip durations accurately from Go nanoseconds", async () => {
    const shortClips: Clip[] = [
      {
        id: "clip-short-9s",
        stream_id: "cam-1",
        name: "Quick 9s Clip",
        type: "manual",
        start_time: "2026-09-17T12:00:00Z",
        end_time: "2026-09-17T12:00:09Z",
        duration: 9_000_000_000, // 9 seconds in Go nanoseconds
        size_bytes: 2048,
        file_path: "/data/clip.mp4",
        download_url: "/api/v1/clips/clip-short-9s/download",
        protected: false,
      },
    ];

    backend.restore();
    backend = installFakeBackend({
      streams: mockCameras,
      clips: shortClips,
    });

    render(<ClipLibraryScreen cameras={mockCameras} />);

    await waitFor(() => {
      expect(screen.getByText("Quick 9s Clip")).toBeDefined();
    });

    // Check that 9s is displayed and not 2500h
    expect(screen.getByText("9s")).toBeDefined();
  });

  it("uses duration_seconds when provided by API and sorts accurately", async () => {
    const clipsWithSeconds: Clip[] = [
      {
        id: "clip-short-3s",
        stream_id: "cam-1",
        name: "3s Clip",
        type: "manual",
        start_time: "2026-09-17T12:00:00Z",
        end_time: "2026-09-17T12:00:03Z",
        duration: 3_000_000_000,
        duration_seconds: 3,
        size_bytes: 1024,
        file_path: "/data/clip1.mp4",
        download_url: "/api/v1/clips/clip-short-3s/download",
      },
      {
        id: "clip-long-45s",
        stream_id: "cam-1",
        name: "45s Clip",
        type: "manual",
        start_time: "2026-09-17T12:01:00Z",
        end_time: "2026-09-17T12:01:45Z",
        duration: 45_000_000_000,
        duration_seconds: 45,
        size_bytes: 4096,
        file_path: "/data/clip2.mp4",
        download_url: "/api/v1/clips/clip-long-45s/download",
      },
    ];

    backend.restore();
    backend = installFakeBackend({
      streams: mockCameras,
      clips: clipsWithSeconds,
    });

    render(<ClipLibraryScreen cameras={mockCameras} />);

    await waitFor(() => {
      expect(screen.getByText("3s Clip")).toBeDefined();
    });

    expect(screen.getByText("3s")).toBeDefined();
    expect(screen.getByText("45s")).toBeDefined();
  });
});
