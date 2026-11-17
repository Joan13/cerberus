// @vitest-environment jsdom
import { describe, it, expect, afterEach } from "vitest";
import { render, cleanup, waitFor, fireEvent } from "@testing-library/react";
import { StreamManager } from "./components/StreamManager";
import { ActiveClientsViewer } from "./components/ActiveClientsViewer";
import { installFakeBackend, type FakeBackend } from "./testing/fakeBackend";

let backend: FakeBackend;

afterEach(() => {
  cleanup();
  backend?.restore();
});

const seed = [
  {
    id: "s1",
    name: "Main Entrance Camera",
    url: "rtsp://10.0.0.1:554/live",
    protocol: "RTSP" as const,
    enabled: true,
    tags: ["entrance"],
    credentials: {
      type: "basic" as const,
      username: "admin",
      password: "******",
    },
  },
];

describe("StreamManager", () => {
  it("lists the cameras the server actually holds", async () => {
    backend = installFakeBackend({ streams: seed });
    const { getByText } = render(<StreamManager />);

    await waitFor(() =>
      expect(getByText("Main Entrance Camera")).toBeDefined(),
    );
    expect(getByText("Add camera")).toBeDefined();
  });

  it("deletes through the API so the row does not come back on reload", async () => {
    backend = installFakeBackend({ streams: seed });
    const { getByText, getByLabelText, queryByText } = render(
      <StreamManager />,
    );

    await waitFor(() =>
      expect(getByText("Main Entrance Camera")).toBeDefined(),
    );

    fireEvent.click(getByLabelText("Delete Main Entrance Camera"));
    fireEvent.click(getByText("Delete camera"));

    await waitFor(() => expect(queryByText("Main Entrance Camera")).toBeNull());
    expect(backend.calls).toContain("DELETE /streams/s1");
    // The list is re-read from the server, so the deletion is real, not local.
    expect(backend.streams).toHaveLength(0);
  });

  it("surfaces a dead backend instead of rendering an empty wall silently", async () => {
    backend = installFakeBackend();
    globalThis.fetch = (() =>
      Promise.reject(new Error("boom"))) as typeof fetch;

    const { getByRole } = render(<StreamManager />);
    await waitFor(() => expect(getByRole("alert")).toBeDefined());
  });

  it("renders table with Link column containing only Copy Link button and no raw url string", async () => {
    backend = installFakeBackend({
      streams: seed,
      restreams: [
        {
          stream_id: "s1",
          port: 8080,
          slug: "/api/v1/streams/s1/live.mjpeg",
          upstream_active: true,
          active_clients: [],
        },
      ],
    });

    const { getByText, queryByText } = render(<StreamManager />);
    await waitFor(() =>
      expect(getByText("Main Entrance Camera")).toBeDefined(),
    );

    // Switch to table view
    fireEvent.click(getByText("Table"));

    // Check header is "Link"
    expect(getByText("Link")).toBeDefined();

    // Check "Copy Link" button is rendered
    expect(getByText("Copy Link")).toBeDefined();

    // Check that the raw restream URL text is NOT displayed
    expect(queryByText(/live\.mjpeg/)).toBeNull();
  });
});

describe("ActiveClientsViewer", () => {
  it("keeps endpoints table visible even when downstream peers are connected", async () => {
    backend = installFakeBackend({
      streams: seed,
      restreams: [
        {
          stream_id: "s1",
          port: 8080,
          slug: "/api/v1/streams/s1/live.mjpeg",
          upstream_active: true,
          active_clients: [
            {
              client_id: "c1",
              identity: "192.168.1.50:45000",
              remote_addr: "192.168.1.50",
              connected_at: new Date().toISOString(),
              connected_since: "5s",
              bytes_sent: 1048576,
              bitrate_kbps: 1500,
            } as any,
          ],
        },
      ],
    });

    const { getByText } = render(<ActiveClientsViewer />);
    await waitFor(() => {
      // Both the endpoints table and the connected peers section are visible!
      expect(getByText("Total connections")).toBeDefined();
      expect(getByText("Connected Peers")).toBeDefined();
      expect(getByText("192.168.1.50:45000")).toBeDefined();
    });
  });
});
