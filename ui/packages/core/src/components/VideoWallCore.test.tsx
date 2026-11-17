// @vitest-environment jsdom
import React from "react";
import { describe, it, expect, vi, afterEach } from "vitest";
import { render, fireEvent, cleanup } from "@testing-library/react";
import { VideoWallCore } from "./VideoWallCore";
import { EmbeddedNavigationAdapter } from "../adapters/navigation";
import type { NavigationIntent } from "../types/navigation";
import type { StreamConfig, RestreamStatus } from "../types/stream";

afterEach(() => {
  cleanup();
});

const cameras: StreamConfig[] = [
  {
    id: "cam-alpha",
    name: "Alpha Entrance Cam",
    url: "rtsp://10.0.0.1:554/live",
    protocol: "RTSP",
    enabled: true,
    tags: ["entrance"],
    credentials: { type: "basic", username: "admin", password: "pwd" },
  },
  {
    id: "cam-beta",
    name: "Beta Disabled Feed",
    url: "http://10.0.0.2:8080/mjpeg",
    protocol: "MJPEG",
    enabled: false,
    tags: ["indoor"],
    credentials: { type: "none" },
  },
  {
    id: "cam-gamma",
    name: "Gamma Failing Stream",
    url: "rtsps://10.0.0.3:322/sec",
    protocol: "RTSPS",
    enabled: true,
    tags: ["perimeter"],
    credentials: { type: "bearer", token: "tok" },
  },
];

// Camera health is reported by the restream hub, not stored on the config.
const restreams: Record<string, RestreamStatus> = {
  "cam-alpha": {
    stream_id: "cam-alpha",
    slug: "/live/alpha",
    port: 8554,
    upstream_active: true,
    active_clients: [],
    total_connections: 0,
  },
  "cam-gamma": {
    stream_id: "cam-gamma",
    slug: "/live/gamma",
    port: 8555,
    upstream_active: false,
    upstream_error: "Connection timeout",
    active_clients: [],
    total_connections: 0,
  },
};

const wall = (
  props: Partial<React.ComponentProps<typeof VideoWallCore>> = {},
) => <VideoWallCore cameras={cameras} restreams={restreams} {...props} />;

describe("VideoWallCore Component Suite", () => {
  it("mounts cleanly in complete isolation without external providers", () => {
    const { getByText, getAllByText } = render(wall());

    expect(getByText("Connected")).toBeDefined();
    expect(getAllByText("Alpha Entrance Cam").length).toBeGreaterThan(0);
  });

  it("handles grid layout switching via the column stepper", () => {
    const onLayoutChange = vi.fn();
    const adapter = new EmbeddedNavigationAdapter({ onLayoutChange });

    const { getByLabelText } = render(
      wall({ performanceProfile: "wall", navigationAdapter: adapter }),
    );

    // Default route layout is 2 columns; one step up is 3x3.
    fireEvent.click(getByLabelText("More columns"));

    expect(onLayoutChange).toHaveBeenCalledWith("grid-3x3");
    expect(adapter.getCurrentState().layout).toBe("grid-3x3");
  });

  it("preserves full camera roster and allows column adjustments in embedded mode", () => {
    const { getByLabelText, container } = render(
      wall({ performanceProfile: "embedded" }),
    );

    // Embedded mode no longer silently truncates cameras or caps columns
    const more = getByLabelText("More columns") as HTMLButtonElement;
    expect(more.disabled).toBe(false);
    expect(more.title).toBe("More columns");
    expect(container.querySelectorAll(".oc-tile").length).toBe(cameras.length);
  });

  it("opens a camera only from the picture, never from its overlay controls", () => {
    const onCameraSelect = vi.fn();
    const onIntent = vi.fn();
    const adapter = new EmbeddedNavigationAdapter({ onCameraSelect, onIntent });

    const { getByText, getAllByText, getByLabelText } = render(
      wall({ performanceProfile: "embedded", navigationAdapter: adapter }),
    );

    // A control layered over the tile must not navigate: that was the bug.
    fireEvent.click(getByLabelText("Take snapshot of Alpha Entrance Cam"));
    expect(onCameraSelect).not.toHaveBeenCalled();

    fireEvent.click(getByLabelText("Open Alpha Entrance Cam"));

    expect(onCameraSelect).toHaveBeenCalledWith("cam-alpha");
    expect(onIntent).toHaveBeenCalledWith({
      type: "SELECT_CAMERA",
      cameraId: "cam-alpha",
    });

    expect(getByText("Back to wall")).toBeDefined();
    expect(getByText("rtsp://10.0.0.1:554/live")).toBeDefined();

    fireEvent.click(getByText("Back to wall"));
    expect(getAllByText("Alpha Entrance Cam").length).toBeGreaterThan(0);
  });

  it("reports disabled and upstream-failed cameras as dead tiles", () => {
    const { getByText, getAllByText } = render(wall());

    expect(getAllByText("Beta Disabled Feed").length).toBeGreaterThan(0);
    expect(getAllByText("Gamma Failing Stream").length).toBeGreaterThan(0);

    // The wall states the fault itself rather than only dimming the tile.
    expect(getByText("DISABLED")).toBeDefined();
    expect(getByText("NO SIGNAL")).toBeDefined();
    expect(getByText("Connection timeout")).toBeDefined();
    expect(getByText("Faults")).toBeDefined();
  });

  it("degrades gracefully and renders fallback message when cameras list is empty", () => {
    const { getByText } = render(<VideoWallCore cameras={[]} />);

    expect(getByText("No cameras in this view")).toBeDefined();
  });

  it("does not mutate window history in embedded mode", () => {
    const pushStateSpy = vi.spyOn(window.history, "pushState");
    const intents: NavigationIntent[] = [];
    const adapter = new EmbeddedNavigationAdapter({
      onIntent: (i) => intents.push(i),
    });

    const { getByLabelText } = render(wall({ navigationAdapter: adapter }));

    fireEvent.click(getByLabelText("Open Alpha Entrance Cam"));

    expect(intents).toEqual([{ type: "SELECT_CAMERA", cameraId: "cam-alpha" }]);
    expect(pushStateSpy).not.toHaveBeenCalled();

    pushStateSpy.mockRestore();
  });

  it("opens Camera Settings modal when SETTINGS is clicked in camera focus", () => {
    const { getByText } = render(
      wall({ activeView: "camera_detail", selectedCameraId: "cam-alpha" }),
    );

    const settingsBtn = getByText("SETTINGS");
    expect(settingsBtn).toBeDefined();
    fireEvent.click(settingsBtn);

    expect(getByText(/SETTINGS · Alpha Entrance Cam/)).toBeDefined();
    expect(getByText("Motion Detection")).toBeDefined();
    expect(getByText("Scheduled Recording")).toBeDefined();
    expect(getByText("Display & Audio")).toBeDefined();
  });

  it("controls per-tile audio mute/unmute state (VW-11)", () => {
    const { getByLabelText } = render(wall());

    const muteBtn = getByLabelText("Unmute audio for Alpha Entrance Cam");
    expect(muteBtn).toBeDefined();

    fireEvent.click(muteBtn);
    expect(getByLabelText("Mute audio for Alpha Entrance Cam")).toBeDefined();

    fireEvent.click(getByLabelText("Mute audio for Alpha Entrance Cam"));
    expect(getByLabelText("Unmute audio for Alpha Entrance Cam")).toBeDefined();
  });

  it("toggles framing mode between fit and fill both globally and per-tile (VW-08)", () => {
    const { getByText, getByLabelText } = render(wall());

    expect(getByText("Framing: COVER")).toBeDefined();

    fireEvent.click(getByText("Framing: COVER"));
    expect(getByText("Framing: CONTAIN")).toBeDefined();

    const tileFramingBtn = getByLabelText(
      "Toggle framing mode for Alpha Entrance Cam",
    );
    expect(tileFramingBtn).toBeDefined();
    fireEvent.click(tileFramingBtn);
    expect(tileFramingBtn.textContent).toContain("FILL");
  });

  it("supports saving, restoring and deleting custom presets in localStorage (VW-03, VW-10)", () => {
    localStorage.clear();
    const { getByText, getByPlaceholderText, getByLabelText, queryByText } =
      render(wall());

    const saveLayoutBtn = getByText("Save Layout");
    fireEvent.click(saveLayoutBtn);

    const input = getByPlaceholderText("Preset Name");
    fireEvent.change(input, { target: { value: "HQ Security Night" } });
    fireEvent.click(getByText("Save"));

    expect(getByText("HQ Security Night")).toBeDefined();
    const stored = localStorage.getItem("cerberus_wall_presets");
    expect(stored).toContain("HQ Security Night");

    const deleteBtn = getByLabelText("Delete preset HQ Security Night");
    fireEvent.click(deleteBtn);

    expect(queryByText("HQ Security Night")).toBeNull();
  });

  it("handles container-scoped keyboard shortcuts for layout, mute, and escape (EMB-04, VW-13)", () => {
    const onLayoutChange = vi.fn();
    const adapter = new EmbeddedNavigationAdapter({ onLayoutChange });

    const { getByRole, getByLabelText } = render(
      wall({ navigationAdapter: adapter }),
    );

    const container = getByRole("region", { name: "Video Wall" });

    // Key '1' switches to 1x1
    fireEvent.keyDown(container, { key: "1" });
    expect(onLayoutChange).toHaveBeenCalledWith("grid-1x1");

    // Key '2' switches to 2x2
    fireEvent.keyDown(container, { key: "2" });
    expect(onLayoutChange).toHaveBeenCalledWith("grid-2x2");

    // Key 'm' toggles mute
    expect(getByLabelText("Unmute audio for Alpha Entrance Cam")).toBeDefined();
    fireEvent.keyDown(container, { key: "m" });
    expect(getByLabelText("Mute audio for Alpha Entrance Cam")).toBeDefined();
  });

  it("displays reconnection countdown overlay on stream drop with exponential backoff (VW-09)", async () => {
    const { container, findByText } = render(wall());

    const img = container.querySelector(".oc-tile__frame") as HTMLImageElement;
    expect(img).toBeDefined();

    // Trigger error on image
    fireEvent.error(img);

    const reconnectMsg = await findByText(/SIGNAL INTERRUPTED \/\/ ATTEMPT 1/);
    expect(reconnectMsg).toBeDefined();
    expect(container.textContent).toContain("Retry Now");
  });

  it("locks only other recording controls except STOP MOTION when Motion is active in camera focus", () => {
    const recordings = {
      "cam-alpha": {
        stream_id: "cam-alpha",
        recording: false,
        motion_armed: true,
        motion_supported: true,
      },
    };

    const { getByText } = render(
      wall({
        activeView: "camera_detail",
        selectedCameraId: "cam-alpha",
        recordings: recordings as any,
      }),
    );

    const stopMotionBtn = getByText("STOP MOTION").closest(
      "button",
    ) as HTMLButtonElement;
    expect(stopMotionBtn).toBeDefined();
    expect(stopMotionBtn.disabled).toBe(false);

    const recordBtn = getByText("RECORD").closest(
      "button",
    ) as HTMLButtonElement;
    expect(recordBtn.disabled).toBe(true);

    const continuousBtn = getByText("CONTINUOUS").closest(
      "button",
    ) as HTMLButtonElement;
    expect(continuousBtn.disabled).toBe(true);

    const scheduledBtn = getByText("SCHEDULED").closest(
      "button",
    ) as HTMLButtonElement;
    expect(scheduledBtn.disabled).toBe(true);

    const snapshotBtn = getByText("Snapshot").closest(
      "button",
    ) as HTMLButtonElement;
    expect(snapshotBtn.disabled).toBe(false);

    const backBtn = getByText("Back to wall").closest(
      "button",
    ) as HTMLButtonElement;
    expect(backBtn.disabled).toBe(false);

    const settingsBtn = getByText("SETTINGS").closest(
      "button",
    ) as HTMLButtonElement;
    expect(settingsBtn.disabled).toBe(false);

    const timelineBtn = getByText("Timeline").closest(
      "button",
    ) as HTMLButtonElement;
    expect(timelineBtn.disabled).toBe(false);
  });

  it("locks only other recording controls except STOP RECORDING when Recording is active in camera focus", () => {
    const recordings = {
      "cam-alpha": {
        stream_id: "cam-alpha",
        recording: true,
        mode: "manual" as const,
        motion_armed: false,
        motion_supported: true,
      },
    };

    const { getByText } = render(
      wall({
        activeView: "camera_detail",
        selectedCameraId: "cam-alpha",
        recordings: recordings as any,
      }),
    );

    const stopRecordBtn = getByText("STOP RECORDING").closest(
      "button",
    ) as HTMLButtonElement;
    expect(stopRecordBtn).toBeDefined();
    expect(stopRecordBtn.disabled).toBe(false);

    const motionBtn = getByText("MOTION").closest(
      "button",
    ) as HTMLButtonElement;
    expect(motionBtn.disabled).toBe(true);

    const continuousBtn = getByText("CONTINUOUS").closest(
      "button",
    ) as HTMLButtonElement;
    expect(continuousBtn.disabled).toBe(true);

    const scheduledBtn = getByText("SCHEDULED").closest(
      "button",
    ) as HTMLButtonElement;
    expect(scheduledBtn.disabled).toBe(true);

    const snapshotBtn = getByText("Snapshot").closest(
      "button",
    ) as HTMLButtonElement;
    expect(snapshotBtn.disabled).toBe(false);

    const backBtn = getByText("Back to wall").closest(
      "button",
    ) as HTMLButtonElement;
    expect(backBtn.disabled).toBe(false);

    const settingsBtn = getByText("SETTINGS").closest(
      "button",
    ) as HTMLButtonElement;
    expect(settingsBtn.disabled).toBe(false);

    const timelineBtn = getByText("Timeline").closest(
      "button",
    ) as HTMLButtonElement;
    expect(timelineBtn.disabled).toBe(false);
  });

  it("enables all controls when neither Motion nor Recording is active", () => {
    const recordings = {
      "cam-alpha": {
        stream_id: "cam-alpha",
        recording: false,
        motion_armed: false,
        motion_supported: true,
      },
    };

    const { getByText } = render(
      wall({
        activeView: "camera_detail",
        selectedCameraId: "cam-alpha",
        recordings: recordings as any,
      }),
    );

    expect(
      (getByText("MOTION").closest("button") as HTMLButtonElement).disabled,
    ).toBe(false);
    expect(
      (getByText("RECORD").closest("button") as HTMLButtonElement).disabled,
    ).toBe(false);
    expect(
      (getByText("CONTINUOUS").closest("button") as HTMLButtonElement).disabled,
    ).toBe(false);
    expect(
      (getByText("SCHEDULED").closest("button") as HTMLButtonElement).disabled,
    ).toBe(false);
    expect(
      (getByText("Snapshot").closest("button") as HTMLButtonElement).disabled,
    ).toBe(false);
    expect(
      (getByText("Back to wall").closest("button") as HTMLButtonElement)
        .disabled,
    ).toBe(false);
    expect(
      (getByText("SETTINGS").closest("button") as HTMLButtonElement).disabled,
    ).toBe(false);
    expect(
      (getByText("Timeline").closest("button") as HTMLButtonElement).disabled,
    ).toBe(false);
  });

  it("locks only other recording controls exclusively while Continuous recording is active", () => {
    const recordings = {
      "cam-alpha": {
        stream_id: "cam-alpha",
        recording: true,
        mode: "continuous",
        motion_armed: false,
        motion_supported: true,
      },
    };

    const { getByText } = render(
      wall({
        activeView: "camera_detail",
        selectedCameraId: "cam-alpha",
        recordings: recordings as any,
      }),
    );

    const stopContinuousBtn = getByText("STOP CONTINUOUS").closest(
      "button",
    ) as HTMLButtonElement;
    expect(stopContinuousBtn.disabled).toBe(false);

    expect(
      (getByText("RECORD").closest("button") as HTMLButtonElement).disabled,
    ).toBe(true);
    expect(
      (getByText("SCHEDULED").closest("button") as HTMLButtonElement).disabled,
    ).toBe(true);
    expect(
      (getByText("MOTION").closest("button") as HTMLButtonElement).disabled,
    ).toBe(true);
    expect(
      (getByText("Snapshot").closest("button") as HTMLButtonElement).disabled,
    ).toBe(false);
    expect(
      (getByText("Back to wall").closest("button") as HTMLButtonElement)
        .disabled,
    ).toBe(false);
    expect(
      (getByText("Timeline").closest("button") as HTMLButtonElement).disabled,
    ).toBe(false);
  });

  it("locks only other recording controls exclusively while Scheduled recording is active", () => {
    const recordings = {
      "cam-alpha": {
        stream_id: "cam-alpha",
        recording: true,
        mode: "scheduled",
        motion_armed: false,
        motion_supported: true,
      },
    };

    const { getByText } = render(
      wall({
        activeView: "camera_detail",
        selectedCameraId: "cam-alpha",
        recordings: recordings as any,
      }),
    );

    const stopScheduledBtn = getByText("STOP SCHEDULED").closest(
      "button",
    ) as HTMLButtonElement;
    expect(stopScheduledBtn.disabled).toBe(false);

    expect(
      (getByText("RECORD").closest("button") as HTMLButtonElement).disabled,
    ).toBe(true);
    expect(
      (getByText("CONTINUOUS").closest("button") as HTMLButtonElement).disabled,
    ).toBe(true);
    expect(
      (getByText("MOTION").closest("button") as HTMLButtonElement).disabled,
    ).toBe(true);
    expect(
      (getByText("Snapshot").closest("button") as HTMLButtonElement).disabled,
    ).toBe(false);
    expect(
      (getByText("Back to wall").closest("button") as HTMLButtonElement)
        .disabled,
    ).toBe(false);
    expect(
      (getByText("Timeline").closest("button") as HTMLButtonElement).disabled,
    ).toBe(false);
  });

  it("displays visual success effects (badge, flash, button state) when snapshot is taken", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async (url: any) => {
      const urlStr = String(url);
      const isSnapshot = urlStr.includes("snapshot");
      const data = isSnapshot
        ? { id: "snap-123", stream_id: "cam-alpha", timestamp: Date.now() }
        : [];
      return new Response(JSON.stringify(data), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    });

    const { getByLabelText, findByText, container } = render(
      wall({
        recordings: {
          "cam-alpha": {
            stream_id: "cam-alpha",
            recording: false,
            motion_armed: false,
          } as any,
        },
      }),
    );

    const snapshotBtn = getByLabelText(
      "Take snapshot of Alpha Entrance Cam",
    ) as HTMLButtonElement;
    expect(snapshotBtn.disabled).toBe(false);
    fireEvent.click(snapshotBtn);

    expect(await findByText("SNAPSHOT CAPTURED")).toBeDefined();
    const tile = container.querySelector(
      '[data-testid="camera-tile-cam-alpha"]',
    );
    expect(tile?.classList.contains("oc-tile--snapshot-active")).toBe(true);
    expect(tile?.querySelector(".oc-tile__snapshot-flash")).not.toBeNull();
    expect(tile?.querySelector(".oc-tile__snapshot-reticle")).not.toBeNull();
    expect(snapshotBtn.classList.contains("is-success")).toBe(true);
  });

  it("allows editing source URL and tags in camera focus view", async () => {
    const fetchSpy = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation(async (url: any, init: any) => {
        const urlStr = String(url);
        if (urlStr.includes("/streams/cam-alpha") && init?.method === "PUT") {
          const body = JSON.parse(init.body);
          return new Response(JSON.stringify({ ...cameras[0], ...body }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          });
        }
        return new Response(JSON.stringify([]), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      });

    const { getByLabelText, getByText, findByText, queryByText } = render(
      wall({
        activeView: "camera_detail",
        selectedCameraId: "cam-alpha",
      }),
    );

    // Initial source is visible
    expect(getByText("rtsp://10.0.0.1:554/live")).toBeDefined();

    // Edit Source
    const editSourceBtn = getByLabelText("Edit source for Alpha Entrance Cam");
    fireEvent.click(editSourceBtn);

    const sourceInput = getByLabelText("Edit source URL") as HTMLInputElement;
    expect(sourceInput.value).toBe("rtsp://10.0.0.1:554/live");

    fireEvent.change(sourceInput, {
      target: { value: "rtsp://10.0.0.99:554/stream" },
    });
    fireEvent.click(getByText("Save"));

    expect(await findByText("rtsp://10.0.0.99:554/stream")).toBeDefined();

    // Edit Tags
    const editTagsBtn = getByLabelText("Edit tags for Alpha Entrance Cam");
    fireEvent.click(editTagsBtn);

    const tagsInput = getByLabelText("Edit tags") as HTMLInputElement;
    expect(tagsInput.value).toBe("entrance");

    fireEvent.change(tagsInput, {
      target: { value: "entrance, perimeter, north" },
    });
    fireEvent.click(getByText("Save"));

    expect(await findByText("perimeter")).toBeDefined();
    expect(await findByText("north")).toBeDefined();

    // Remove single tag via quick removal '×' button
    const removeTagBtn = getByLabelText("Remove tag perimeter");
    fireEvent.click(removeTagBtn);
    expect(queryByText("perimeter")).toBeNull();

    fetchSpy.mockRestore();
  });

  it("renders a compact pulsing dot recording badge with accessible tooltip on tiles", () => {
    const { container } = render(
      wall({
        recordings: {
          "cam-alpha": {
            stream_id: "cam-alpha",
            recording: true,
            mode: "manual",
            motion_armed: false,
          } as any,
        },
      }),
    );

    const recDot = container.querySelector(".oc-badge--rec-dot");
    expect(recDot).not.toBeNull();
    expect(recDot?.getAttribute("title")).toBe("Recording active: MANUAL");
  });

  it("opens AddEditStreamModal when clicking Add Camera on toolbar (UI-VW-01)", () => {
    const { getByTitle, getByRole, getByText } = render(wall());

    const addCameraBtn = getByTitle("Add a new camera stream");
    expect(addCameraBtn).toBeDefined();

    fireEvent.click(addCameraBtn);

    // AddEditStreamModal should now be open
    expect(getByRole("dialog")).toBeDefined();
    expect(getByText("Add Camera")).toBeDefined();
  });

  it("opens AddEditStreamModal when clicking Add Camera in empty wall state (UI-VW-01)", () => {
    const { getByRole, getAllByText } = render(wall({ cameras: [] }));

    const addBtns = getAllByText("Add Camera");
    expect(addBtns.length).toBeGreaterThanOrEqual(1);

    fireEvent.click(addBtns[0]);

    expect(getByRole("dialog")).toBeDefined();
  });

  it("disables recording and snapshot buttons for inactive or no-signal cameras", () => {
    const { getByLabelText } = render(
      wall({
        recordings: {
          "cam-alpha": { stream_id: "cam-alpha", recording: false } as any,
          "cam-gamma": { stream_id: "cam-gamma", recording: false } as any,
        },
      }),
    );

    // cam-gamma has no signal (upstream_active: false)
    const gammaSnapshotBtn = getByLabelText(
      "Take snapshot of Gamma Failing Stream",
    ) as HTMLButtonElement;
    const gammaRecordBtn = getByLabelText(
      "RECORD Gamma Failing Stream",
    ) as HTMLButtonElement;

    expect(gammaSnapshotBtn.disabled).toBe(true);
    expect(gammaSnapshotBtn.title).toBe("Camera has no signal");

    expect(gammaRecordBtn.disabled).toBe(true);
    expect(gammaRecordBtn.title).toBe("Camera has no signal");

    // cam-alpha is live and connected (enabled: true, upstream_active: true)
    const alphaSnapshotBtn = getByLabelText(
      "Take snapshot of Alpha Entrance Cam",
    ) as HTMLButtonElement;
    expect(alphaSnapshotBtn.disabled).toBe(false);
  });
});
