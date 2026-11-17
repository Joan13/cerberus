import React from "react";

/**
 * Obsidian Core icon set. One stroke weight, square joins, 24px box.
 * Icons are drawn on the 24-grid so they align with the tracked-caps labels
 * they sit beside; nothing here is filled except genuine status dots.
 */
export type IconName =
  | "wall"
  | "streams"
  | "review"
  | "clips"
  | "restreams"
  | "motion"
  | "settings"
  | "audit"
  | "sun"
  | "search"
  | "bell"
  | "record"
  | "fullscreen"
  | "plus"
  | "minus"
  | "arrow-left"
  | "camera"
  | "alert"
  | "trash"
  | "edit"
  | "download"
  | "upload"
  | "search-devices"
  | "close"
  | "check"
  | "logout"
  | "timeline"
  | "play"
  | "pause"
  | "step-forward"
  | "step-backward"
  | "calendar"
  | "share"
  | "scissors"
  | "lock"
  | "unlock"
  | "volume-2"
  | "volume-x"
  | "aspect-ratio"
  | "alert-triangle"
  | "menu";

const PATHS: Record<IconName, React.ReactNode> = {
  wall: (
    <>
      <rect x="3" y="3" width="7.5" height="7.5" />
      <rect x="13.5" y="3" width="7.5" height="7.5" />
      <rect x="3" y="13.5" width="7.5" height="7.5" />
      <rect x="13.5" y="13.5" width="7.5" height="7.5" />
    </>
  ),
  streams: (
    <>
      <rect x="2.5" y="6" width="12" height="12" />
      <path d="M14.5 10.5 21.5 7v10l-7-3.5Z" />
    </>
  ),
  review: (
    <>
      <path d="M1.8 12S5.5 5.5 12 5.5 22.2 12 22.2 12 18.5 18.5 12 18.5 1.8 12 1.8 12Z" />
      <circle cx="12" cy="12" r="3.2" />
    </>
  ),
  clips: (
    <>
      <rect x="3" y="4.5" width="18" height="15" />
      <path d="M3 9h18M8 4.5v15M16 4.5v15" />
    </>
  ),
  restreams: (
    <>
      <circle cx="12" cy="12" r="2.6" />
      <path d="M7.4 7.4a6.5 6.5 0 0 0 0 9.2M16.6 16.6a6.5 6.5 0 0 0 0-9.2M4.2 4.2a11 11 0 0 0 0 15.6M19.8 19.8a11 11 0 0 0 0-15.6" />
    </>
  ),
  motion: (
    <>
      <path d="M3 12h3.5l2.5-7 3.5 14 3-9 2 2H21" />
    </>
  ),
  settings: (
    <>
      <circle cx="12" cy="12" r="3.2" />
      <path d="M12 2.5v3M12 18.5v3M2.5 12h3M18.5 12h3M5.2 5.2l2.1 2.1M16.7 16.7l2.1 2.1M18.8 5.2l-2.1 2.1M7.3 16.7l-2.1 2.1" />
    </>
  ),
  audit: (
    <>
      <path d="M12 2.5 4 5.8v6.4c0 4.6 3.2 8.4 8 9.3 4.8-.9 8-4.7 8-9.3V5.8Z" />
      <path d="m8.8 12 2.3 2.3 4.1-4.6" />
    </>
  ),
  sun: (
    <>
      <circle cx="12" cy="12" r="4" />
      <path d="M12 1.8v2.6M12 19.6v2.6M1.8 12h2.6M19.6 12h2.6M4.6 4.6l1.9 1.9M17.5 17.5l1.9 1.9M19.4 4.6l-1.9 1.9M6.5 17.5l-1.9 1.9" />
    </>
  ),
  search: (
    <>
      <circle cx="10.8" cy="10.8" r="7" />
      <path d="m16 16 5.2 5.2" />
    </>
  ),
  bell: (
    <>
      <path d="M18 8.6a6 6 0 1 0-12 0c0 6-2.2 7.4-2.2 7.4h16.4S18 14.6 18 8.6Z" />
      <path d="M13.7 19.5a2 2 0 0 1-3.4 0" />
    </>
  ),
  record: (
    <>
      <circle cx="12" cy="12" r="8.4" />
      <circle cx="12" cy="12" r="3.4" fill="currentColor" stroke="none" />
    </>
  ),
  fullscreen: (
    <>
      <path d="M3.4 9V3.4H9M15 3.4h5.6V9M20.6 15v5.6H15M9 20.6H3.4V15" />
    </>
  ),
  plus: <path d="M12 4.5v15M4.5 12h15" />,
  minus: <path d="M4.5 12h15" />,
  "arrow-left": <path d="M20 12H4.6M11 4.8 4 12l7 7.2" />,
  camera: (
    <>
      <path d="M3 8.4h3.4l1.6-2.4h8l1.6 2.4H21v11H3Z" />
      <circle cx="12" cy="13.4" r="3.4" />
    </>
  ),
  alert: (
    <>
      <path d="M12 3.4 1.8 20.6h20.4Z" />
      <path d="M12 9.6v4.6M12 17.4h.01" />
    </>
  ),
  trash: (
    <>
      <path d="M3.6 6.4h16.8M9 6.4V3.6h6v2.8" />
      <path d="M5.6 6.4 6.8 21h10.4l1.2-14.6" />
      <path d="M10 10.6v6M14 10.6v6" />
    </>
  ),
  edit: (
    <>
      <path d="M4 20h4.2L20 8.2 15.8 4 4 15.8Z" />
      <path d="M14.4 5.4 18.6 9.6" />
    </>
  ),
  download: <path d="M12 3.4v12M6.8 10.2 12 15.4l5.2-5.2M4 20.6h16" />,
  upload: <path d="M12 15.4v-12M6.8 8.6 12 3.4l5.2 5.2M4 20.6h16" />,
  "search-devices": (
    <>
      <rect x="2.6" y="4.4" width="18.8" height="12" />
      <path d="M8 20.4h8M12 16.4v4" />
    </>
  ),
  close: <path d="M5.4 5.4l13.2 13.2M18.6 5.4 5.4 18.6" />,
  check: <path d="m4.8 12.6 4.6 4.6L19.2 7.4" />,
  logout: (
    <>
      <path d="M9.5 21H4.6V3h4.9" />
      <path d="M15.6 7.6 20 12l-4.4 4.4M20 12H9.2" />
    </>
  ),
  timeline: (
    <>
      <circle cx="12" cy="12" r="9" />
      <polyline points="12 7 12 12 15 15" />
    </>
  ),
  play: <polygon points="6 4 20 12 6 20 6 4" />,
  pause: (
    <>
      <rect x="6" y="4" width="4" height="16" />
      <rect x="14" y="4" width="4" height="16" />
    </>
  ),
  "step-forward": (
    <>
      <polygon points="5 4 15 12 5 20 5 4" />
      <line x1="19" y1="4" x2="19" y2="20" />
    </>
  ),
  "step-backward": (
    <>
      <polygon points="19 4 9 12 19 20 19 4" />
      <line x1="5" y1="4" x2="5" y2="20" />
    </>
  ),
  calendar: (
    <>
      <rect x="3" y="4" width="18" height="18" rx="2" ry="2" />
      <line x1="16" y1="2" x2="16" y2="6" />
      <line x1="8" y1="2" x2="8" y2="6" />
      <line x1="3" y1="10" x2="21" y2="10" />
    </>
  ),
  share: (
    <>
      <circle cx="18" cy="5" r="3" />
      <circle cx="6" cy="12" r="3" />
      <circle cx="18" cy="19" r="3" />
      <line x1="8.59" y1="13.51" x2="15.42" y2="17.49" />
      <line x1="15.41" y1="6.51" x2="8.59" y2="10.49" />
    </>
  ),
  scissors: (
    <>
      <circle cx="6" cy="6" r="3" />
      <circle cx="6" cy="18" r="3" />
      <line x1="20" y1="4" x2="8.12" y2="15.88" />
      <line x1="14.47" y1="14.48" x2="20" y2="20" />
      <line x1="8.12" y1="8.12" x2="12" y2="12" />
    </>
  ),
  lock: (
    <>
      <rect x="3" y="11" width="18" height="11" rx="2" ry="2" />
      <path d="M7 11V7a5 5 0 0 1 10 0v4" />
    </>
  ),
  unlock: (
    <>
      <rect x="3" y="11" width="18" height="11" rx="2" ry="2" />
      <path d="M7 11V7a5 5 0 0 1 9.9-1" />
    </>
  ),
  "volume-2": (
    <>
      <polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5" />
      <path d="M15.54 8.46a5 5 0 0 1 0 7.07" />
      <path d="M19.07 4.93a10 10 0 0 1 0 14.14" />
    </>
  ),
  "volume-x": (
    <>
      <polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5" />
      <line x1="22" y1="9" x2="16" y2="15" />
      <line x1="16" y1="9" x2="22" y2="15" />
    </>
  ),
  "aspect-ratio": (
    <>
      <rect x="3" y="5" width="18" height="14" rx="2" />
      <path d="M7 15h2M15 9h2" />
    </>
  ),
  "alert-triangle": (
    <>
      <path d="M12 3.4 1.8 20.6h20.4Z" />
      <path d="M12 9.6v4.6M12 17.4h.01" />
    </>
  ),
  menu: (
    <>
      <line x1="3" y1="6" x2="21" y2="6" />
      <line x1="3" y1="12" x2="21" y2="12" />
      <line x1="3" y1="18" x2="21" y2="18" />
    </>
  ),
};

export interface IconProps {
  name: IconName;
  size?: number;
  strokeWidth?: number;
  className?: string;
  style?: React.CSSProperties;
}

export const Icon: React.FC<IconProps> = ({
  name,
  size = 20,
  strokeWidth = 1.7,
  className,
  style,
}) => (
  <svg
    width={size}
    height={size}
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth={strokeWidth}
    strokeLinecap="round"
    strokeLinejoin="round"
    className={className}
    style={{ flex: "none", ...style }}
    aria-hidden="true"
    focusable="false"
  >
    {PATHS[name]}
  </svg>
);

/** The CERBERUS mark: three lenses set along a ridge line. */
export const CerberusMark: React.FC<{ size?: number; className?: string }> = ({
  size = 30,
  className,
}) => (
  <svg
    width={size}
    height={size}
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth={1.7}
    strokeLinecap="round"
    strokeLinejoin="round"
    className={className}
    style={{ flex: "none" }}
    aria-hidden="true"
    focusable="false"
  >
    <path d="M3 20V13L6.5 8L9 12L12 7L15 12L17.5 8L21 13V20Z" />
    <circle cx="6.5" cy="14.6" r="0.8" fill="currentColor" stroke="none" />
    <circle cx="12" cy="13.4" r="0.9" fill="currentColor" stroke="none" />
    <circle cx="17.5" cy="14.6" r="0.8" fill="currentColor" stroke="none" />
  </svg>
);
