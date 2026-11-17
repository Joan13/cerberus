# CERBERUS Video Wall & Restreaming Platform

CERBERUS is a high-performance video wall capability built to pull RTSP, RTSPS, MJPEG, WebRTC, HLS, and QUIC streams from camera devices, consolidate them onto a single interactive video wall UI, and restream them downstream.

## Tech Stack

- **Backend**: Go 1.26+ (`cerberus/cmd/cerberus-server`, `cerberus/internal/stream`, `cerberus/internal/ingest`, `cerberus/internal/api`, `cerberus/internal/onvif`, `cerberus/internal/restream`, `cerberus/internal/record`)
- **Frontend**: React 19 + TypeScript + Vite (`ui/packages/core`, `ui/apps/standalone`)

## Protocol Coverage

| Protocol | Transport | Supported Codecs | Status | Implementation Details |
| :--- | :--- | :--- | :--- | :--- |
| **RTSP** | TCP / UDP | H.264, H.265 | **Implemented** | `internal/stream/rtsp` (backed by `gortsplib/v4` with OPTIONS keepalive) & transparent server-side transcoding gateway to live multipart MJPEG and instant cached snapshots for native browser video wall playback (PR-06) |
| **RTSPS** | TLS over TCP | H.264, H.265 | **Implemented** | `internal/stream/rtsp` (TLS encryption, keepalive) |
| **MJPEG** | HTTP (`multipart/x-mixed-replace`) | JPEG | **Implemented** | `internal/stream/mjpeg` (boundary parser & SOI/EOI fallback) |
| **WebRTC (WHIP/WHEP)** | DTLS-SRTP | H.264, VP8 | *Planned* | Outbound restream & low-latency ingress |
| **HLS / LL-HLS** | HTTP / HTTPS | H.264, H.265 | *Planned* | Ingress fallback & web playback |
| **Media over QUIC (MoQ)** | QUIC | H.264, H.265 | *Planned* | Modern low-latency transport |

## Outbound Restreamer & Fan-out Proxy

CERBERUS acts as a 1-to-N jumpbox proxy that ingests camera streams over private/VPN networks once and broadcasts them to multiple downstream clients without duplicating upstream camera bandwidth.

### Key Capabilities

- **1-to-N Fanout Broadcasting**: Ingests 1 upstream feed and fans out packets to $N$ connected clients.
- **RTSP Browser Gateway & Transcoding (PR-06)**: Converts RTSP (H.264/H.265) feeds on the fly into browser-compatible multipart MJPEG and extracts instantaneous snapshots with TTL caching, enabling live playback in the browser Video Wall without third-party plugins.
- **Real-Time Latency Telemetry (RS-05, RS-06)**: Built-in latency tracking (`-measures` CLI flag) measuring ingress-to-fanout (p50 ~25µs) and HTTP wire egress delivery (avg ~140–190µs) directly in the console.
- **Downstream Security & Jumpbox Privacy**: Upstream camera credentials are never leaked to downstream clients. Clients authenticate using Cerberus tokens.
- **Port & Path Conflict Detection**: Ensures slug paths (e.g. `/live/entrance-cam`) and RTSP/HTTP ports do not collide across active restreams.
- **Active Peer Monitoring & Kick API**: Administrators can inspect connected peers, connection duration, data transferred, bitrate, and forcefully disconnect peers via API or UI.
- **Upstream Failure Signaling**: Emits failure events when the source camera feed drops or fails.

### Restream API Endpoints

| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` | `/api/v1/restreams` | List all active restream endpoints, active clients, and connection metrics |
| `GET` | `/api/v1/restreams/:id` | Get restream status and connected client sessions for a stream |
| `GET` | `/api/v1/restreams/:id/clients` | List active downstream peers connected to a restream |
| `DELETE` | `/api/v1/restreams/:id/clients/:client_id` | Forcefully disconnect a specific downstream client peer (Admin Kick) |
| `POST` | `/api/v1/restreams/validate-conflict` | Validate custom slug path and port availability before saving |

## Camera Management & Ingest API

CERBERUS provides a RESTful HTTP API under `/api/v1` for configuring camera streams, monitoring ingest connection state, and discovering ONVIF network devices.

| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` | `/api/v1/streams` | List all configured camera streams (supports `?tag=` and `?enabled=` filters) |
| `POST` | `/api/v1/streams` | Add a new camera stream definition |
| `GET` | `/api/v1/streams/:id` | Get single camera stream configuration details |
| `PUT` | `/api/v1/streams/:id` | Update camera stream configuration (preserves stream ID & history) |
| `DELETE` | `/api/v1/streams/:id?purge_storage=true\|false` | Remove camera stream definition with optional media storage purge |
| `POST` | `/api/v1/streams/:id/toggle` | Enable or disable stream without deleting configuration |
| `GET` | `/api/v1/ingest` | Real-time ingest worker status (`state`, `packets`, `keyframes`, `has_frame`, `motion_armed`, `motion_active`) |
| `POST` | `/api/v1/streams/import` | Bulk import stream definitions (JSON, YAML, or CSV) |
| `GET` | `/api/v1/streams/export?format=json\|yaml\|csv` | Export all camera configurations in JSON, YAML, or CSV format |
| `GET` | `/api/v1/onvif/discover` | Perform WS-Discovery multicast scan to discover ONVIF compliant network cameras |

## Recording Engine, Motion Detection & Catalog

CERBERUS includes a zero-transcode stream-copy recording engine (`cerberus/internal/record/engine`), real-time motion analyzer (`cerberus/internal/record/motion`), catalog indexer (`cerberus/internal/record/catalog`), retention manager (`cerberus/internal/record/storage`), and automated schedule evaluator (`cerberus/internal/record/schedule`).

### Key Capabilities & Recording Modes

- **Stream-Copy Raw Bitstreams**: Frames are written directly to disk without transcoding (`.h264`, `.h265`, `.mjpeg`), preserving low CPU overhead and native demuxing in VLC/ffmpeg.
- **Server-Side Motion Detection Engine**: Real-time differential motion analysis running independently of viewer connections. Supports live parameter tuning (threshold, min area, hold/decay/cooldown) without restart, multi-zone exclusion masks, persistent event logging (`MemoryEventStore`), and Pub/Sub notification broadcaster.
- **Recording Modes/Types**:
  - `manual`: Triggered on-demand with pre-roll lookback (from ring buffer) and post-roll delay.
  - `continuous`: Infinite recording with keyframe-aligned segment rollover.
  - `scheduled`: Automated window-based recording driven by per-stream schedules (`HH:MM` start/end and day-of-week filters).
  - `motion`: Real-time frame delta detection; arms motion watches that automatically trigger clips on motion events.
- **Catalog Indexing**: `CatalogIndexer` automatically registers completed media files into searchable `Clip` catalog entries (`manual`, `continuous`, `scheduled`, `snapshot`).
- **Retention Management**: `RetentionWorker` periodically purges old clips by age limit or storage quota while protecting active recording files.

### Recording, Catalog & Export API Endpoints

| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` | `/api/v1/recordings` | List current recording status across all streams (`mode`, `motion_armed`, `motion_active`) |
| `GET` | `/api/v1/streams/:id/recording` | Get recording status for a specific stream |
| `POST` | `/api/v1/streams/:id/recording` | Start or stop a recording session (`mode`: `manual`, `continuous`, `scheduled`, `motion`; `action`: `start`, `stop`) |
| `GET` | `/api/v1/clips` | List indexed recording clips (supports `?stream_id=`, `?type=`, `?protected=`, `?search=`, and date range filters) |
| `GET` | `/api/v1/clips/:id` | Get clip metadata or direct media stream (`/stream` or `/download`) |
| `PATCH` | `/api/v1/clips/:id` | Update clip metadata (`name`, `protected`, `notes`, `tags`) |
| `DELETE` | `/api/v1/clips/:id` | Delete recorded clip file and purge catalog entry (403 Forbidden if clip is protected) |
| `GET` | `/api/v1/clips/:id/snapshot` | Extract instant high-res still frame at offset $T$ (`?offset=...&format=png\|jpeg&download=1`) |
| `POST` | `/api/v1/clips/batch/download` | Stream multi-clip ZIP archive with `manifest.json` and cryptographic SHA-256 checksums |
| `POST` | `/api/v1/clips/batch/protect` | Batch lock/unlock clips against retention purging (`{"clip_ids": [...], "protected": true\|false}`) |
| `POST` | `/api/v1/clips/batch/delete` | Batch delete multiple clips (`{"clip_ids": [...]}` - protected clips are safely preserved) |
| `POST` | `/api/v1/export` | Create video trimming & export job (`format`, `mode`: `copy`\|`reencode`, `codec`, `quality`, `burn_overlay`) |
| `GET` | `/api/v1/export` | List all export jobs for a camera stream |
| `GET` | `/api/v1/export/:id` | Poll export job status, duration, and progress (0–100%) |
| `GET` | `/api/v1/export/:id/download` | Download completed exported video file |
| `POST` | `/api/v1/streams/:id/snapshot` | Capture instant single-frame JPEG snapshot from live ingest |
| `GET` | `/api/v1/snapshots` | List indexed snapshot records |
| `GET` | `/api/v1/schedules` | List active recording schedules |
| `POST` | `/api/v1/schedules` | Create or update a camera recording schedule |
| `DELETE` | `/api/v1/schedules/:id` | Delete a recording schedule |

### Motion Detection API Endpoints

| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` | `/api/v1/motion/settings/:id` | Get real-time motion detection parameters and exclusion zones for a camera |
| `PUT` | `/api/v1/motion/settings/:id` | Update motion sensitivity (threshold, min area, duration, cooldown) and exclusion zones live |
| `GET` | `/api/v1/motion/events` | Query persisted motion event history with time-range and stream filters |
| `GET` | `/api/v1/motion/notifications` | Subscribe to real-time motion notification stream (by stream ID or tag) |

## Configuration Schema

Camera stream configurations follow a strict schema for validation during single updates and bulk imports/exports.

### Schema Specification

```json
{
  "id": "550e8400-e29b-41d4-a716-446655440000",
  "name": "Main Entrance Camera",
  "url": "rtsp://192.168.1.100:554/h264Preview_01_main",
  "protocol": "RTSP",
  "enabled": true,
  "tags": ["entrance", "exterior", "building-a"],
  "credentials": {
    "type": "basic",
    "username": "admin",
    "password": "secretpassword"
  },
  "restream": {
    "enabled": true,
    "slug": "/live/main-entrance",
    "port": 8554,
    "require_auth": true,
    "token": "client-auth-token-123"
  }
}
```

### Supported Formats & Fields

- **JSON**: An array of `StreamConfig` objects.
- **YAML**: A YAML list of mappings matching the specification fields.
- **CSV**: Header row `name,url,protocol,enabled,tags`.
- **Field Definitions**:
  - `id` *(string, optional)*: Universally unique ID (UUIDv4). Auto-generated if omitted on creation.
  - `name` *(string, required)*: Display name for the camera feed.
  - `url` *(string, required)*: Camera stream source URI (`rtsp://`, `rtsps://`, `http://`).
  - `protocol` *(string, required)*: Stream protocol (`RTSP`, `RTSPS`, or `MJPEG`).
  - `enabled` *(boolean, default true)*: Enable/disable status without removing device configuration.
  - `tags` *(array of strings)*: Categorization tags used for UI filtering and layout grouping.
  - `credentials` *(object, optional)*: Authentication details (`type`: `none`, `basic`, `digest`, `bearer`, or `in_url`).
  - `restream` *(object, optional)*: Outbound fanout settings (`enabled`, `slug`, `port`, `require_auth`, `token`).

## Security, Authentication & Storage Model

CERBERUS is designed as a standalone, self-contained video surveillance appliance. It requires **no external database** (no PostgreSQL, MySQL, or Redis), keeping overhead minimal while maintaining strict security standards.

### Authentication & Role-Based Access Control (RBAC)

User identities, role privileges, and authentication tokens are managed by the pure-Go auth manager (`internal/security/auth`):

- **Zero External Dependencies**: Built entirely with Go standard library crypto primitives (`crypto/hmac`, `crypto/sha256`, `crypto/rand`).
- **Session Tokens**: Issues standard HMAC-SHA256 signed JWT tokens (8-hour default TTL) verified on protected endpoints via HTTP `Authorization: Bearer <token>` headers.
- **Role Hierarchy**:
  - `admin`: Full unrestricted access (camera configuration, imports/exports, batch deletion, peer kicking).
  - `operator`: Operations access (video wall, timeline, PTZ, manual recording triggers, restreams).
  - `viewer`: Read-only access (live stream monitoring and video wall).

### Default Credentials & Test Accounts

| Role | Username | Default Password | Environment Variable Override | Scope |
| :--- | :--- | :--- | :--- | :--- |
| **Admin** | `admin` | `cerberus123` | `CERBERUS_ADMIN_PASSWORD` | Full system control |
| **Operator** | `operator` | `operator123` | — | Monitoring & camera control |
| **Viewer** | `viewer` | `viewer123` | — | Read-only stream playback |

> [!NOTE]
> In production, configure `CERBERUS_ADMIN_PASSWORD` and `CERBERUS_SIGNING_KEY` as environment variables. If `CERBERUS_SIGNING_KEY` is omitted, an ephemeral 256-bit cryptographic key is generated on boot.

### Where and How Data is Stored

| Data Category | Storage Mechanism | Security / Encryption |
| :--- | :--- | :--- |
| **User Accounts** | In-memory `Manager.users` map | Passwords are never stored in plain text; only SHA-256 hashes are retained and evaluated with constant-time HMAC comparison (`hmac.Equal`). |
| **Camera Configurations** | Local file: `cameras.yaml` | Camera passwords chiffrés with **AES-256-GCM** (prefixed with `enc:v1:`). Master key derived from `CERBERUS_SECRET_KEY`. |
| **Video Clips & Stills** | Local disk directory (`/tmp/cerberus-recordings` or configured path) | Lossless MP4/MKV video files indexed dynamically by the in-memory catalog worker. |
| **Audit Logs** | Local file: `audit.jsonl` | Append-only JSONL log recording login attempts, failed logins, stream modifications, and clip deletions. |

### Environment Variables

| Variable | Default | Purpose |
| :--- | :--- | :--- |
| `CERBERUS_ADMIN_PASSWORD` | `cerberus123` | Sets the bootstrap administrator password |
| `CERBERUS_SIGNING_KEY` | Auto-generated ephemeral 256-bit key | HMAC-SHA256 signing secret for JWT tokens |
| `CERBERUS_SECRET_KEY` | Default deterministic key | AES-256-GCM encryption key for camera passwords in `cameras.yaml` |
| `CERBERUS_ALLOW_LOOPBACK` | `false` | When `true`, permits SSRF validator to accept `127.0.0.1` / loopback for local development |

### Frontend Login & Obsidian Core Experience

The standalone web interface (`ui/apps/standalone`) is secured by `LoginGuard.tsx`:

- **Design System Alignment**: Built on the **Obsidian Core** surveillance aesthetic: dark void (`--oc-void`), surveillance grid overlay (`--oc-grid-overlay`), live UTC clock, `CerberusMark` emblem, and monospace technical labels.
- **Automatic Bearer Token Injection**: The `@cerberus/core` API client automatically extracts the authenticated token and injects `Authorization: Bearer <token>` on all REST calls.
- **Development vs. Production Behavior**:
  - **Development Mode (`npm run dev`)**: Displays 1-click **DEMO ENVIRONMENT PROFILES** buttons (`ADMIN`, `OPERATOR`, `VIEWER`) below the form to expedite switching between test roles.
  - **Production Mode (`npm run build`)**: The demo profile block is **strictly excluded** (`import.meta.env.DEV` check tree-shaken by Vite), ensuring only manual credential entry is presented to users in live deployments.
- **Session Controls**: Real-time user badge in the header displaying current username, assigned role, and an immediate session termination logout button (`#logout-btn`).

## Getting Started

### Backend Go

Build server binary:
```bash
go build -o bin/cerberus-server ./cmd/cerberus-server
```

Run server in Demo Mode (injects 4 synthetic test cameras):
```bash
# 1. Start synthetic frame generator (in terminal 1)
go run ./cmd/test-camera -cameras 4 -fps 2

# 2. Start server in demo mode (in terminal 2)
go run ./cmd/cerberus-server -demo

# 3. Start server with real-time latency measurement logs:
go run ./cmd/cerberus-server -demo -measures
# Or in production with configured cameras:
go run ./cmd/cerberus-server -measures
```

Run server with custom camera configuration file:
```bash
go run ./cmd/cerberus-server -config cameras.example.yaml
```

Run tests:
```bash
go test -v ./...
```

### Frontend UI

Install dependencies:
```bash
cd ui && npm install
```

Run test suite:
```bash
npm run test
```

Build packages (core library & standalone shell):
```bash
npm run build
```

Run standalone shell in development mode:
```bash
npm run dev
```

Preview production build locally:
```bash
npm run preview
```

## Interactive Video Timeline & Player Capabilities

CERBERUS provides a synchronized NVR playback timeline (`TimelineScreen`, `TimelineTrack`) built into `@cerberus/core`:

- **Full-Width Scrubbing (0–100%)**: Smooth playhead dragging across customizable time horizons (1h, 3h, 6h, 12h, 24h) with stable window ranges and edge-boundary auto-panning.
- **Synchronized Multi-Camera Grid**:
  - **All-Cameras Mode**: View all active cameras simultaneously aligned to the exact playhead timestamp (live stream, recorded clip, or server-side snapshot).
  - **`GRID` / `FOCUS` View Toggle**: Instantly switch between the multi-camera overview grid and a maximized single-camera view.
  - **Interactive Camera Lanes**: Per-camera timeline lane headers with live/active status badges (`ACTIVE` / `FOCUS`), hover feedback, and single-click camera switching directly from the track.
- **Recorded Clip & Motion Event Markers**: Visual markers for continuous recordings, scheduled captures, and motion-triggered clips with interactive timestamp tooltips.
- **Playback Controls**: Variable playback rate (0.5x, 1x, 2x, 4x, 8x), quick seek jump buttons (±10s, ±1m, ±5m), and one-click "Live" synchronization.
- **High-Contrast Obsidian Theme**: Accessible typography and color tokens ensuring optimal contrast for text, tooltips, and badges across both dark and light UI surfaces.

## Clip Library, Trimming & Advanced Export (Lot 3)

CERBERUS features a full-fledged evidence management and forensic export suite integrated into the standalone shell and `@cerberus/core`:

### 1. Interactive Timeline Trimming & Video Export (Phase 3.1)
- **Visual Range Trimming**: Activate trimming mode via the scissors icon on the Timeline. Set precise `[IN]` and `[OUT]` markers by clicking current playhead positions or dragging visual boundary handles.
- **Loop Preview**: Instant looping playback between `[IN]` and `[OUT]` points for verifying trimmed cuts prior to export.
- **Dual Export Modes**:
  - **Stream-Copy (Lossless)**: Ultra-fast export without re-encoding, preserving exact original bitstream packets and low server CPU usage.
  - **Re-encode & Compress**: Transcode to H.264 or H.265 with CRF quality presets (`High`, `Medium`, `Low`) for optimal compression.
- **Universal Container Formats**: Exports to MP4 (with `+faststart` for immediate browser streaming) and MKV.
- **Background Asynchronous Job Tracker**: Real-time progress bar (0–100%) and automatic direct download upon completion.

### 2. Clip Library & Evidence Management (Phase 3.2)
- **Dual Display Modes**:
  - **Grid View**: Visual cards displaying video placeholders, duration, file size badges, metadata tags, and quick-action overlay buttons.
  - **Table View**: Dense operational list with sortable columns (Date, Duration, Size, Camera, Type).
- **Search & Multi-Filter Toolbar**: Search across clip titles, camera names, notes, and `#tags`. Filter by camera source, recording type (`manual`, `continuous`, `scheduled`, `snapshot`), or protected status.
- **1-Click Retention Protection**: Single-click padlock toggle preventing vital evidence clips from being purged by background retention limits.
- **Metadata Annotation Modal**: Update clip title, operational notes, and custom investigative tags directly in the catalog.
- **Integrated Video Player Modal**: In-browser playback with metadata drawer, direct download, and one-click jump to the exact timeline event.

### 3. Advanced Exports, Batch ZIP & High-Res Snapshots (Phase 3.3)
- **Batch Selection & Floating Action Bar**: Multi-clip checkboxes across cards and table rows, with a toolbar **Select All** / **Deselect All** button. When clips are selected, a floating glassmorphic action bar appears with one-click operations.
- **On-the-Fly Streaming ZIP Archive**: `POST /api/v1/clips/batch/download` streams a `.zip` file on the fly without intermediate disk buffering, containing:
  - All selected clip media files.
  - A structured `manifest.json` containing camera name, start/end UTC timestamps, duration, and cryptographic **SHA-256** checksums for evidentiary chain-of-custody verification.
- **Batch Management**: `POST /api/v1/clips/batch/protect` (batch locking/unlocking) and `POST /api/v1/clips/batch/delete` (batch purge, with automatic retention safeguards preserving locked clips).
- **High-Resolution Still Frame Capture (Snapshot T)**: `GET /api/v1/clips/:id/snapshot?offset=...&format=png|jpeg&download=1` uses FFmpeg `image2pipe` to extract an uncompressed, high-resolution still frame at any arbitrary timestamp $T$ with a dedicated `📷 Capture Frame` button in `ClipPlayerModal`.
- **Legal Burn-in Watermark Overlay**: Option in `ExportModal` to burn camera identity and UTC timestamp directly into video frames using FFmpeg `drawtext` with high-contrast semi-transparent backing.

## Standalone Shell Deployment & Embedded Integration Guide

CERBERUS Video Wall can be deployed either as an independent **Standalone Application** with its own authentication and navigation frame, or embedded directly into third-party host applications as a decoupled React library component (`<VideoWallCore />`).

### 1. Standalone Shell Deployment

#### A. Docker Compose Quickstart (Recommended)

To build and run the production-optimized multi-stage Nginx container:

```bash
# Build and start the containerized standalone Video Wall shell in detached mode
docker compose up --build -d

# Check container status and health check
docker compose ps
```

Access the standalone Video Wall app at `http://localhost:3000`.

#### B. Direct Docker Execution

```bash
# Build the production multi-stage Docker image
docker build -t cerberus-videowall-shell .

# Run the container mapping host port 3000 to container port 80
docker run -d -p 3000:80 --name videowall-shell cerberus-videowall-shell
```

#### C. Bare-Metal Local Production Deployment

Prerequisites: **Node.js 20+** and **npm 10+**.

```bash
# 1. Clone repository and navigate to UI workspace
cd ui

# 2. Install workspace dependencies
npm install

# 3. Build production bundles for core library & standalone shell
npm run build

# 4. Preview the compiled production build locally
npm run preview
```

---

### 2. Embedded React Integration Guide

Host applications can embed the Video Wall UI natively as a React component using `@cerberus/core` without taking over browser URL routing.

#### Installation

If referencing from a monorepo workspace or published npm package:

```bash
npm install @cerberus/core
```

#### Copy-Pasteable Integration Example

```tsx
import React, { useMemo } from 'react';
import {
  VideoWallCore,
  EmbeddedNavigationAdapter,
  type StreamConfig,
  type NavigationIntent,
  type HostCallbacks
} from '@cerberus/core';
import '@cerberus/core/dist/style.css'; // Import styles

// Example stream configuration data provided by host app
const myHostCameras: StreamConfig[] = [
  {
    id: 'cam-01',
    name: 'North Gate RTSP',
    url: 'rtsp://192.168.1.120:554/live',
    protocol: 'RTSP',
    enabled: true,
    tags: ['perimeter', 'gate'],
    credentials: { type: 'basic', username: 'admin', password: 'secret' },
    restream: { enabled: true, slug: '/live/north-gate', port: 8554, require_auth: false },
  },
  {
    id: 'cam-02',
    name: 'Lobby MJPEG Stream',
    url: 'http://192.168.1.121:8080/mjpeg',
    protocol: 'MJPEG',
    enabled: true,
    tags: ['indoor'],
    credentials: { type: 'none' },
    restream: { enabled: false, slug: '', port: 8554, require_auth: false },
  },
];

export const HostDashboardPage: React.FC = () => {
  // 1. Define host callbacks for navigation events inside embedded mode
  const hostCallbacks: HostCallbacks = useMemo(() => ({
    onCameraSelect: (cameraId: string) => {
      console.log(`[Host App] Camera selected: ${cameraId}`);
      // Custom host logic (e.g. open side drawer or update analytics)
    },
    onLayoutChange: (layout) => {
      console.log(`[Host App] Grid layout changed: ${layout}`);
    },
    onNavigateView: (view) => {
      console.log(`[Host App] Internal view switched to: ${view}`);
    },
    onIntent: (intent: NavigationIntent) => {
      console.log(`[Host App] Navigation intent dispatched:`, intent);
    },
  }), []);

  // 2. Instantiate EmbeddedNavigationAdapter (does NOT modify browser URL/history)
  const navigationAdapter = useMemo(() => {
    return new EmbeddedNavigationAdapter(hostCallbacks, {
      activeView: 'wall',
      layout: 'grid-2x2',
    });
  }, [hostCallbacks]);

  return (
    <div className="host-application-container flex flex-col h-screen bg-gray-950 text-white">
      {/* Host Header / Navigation Frame */}
      <header className="p-4 bg-gray-900 border-b border-gray-800 flex justify-between items-center">
        <h1 className="text-xl font-bold">Third-Party Operations Portal</h1>
        <span className="text-sm text-gray-400">Embedded Video Wall Subsystem</span>
      </header>

      {/* Embedded CERBERUS Core Component */}
      <main className="flex-1 overflow-auto p-4">
        <VideoWallCore
          cameras={myHostCameras}
          apiEndpoint="http://cerberus-backend:8080/api"
          performanceProfile="embedded" // Restricts background rendering for low-resource host environments
          navigationAdapter={navigationAdapter}
          authToken="host-session-jwt-token"
        />
      </main>
    </div>
  );
};
```

#### Performance Profiles

| Profile | Target Environment | Tile Limits | Rendering Behavior |
| :--- | :--- | :--- | :--- |
| `wall` | Dedicated Monitoring Stations | Full (1x1 to 4x4) | Uncapped 60fps rendering |
| `embedded` | Embedded Host Dashboards | Capped (1x1 to 2x2 max) | Throttled background decoding |
