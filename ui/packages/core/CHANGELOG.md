# Changelog

All notable changes to `@cerberus/core` will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

---

## [1.0.0] — 2026-09-16

### Added

#### Video Wall (Phase 5)

- `VideoWallCore`: replaced `<img>` polling tiles with resilient HTML5 video players (`VideoTilePlayer`).
- Per-tile audio mute/unmute control (VW-11).
- Fit / Fill aspect-ratio toggle per tile (`object-fit: contain` vs `cover`) (VW-08).
- Exponential-backoff reconnection with visual countdown on stream loss (VW-09).
- Grid layout persistence and named presets via `localStorage` (VW-03, VW-10).
- Keyboard shortcuts scoped to the Video Wall container — no global `window` listeners (EMB-04).
- Native `requestFullscreen()` wired at tile and container level (VW-13).

#### Timeline (Phase 6)

- `TimelineScreen`: synchronized video seek — clicks, drags, and step actions update `videoRef.currentTime` (TL-01).
- Fine-grained zoom levels: `1m`, `5m`, `15m`, `30m` added alongside existing `1h`–`7d` (TL-01).
- Direct timestamp text input with retention-window validation and explicit out-of-retention message (TL-04).
- Signed deep-link generation for shared timestamps via `NavigationIntentAdapter` (TL-08).

#### Ingestion & Motion Detection (Phase 3)

- Motion detection extended to H.264/H.265 RTSP streams — removed the JPEG/MJPEG-only lock (MD-01).
- FU-A fragmented NAL unit parser for correct IDR keyframe detection on multi-packet RTP streams (PR-01).
- Configurable pre-roll / post-roll duration per camera and per request (REC-06).
- Full-resolution snapshots written to disk with `GET /api/v1/snapshots/:id/download` endpoint (REC-01).
- SSE motion notification tag-filtering correctly applied on the server (MD-07).

#### Restreaming Fan-Out (Phase 4)

- Single upstream RTSP pull shared across N HTTP consumers (`rtspPullerManager`) (RS-07, RS-08).
- Native H.264 stream-copy mode when the client supports the codec (RS-08).
- p99 latency metric added alongside p50/p95 (RS-05).
- `MaxClients` limit enforced; historical session log retained (RS-11, RS-13).

#### API Client

- `configureApi({ apiEndpoint?, authToken? })` — configure the HTTP client at runtime for third-party embedding.
- `ApiConfig` interface exported from the package public surface.
- `setTokenProvider()` preserved for backward compatibility.

#### Security (Phase 2)

- AES-GCM encryption for stored camera credentials (SEC-01).
- JWT-based authentication middleware; roles: `Admin`, `Operator`, `Viewer` (SEC-02, SEC-06).
- RBAC protection on batch-delete, batch-protect, stream management, and global config routes (SEC-02).
- Audit log package (`internal/audit`) for sensitive actions (SEC-03).
- SSRF protection: private/loopback/link-local IP ranges blocked on stream URLs (SEC-05).
- Frontend `AuthProvider` + `LoginGuard` wired; real backend login endpoint called (Issue #11).

#### Data Integrity (Phase 1)

- Export fallback that generated synthetic `testsrc` videos removed — returns HTTP 404/422 instead (CLIP-02).
- `include_credentials=true` parameter neutralised; passwords always masked in exports (SEC-01).
- ONVIF discovery no longer generates fake Axis/Hikvision/Dahua cameras on empty WS-Discovery (SM-09).
- Motion event clip ID correctly propagated to `RecordEnd` (MD-03).

### Packaging

- Renamed package from `core` → `@cerberus/core`.
- Version bumped from `0.0.0` → `1.0.0`.
- `react` and `react-dom` moved to `peerDependencies`.
- Vite library build configured (ES + CJS outputs, TypeScript declarations via `vite-plugin-dts`).
- `publishConfig` set to GitHub Packages registry.

---

_Maintained by the Some-Oracle engineering team._
