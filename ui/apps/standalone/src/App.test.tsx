// @vitest-environment jsdom
// §12 — Test 8.3: verifies the login screen is mandatory at startup.
// The app must render the LoginGuard / login form before any shell content
// is accessible when no valid session is present.
import { describe, it, expect, afterEach } from "vitest";
import {
  render,
  fireEvent,
  cleanup,
  waitFor,
  act,
} from "@testing-library/react";
import { installFakeBackend, type FakeBackend } from "@cerberus/core/testing";
import App from "./App";

let backend: FakeBackend;

const streams = [
  {
    id: "s1",
    name: "North Gate",
    url: "rtsp://10.0.0.1:554/live",
    protocol: "RTSP" as const,
    enabled: true,
    tags: ["perimeter"],
    credentials: { type: "none" as const },
  },
  {
    id: "s2",
    name: "Loading Bay",
    url: "rtsp://10.0.0.2:554/live",
    protocol: "RTSP" as const,
    enabled: true,
    tags: ["docks"],
    credentials: { type: "none" as const },
  },
];

const restreams = [
  {
    stream_id: "s1",
    slug: "/live/north-gate",
    port: 8554,
    upstream_active: true,
    active_clients: [
      {
        client_id: "p1",
        stream_id: "s1",
        identity: "10.4.2.19 (Control Room Wall)",
        connected_at: new Date().toISOString(),
        bytes_sent: 1024,
        bitrate_kbps: 4096,
      },
    ],
    total_connections: 1,
  },
];

/** Boot the app with a pre-authenticated session so the shell renders directly. */
const bootAuthenticated = async () => {
  backend.setAuthenticated("admin", "admin");
  const utils = render(<App />);
  await waitFor(() =>
    expect(utils.getAllByText("North Gate").length).toBeGreaterThan(0),
  );
  return utils;
};

afterEach(() => {
  cleanup();
  backend?.restore();
  localStorage.clear();
  window.history.pushState({}, "", "/");
});

describe("Standalone Shell & Route Synchronization Suite", () => {
  // §12 — 8.3: Login guard is mandatory — no shell content visible before auth
  it("shows the login screen on startup when no session is stored", async () => {
    backend = installFakeBackend({ streams, restreams });
    // No setAuthenticated() call → unauthenticated state

    const { queryByText, getByLabelText } = render(<App />);

    // Wait for the login form to appear (LoginGuard renders it)
    await waitFor(() =>
      expect(
        queryByText("AUTHENTICATION // OPERATOR CREDENTIALS"),
      ).not.toBeNull(),
    );

    // Shell navigation must NOT be visible before login
    expect(queryByText("Video Wall")).toBeNull();
    expect(queryByText("Streams")).toBeNull();
    expect(queryByText("Restreams")).toBeNull();

    // Login form fields must be present and accessible
    expect(getByLabelText(/Operator Identity/i)).toBeDefined();
    expect(getByLabelText(/Access Credential/i)).toBeDefined();
  });

  // §12 — 8.3 (continued): Wrong credentials keep the user on the login screen
  it("keeps the login screen when wrong credentials are submitted", async () => {
    backend = installFakeBackend({ streams, restreams });

    const { getByLabelText, getByRole, queryByText } = render(<App />);

    await waitFor(() =>
      expect(
        queryByText("AUTHENTICATION // OPERATOR CREDENTIALS"),
      ).not.toBeNull(),
    );

    await act(async () => {
      fireEvent.change(getByLabelText(/Operator Identity/i), {
        target: { value: "admin" },
      });
      fireEvent.change(getByLabelText(/Access Credential/i), {
        target: { value: "wrongpassword" },
      });
      fireEvent.click(getByRole("button", { name: /Authenticate/i }));
    });

    // Error message must appear
    await waitFor(() =>
      expect(queryByText("Invalid username or password.")).not.toBeNull(),
    );

    // Shell still not visible
    expect(queryByText("Video Wall")).toBeNull();
  });

  it("renders the operator shell after successful login", async () => {
    backend = installFakeBackend({ streams, restreams });

    const { getByLabelText, getByRole, getAllByText } = render(<App />);

    await waitFor(() =>
      expect(
        document.querySelector("form") !== null ||
          document.querySelector("[data-testid='login']") !== null ||
          document.body.textContent?.includes("AUTHENTICATION"),
      ).toBeTruthy(),
    );

    await act(async () => {
      fireEvent.change(getByLabelText(/Operator Identity/i), {
        target: { value: "admin" },
      });
      fireEvent.change(getByLabelText(/Access Credential/i), {
        target: { value: "cerberus123" },
      });
      fireEvent.click(getByRole("button", { name: /Authenticate/i }));
    });

    await waitFor(() =>
      expect(getAllByText("North Gate").length).toBeGreaterThan(0),
    );

    expect(getAllByText("CERBERUS").length).toBeGreaterThan(0);
    expect(getAllByText("Video Wall").length).toBeGreaterThan(0);
  });

  it("renders the operator shell with its primary navigation", async () => {
    backend = installFakeBackend({ streams, restreams });
    const { getAllByText } = await bootAuthenticated();

    expect(getAllByText("CERBERUS").length).toBeGreaterThan(0);
    expect(getAllByText("Video Wall").length).toBeGreaterThan(0);
    expect(getAllByText("Streams").length).toBeGreaterThan(0);
    expect(getAllByText("Restreams").length).toBeGreaterThan(0);
    expect(getAllByText("Settings").length).toBeGreaterThan(0);
  });

  it("navigates between views via the sidebar and retitles the frame", async () => {
    backend = installFakeBackend({ streams, restreams });
    const { getByText, getAllByText } = await bootAuthenticated();

    fireEvent.click(getAllByText("Streams")[0]);
    await waitFor(() => expect(getByText("Add camera")).toBeDefined());

    fireEvent.click(getAllByText("Restreams")[0]);
    await waitFor(() => expect(getByText("Connected peers")).toBeDefined());
    expect(getByText("10.4.2.19 (Control Room Wall)")).toBeDefined();

    fireEvent.click(getAllByText("Settings")[0]);
    await waitFor(() => expect(getByText("Playback & Decoding")).toBeDefined());

    fireEvent.click(getAllByText("Video Wall")[0]);
    await waitFor(() =>
      expect(getAllByText("North Gate").length).toBeGreaterThan(0),
    );
  });

  it("hydrates the focused camera when opening a deep link directly", async () => {
    backend = installFakeBackend({ streams, restreams });
    backend.setAuthenticated("admin", "admin");
    window.history.pushState({}, "", "/cameras/s1");

    const { getByText, getAllByText } = render(<App />);

    await waitFor(() => expect(getByText("Back to wall")).toBeDefined());
    expect(getAllByText("North Gate").length).toBeGreaterThan(0);
    expect(getByText("Camera Focus")).toBeDefined();
  });

  it("preserves full roster and tiles when the performance profile changes to embedded", async () => {
    backend = installFakeBackend({ streams, restreams });
    const { getByText, getAllByText, container } = await bootAuthenticated();

    expect(container.querySelectorAll(".oc-tile").length).toBe(2);

    await act(async () => {
      fireEvent.click(getAllByText("Settings")[0]);
    });

    await waitFor(() => expect(getByText("Playback & Decoding")).toBeDefined());

    await act(async () => {
      fireEvent.click(getByText("Embedded"));
    });

    await act(async () => {
      fireEvent.click(getAllByText("Video Wall")[0]);
    });

    // Embedded mode preserves all cameras and does not truncate the roster
    await waitFor(() =>
      expect(container.querySelectorAll(".oc-tile").length).toBe(2),
    );
  });

  it("reports a dead backend rather than showing an empty wall", async () => {
    // Pre-authenticate so the shell renders and the VideoWall tries to load streams
    backend = installFakeBackend();
    backend.setAuthenticated("admin", "admin");

    // Now kill fetch entirely so data requests fail
    globalThis.fetch = (() =>
      Promise.reject(new Error("down"))) as typeof fetch;

    const { getByRole } = render(<App />);
    await waitFor(() => expect(getByRole("alert")).toBeDefined(), {
      timeout: 5000,
    });
  });

  it("toggles mobile drawer navigation via hamburger button and closes on scrim click (UI-GEN-04)", async () => {
    backend = installFakeBackend({ streams, restreams });
    const { getByLabelText, container } = await bootAuthenticated();

    const menuBtn = getByLabelText("Open navigation menu");
    expect(menuBtn).toBeDefined();

    const sidebar = container.querySelector(".oc-sidebar");
    expect(sidebar?.classList.contains("is-open")).toBe(false);

    // Click hamburger button to open drawer
    await act(async () => {
      fireEvent.click(menuBtn);
    });

    expect(sidebar?.classList.contains("is-open")).toBe(true);
    const scrim = container.querySelector(".oc-sidebar-scrim");
    expect(scrim).not.toBeNull();

    // Click scrim to close drawer
    await act(async () => {
      fireEvent.click(scrim!);
    });

    expect(sidebar?.classList.contains("is-open")).toBe(false);
    expect(container.querySelector(".oc-sidebar-scrim")).toBeNull();
  });
});
