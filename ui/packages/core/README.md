# @cerberus/core

[![npm version](https://img.shields.io/badge/npm-%40cerberus%2Fcore-blue)](https://github.com/orgs/Some-Oracle/packages)

**Cerberus Core** is the embeddable React component library for the [Cerberus](https://github.com/Some-Oracle/cerberus) CCTV platform. It bundles the Video Wall, Timeline, Clip Library, Stream Manager, and all associated UI primitives into a single tree-shakeable ES/CJS package.

---

## Requirements

| Peer dependency | Version |
| --------------- | ------- |
| `react`         | ≥ 18    |
| `react-dom`     | ≥ 18    |

The library does **not** bundle React. Your host application must provide it.

---

## Installation

### 1. Authenticate with GitHub Packages

Create or update `.npmrc` in your project root:

```ini
# .npmrc
@cerberus:registry=https://npm.pkg.github.com
//npm.pkg.github.com/:_authToken=${NPM_TOKEN}
```

Set `NPM_TOKEN` to a GitHub Personal Access Token (PAT) with the `read:packages` scope.

### 2. Install the package

```bash
npm install @cerberus/core
# or
yarn add @cerberus/core
```

---

## Quick Start

### Same-origin embedding (API served at the same host)

If your application is served behind the same origin as the Cerberus backend (e.g. through a reverse proxy), no configuration is needed — the client uses relative `/api/v1/...` paths by default.

```tsx
import { VideoWallCore, StandaloneNavigationAdapter } from "@cerberus/core";
import "@cerberus/core/dist/cerberus-core.es.js"; // CSS is bundled

const nav = new StandaloneNavigationAdapter(/* routerNavigateFn */);

export function App() {
  return <VideoWallCore navigationAdapter={nav} />;
}
```

### Remote server embedding

Use `configureApi()` **once**, before rendering any Cerberus component, to point the client at a remote Cerberus server.

```tsx
import {
  configureApi,
  VideoWallCore,
  EmbeddedNavigationAdapter,
} from "@cerberus/core";

// Point to a remote Cerberus server and inject a static auth token
configureApi({
  apiEndpoint: "http://192.168.1.10:8080", // no trailing slash
  authToken: myApp.getCerberusToken(), // JWT bearer token
});

const nav = new EmbeddedNavigationAdapter({
  onViewChange: (view) => console.log("view changed:", view),
});

export function CerberusPanel() {
  return <VideoWallCore navigationAdapter={nav} />;
}
```

> **Note**: `configureApi` is safe to call multiple times — the last call wins.  
> If `authToken` is provided, it takes priority over the localStorage-based token.

---

## API Reference

### `configureApi(config: ApiConfig)`

Configures the cerberus-core HTTP client. Must be called before rendering.

| Field         | Type     | Default         | Description                                                |
| ------------- | -------- | --------------- | ---------------------------------------------------------- |
| `apiEndpoint` | `string` | `""` (relative) | Full URL of the Cerberus server, without trailing slash    |
| `authToken`   | `string` | —               | Static JWT bearer token (takes priority over localStorage) |

### Components

| Export                | Description                                          |
| --------------------- | ---------------------------------------------------- |
| `VideoWallCore`       | Multi-tile video wall with grid layouts and presets  |
| `TimelineScreen`      | Recording timeline with zoom, seek, and deep links   |
| `ClipLibraryScreen`   | Clip browser with search, filters, and batch actions |
| `StreamManager`       | Camera stream management (add, edit, delete, ONVIF)  |
| `ActiveClientsViewer` | Live restreaming client monitor                      |

### Navigation adapters

| Export                        | Use when                                                 |
| ----------------------------- | -------------------------------------------------------- |
| `StandaloneNavigationAdapter` | Cerberus UI is a full standalone SPA (uses React Router) |
| `EmbeddedNavigationAdapter`   | Cerberus is embedded inside a host application           |

### Hooks

| Export          | Description                                                                   |
| --------------- | ----------------------------------------------------------------------------- |
| `useCerberus()` | Polls `/api/v1/streams` and `/api/v1/ingest/status`; returns live stream data |

---

## Design System

The library ships with the **Obsidian Core** CSS design system, included automatically when you import any component. All CSS custom properties use the `--oc-*` namespace and can be overridden in the host application.

Key tokens:

```css
:root {
  --oc-void: #0a0a0f; /* Deepest background */
  --oc-surface: #12121a; /* Card / panel surfaces */
  --oc-border: #2a2a3a; /* Thin borders */
  --oc-accent: #7c3aed; /* Primary action color */
  --oc-danger: #ef4444; /* Destructive actions */
  --oc-text: #e2e8f0; /* Primary text */
  --oc-text-dim: #94a3b8; /* Secondary text */
}
```

---

## Development

```bash
# Build the library bundle
npm run build:lib

# Run the development playground (Vite app mode)
npm run dev

# Run unit tests
npm test
```

---

## License

Proprietary — © Some-Oracle. All rights reserved.
