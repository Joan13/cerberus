import type { StreamConfig, RestreamStatus } from "../types/stream";
import type { Clip } from "../api/client";

/**
 * In-memory stand-in for cerberus-server. The UI is now driven entirely by the
 * API, so component tests need a server to talk to; this one keeps real state
 * so a delete stays deleted and an add shows up on the next read.
 */
export interface FakeBackend {
  streams: StreamConfig[];
  restreams: RestreamStatus[];
  ingest: unknown[];
  clips: Clip[];
  restore: () => void;
  calls: string[];
  /** Pre-authenticate a session so the shell renders without going through the login form. */
  setAuthenticated: (username?: string, role?: string) => void;
}

/** Encode a fake (unsigned) JWT that AuthContext can decode. */
function fakeJwt(payload: Record<string, unknown>): string {
  const encode = (obj: unknown) =>
    btoa(JSON.stringify(obj))
      .replace(/=/g, "")
      .replace(/\+/g, "-")
      .replace(/\//g, "_");
  return `${encode({ alg: "HS256", typ: "JWT" })}.${encode(payload)}.fake-sig`;
}

// Default test credentials accepted by the fake backend
const FAKE_USERS: Record<string, { password: string; role: string }> = {
  admin: { password: "cerberus123", role: "admin" },
  operator: { password: "op123", role: "operator" },
};

export function installFakeBackend(
  seed: {
    streams?: StreamConfig[];
    restreams?: RestreamStatus[];
    ingest?: unknown[];
    clips?: Clip[];
  } = {},
): FakeBackend {
  let activeToken: string | null = null;
  let activeUser: { username: string; role: string } | null = null;

  const state: FakeBackend = {
    streams: seed.streams ? JSON.parse(JSON.stringify(seed.streams)) : [],
    restreams: seed.restreams ? JSON.parse(JSON.stringify(seed.restreams)) : [],
    ingest: seed.ingest ?? [],
    clips: seed.clips ? JSON.parse(JSON.stringify(seed.clips)) : [],
    calls: [],
    restore: () => {
      globalThis.fetch = original;
    },
    setAuthenticated: (username = "admin", role = "admin") => {
      activeUser = { username, role };
      activeToken = fakeJwt({
        sub: username,
        role,
        exp: Math.floor(Date.now() / 1000) + 3600,
      });
      // Mirror into localStorage so AuthContext picks it up on mount
      if (typeof window !== "undefined") {
        localStorage.setItem("cerberus_auth_token", activeToken);
        localStorage.setItem(
          "cerberus_auth_user",
          JSON.stringify({ username, role }),
        );
      }
    },
  };

  const original = globalThis.fetch;

  const json = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    });

  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === "string" ? input : input.toString();
    const method = (init?.method ?? "GET").toUpperCase();
    const path = url.replace(/^.*\/api\/v1/, "").split("?")[0];
    state.calls.push(`${method} ${path}`);

    // ── Auth endpoints ──────────────────────────────────────────────────────
    if (path === "/auth/login" && method === "POST") {
      const body = JSON.parse(String(init?.body ?? "{}")) as {
        username?: string;
        password?: string;
      };
      const candidate = FAKE_USERS[body.username ?? ""];
      if (candidate && candidate.password === body.password) {
        activeUser = { username: body.username!, role: candidate.role };
        activeToken = fakeJwt({
          sub: body.username,
          role: candidate.role,
          exp: Math.floor(Date.now() / 1000) + 3600,
        });
        return json({ token: activeToken });
      }
      return json({ error: "Invalid username or password." }, 401);
    }

    if (path === "/auth/logout" && method === "POST") {
      activeToken = null;
      activeUser = null;
      return new Response(null, { status: 204 });
    }

    if (path === "/auth/me") {
      if (activeToken && activeUser) {
        return json({ username: activeUser.username, role: activeUser.role });
      }
      return json({ error: "unauthorized" }, 401);
    }

    // ── Data endpoints ──────────────────────────────────────────────────────
    if (path === "/streams" && method === "GET") return json(state.streams);
    if (path === "/streams" && method === "POST") {
      const cfg = JSON.parse(String(init?.body ?? "{}"));
      const created = { ...cfg, id: `gen-${state.streams.length + 1}` };
      state.streams.push(created);
      return json(created, 201);
    }
    if (path === "/restreams" && method === "GET") return json(state.restreams);
    if (path === "/recordings" && method === "GET") return json([]);
    if (path === "/snapshots" && method === "GET") return json([]);
    if (path === "/ingest" && method === "GET") return json(state.ingest);
    if (path === "/clips" && method === "GET") return json(state.clips);
    if (path === "/timeline" && method === "GET") return json([]);

    if (path === "/clips/batch/download" && method === "POST") {
      return new Response(new Blob(["fake-zip-data"]), {
        status: 200,
        headers: { "Content-Type": "application/zip" },
      });
    }

    if (path === "/clips/batch/protect" && method === "POST") {
      const body = JSON.parse(String(init?.body ?? "{}"));
      const ids: string[] = body.clip_ids ?? [];
      const protect: boolean = body.protected ?? false;
      let count = 0;
      state.clips = state.clips.map((c) => {
        if (ids.includes(c.id)) {
          count++;
          return { ...c, protected: protect };
        }
        return c;
      });
      return json({ success: true, updated: count });
    }

    if (path === "/clips/batch/delete" && method === "POST") {
      const body = JSON.parse(String(init?.body ?? "{}"));
      const ids: string[] = body.clip_ids ?? [];
      let deleted = 0;
      let skipped = 0;
      state.clips = state.clips.filter((c) => {
        if (ids.includes(c.id)) {
          if (c.protected) {
            skipped++;
            return true;
          }
          deleted++;
          return false;
        }
        return true;
      });
      return json({ success: true, deleted, skipped_protected: skipped });
    }

    const snapshotMatch = path.match(/^\/clips\/([^/]+)\/snapshot$/);
    if (snapshotMatch && method === "GET") {
      return new Response("fake-snapshot-binary", {
        status: 200,
        headers: { "Content-Type": "image/png" },
      });
    }

    const clipMatch = path.match(/^\/clips\/([^/]+)$/);
    if (clipMatch) {
      const id = clipMatch[1];
      if (method === "GET") {
        const found = state.clips.find((c) => c.id === id);
        return found ? json(found) : new Response("not found", { status: 404 });
      }
      if (method === "PATCH" || method === "PUT") {
        const updates = JSON.parse(String(init?.body ?? "{}"));
        const idx = state.clips.findIndex((c) => c.id === id);
        if (idx >= 0) {
          state.clips[idx] = { ...state.clips[idx], ...updates };
          return json(state.clips[idx]);
        }
        return new Response("not found", { status: 404 });
      }
      if (method === "DELETE") {
        state.clips = state.clips.filter((c) => c.id !== id);
        return json({ status: "deleted" });
      }
    }

    const item = path.match(/^\/streams\/([^/]+)$/);
    if (item) {
      const id = item[1];
      if (method === "DELETE") {
        state.streams = state.streams.filter((s) => s.id !== id);
        state.restreams = state.restreams.filter((r) => r.stream_id !== id);
        return new Response(null, { status: 204 });
      }
      if (method === "PUT") {
        const cfg = JSON.parse(String(init?.body ?? "{}"));
        state.streams = state.streams.map((s) =>
          s.id === id ? { ...s, ...cfg, id } : s,
        );
        return json(state.streams.find((s) => s.id === id));
      }
      if (method === "GET") return json(state.streams.find((s) => s.id === id));
    }

    const toggle = path.match(/^\/streams\/([^/]+)\/toggle$/);
    if (toggle && method === "POST") {
      const id = toggle[1];
      state.streams = state.streams.map((s) =>
        s.id === id ? { ...s, enabled: !s.enabled } : s,
      );
      return json(state.streams.find((s) => s.id === id));
    }

    const snapshot = path.match(/^\/streams\/([^/]+)\/snapshot$/);
    if (snapshot) {
      if (method === "POST")
        return json(
          {
            stream_id: snapshot[1],
            name: "snap",
            format: "jpeg",
            bytes: 1024,
            taken_at: new Date().toISOString(),
          },
          201,
        );
      return new Response("", {
        status: 200,
        headers: { "Content-Type": "image/jpeg" },
      });
    }

    const recording = path.match(/^\/streams\/([^/]+)\/recording$/);
    if (recording) return json({ stream_id: recording[1], recording: false });

    if (path === "/export" && method === "POST") {
      const now = new Date();
      return json(
        {
          id: "exp-mock-123",
          stream_id: "cam-1",
          start_time: now.toISOString(),
          end_time: new Date(now.getTime() + 60000).toISOString(),
          duration_seconds: 60,
          format: "mp4",
          mode: "copy",
          status: "processing",
          progress: 45,
          download_url: "/api/v1/export/exp-mock-123/download",
          created_at: now.toISOString(),
        },
        202,
      );
    }

    const exportJob = path.match(/^\/export\/([^/]+)$/);
    if (exportJob && method === "GET") {
      const now = new Date();
      return json({
        id: exportJob[1],
        stream_id: "cam-1",
        start_time: now.toISOString(),
        end_time: new Date(now.getTime() + 60000).toISOString(),
        duration_seconds: 60,
        format: "mp4",
        mode: "copy",
        status: "completed",
        progress: 100,
        size_bytes: 5242880,
        download_url: `/api/v1/export/${exportJob[1]}/download`,
        created_at: now.toISOString(),
        completed_at: now.toISOString(),
      });
    }

    // ── Schedules endpoints ──────────────────────────────────────────────
    if (path === "/schedules" && method === "GET") {
      return json([]);
    }
    if (path === "/schedules" && method === "POST") {
      const body = JSON.parse(String(init?.body ?? "{}"));
      return json({ id: body.id || `sched-${Date.now()}`, ...body }, 201);
    }
    const scheduleItem = path.match(/^\/schedules\/([^/]+)$/);
    if (scheduleItem) {
      if (method === "PUT") {
        const body = JSON.parse(String(init?.body ?? "{}"));
        return json({ id: scheduleItem[1], ...body });
      }
      if (method === "DELETE") {
        return new Response(null, { status: 204 });
      }
    }

    // ── Storage stats & purge ──────────────────────────────────────────
    if (path === "/storage/stats" && method === "GET") {
      return json({
        total_bytes: 104857600,
        total_clips: state.clips.length,
        disk_total_bytes: 107374182400,
        disk_used_bytes: 21474836480,
        disk_available_bytes: 85899345920,
        write_bytes_per_day: 10485760,
        days_remaining: 81.9,
        threshold_alert: false,
        retention_active: true,
        retention_days: 7,
      });
    }

    if (path === "/storage/purge" && method === "POST") {
      const initialCount = state.clips.length;
      state.clips = state.clips.filter((c) => c.protected);
      const deleted = initialCount - state.clips.length;
      return json({
        deleted_clips: deleted,
        bytes_freed: deleted * 1048576,
        retention_summary: {
          files_removed: deleted,
          bytes_freed: deleted * 1048576,
        },
      });
    }

    return new Response("not found", { status: 404 });
  }) as typeof fetch;

  return state;
}
