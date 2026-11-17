// @vitest-environment jsdom
import { describe, it, expect, beforeEach, afterEach } from "vitest";
import {
  render,
  screen,
  fireEvent,
  waitFor,
  cleanup,
} from "@testing-library/react";
import { installFakeBackend, type FakeBackend } from "@cerberus/core/testing";
import { SettingsScreen } from "./SettingsScreen";
import type { CerberusData } from "@cerberus/core";

let backend: FakeBackend;

const mockData: CerberusData = {
  online: true,
  error: null,
  streams: [
    {
      id: "s1",
      name: "Gate Cam",
      url: "rtsp://10.0.0.1/live",
      protocol: "RTSP",
      enabled: true,
      tags: [],
      credentials: { type: "none" },
    },
  ],
  ingest: {
    s1: {
      stream_id: "s1",
      name: "Gate Cam",
      state: "connected",
      packets: 100,
      keyframes: 10,
      has_frame: true,
      motion_armed: false,
      motion_active: false,
    },
  },
  recordings: {},
  clips: [
    {
      id: "clip-1",
      stream_id: "s1",
      name: "Unprotected",
      type: "manual",
      start_time: "2026-09-19T01:00:00Z",
      end_time: "2026-09-19T01:05:00Z",
      duration: 300,
      duration_seconds: 300,
      size_bytes: 10485760,
      file_path: "/tmp/clip1.mp4",
      download_url: "/api/v1/clips/clip-1/download",
      protected: false,
    },
    {
      id: "clip-2",
      stream_id: "s1",
      name: "Protected",
      type: "manual",
      start_time: "2026-09-19T02:00:00Z",
      end_time: "2026-09-19T02:05:00Z",
      duration: 300,
      duration_seconds: 300,
      size_bytes: 10485760,
      file_path: "/tmp/clip2.mp4",
      download_url: "/api/v1/clips/clip-2/download",
      protected: true,
    },
  ],
  restreams: {},
  loading: false,
  snapshotEpoch: 1,
  isVisible: true,
  refresh: async () => {},
  addStream: async () => {},
  editStream: async () => {},
  removeStream: async () => {},
  toggleStream: async () => {},
  setRecording: async () => {},
  takeSnapshot: async () => {},
  disconnectPeer: async () => {},
};

describe("SettingsScreen Storage & Purge", () => {
  beforeEach(() => {
    backend = installFakeBackend({
      streams: mockData.streams,
      clips: mockData.clips,
    });
    backend.setAuthenticated();
  });

  afterEach(() => {
    cleanup();
    backend.restore();
  });

  it("renders global storage statistics and retention status", async () => {
    render(
      <SettingsScreen
        performanceProfile="wall"
        onPerformanceProfileChange={() => {}}
        isLight={false}
        onToggleTheme={() => {}}
        data={mockData}
      />,
    );

    expect(screen.getByText(/Storage & Retention/i)).toBeDefined();
    expect(screen.getByText(/7-day retention active/i)).toBeDefined();

    await waitFor(() => {
      expect(screen.getByText("Total recorded volume")).toBeDefined();
      expect(screen.getByText("Disk capacity")).toBeDefined();
      expect(screen.getByText("Indexed clips")).toBeDefined();
    });
  });

  it("requires double confirmation with 'PURGE' before executing storage purge", async () => {
    render(
      <SettingsScreen
        performanceProfile="wall"
        onPerformanceProfileChange={() => {}}
        isLight={false}
        onToggleTheme={() => {}}
        data={mockData}
      />,
    );

    const purgeBtn = screen.getByRole("button", { name: /purge storage/i });
    fireEvent.click(purgeBtn);

    // Modal is shown
    expect(
      screen.getByRole("heading", { name: "Purge Unprotected Storage" }),
    ).toBeDefined();

    const confirmBtn = screen.getByRole("button", { name: "Confirm Purge" });
    expect(confirmBtn.hasAttribute("disabled")).toBe(true);

    const input = screen.getByPlaceholderText("PURGE");
    fireEvent.change(input, { target: { value: "NOT_PURGE" } });
    expect(confirmBtn.hasAttribute("disabled")).toBe(true);

    fireEvent.change(input, { target: { value: "PURGE" } });
    expect(confirmBtn.hasAttribute("disabled")).toBe(false);

    fireEvent.click(confirmBtn);

    await waitFor(() => {
      expect(screen.getByText(/Purge complete/i)).toBeDefined();
    });
  });
});
