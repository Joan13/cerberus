// Design system stylesheet (consumers import this once)
import "./styles/obsidian-core.css";

// Core Components
export {
  VideoWallCore,
  type VideoWallCoreProps,
} from "./components/VideoWallCore";
export {
  StreamManager,
  type StreamManagerProps,
} from "./components/StreamManager";
export { StreamCard, type StreamCardProps } from "./components/StreamCard";
export {
  ActiveClientsViewer,
  type ActiveClientsViewerProps,
} from "./components/ActiveClientsViewer";
export { Icon, CerberusMark, type IconName } from "./components/Icon";
export { Modal, type ModalProps } from "./components/Modal";
export { AddEditStreamModal } from "./components/AddEditStreamModal";
export { DeleteStreamModal } from "./components/DeleteStreamModal";
export { ImportExportModal } from "./components/ImportExportModal";
export { OnvifDiscoveryModal } from "./components/OnvifDiscoveryModal";
export {
  MotionSettingsModal,
  type MotionSettingsModalProps,
} from "./components/MotionSettingsModal";
export {
  TimelineScreen,
  type TimelineScreenProps,
} from "./components/timeline/TimelineScreen";
export {
  TimelineTrack,
  type ZoomRange,
} from "./components/timeline/TimelineTrack";
export { TimelineControls } from "./components/timeline/TimelineControls";
export { TimelineTooltip } from "./components/timeline/TimelineTooltip";

export {
  ClipLibraryScreen,
  type ClipLibraryScreenProps,
} from "./components/library/ClipLibraryScreen";
export {
  ClipPlayerModal,
  type ClipPlayerModalProps,
} from "./components/library/ClipPlayerModal";
export {
  ClipEditModal,
  type ClipEditModalProps,
} from "./components/library/ClipEditModal";

// Backend API
export * as api from "./api/client";
export {
  ApiError,
  configureApi,
  type ApiConfig,
  snapshotUrl,
  liveStreamUrl,
  clipStreamUrl,
  clipDownloadUrl,
  updateClip,
  deleteClip,
  getTimeline,
  getStorageStats,
  purgeStorage,
  type StorageStats,
  type StoragePurgeResult,
  type CameraStorageStats,
  type TimelineItem,
  type TimelineFilterParams,
  type RecordingStatus,
  type RecordingMode,
  type IngestStatus,
  type Clip,
  type SnapshotRecord,
  type ExportFormat,
} from "./api/client";
export { useCerberus, type CerberusData } from "./api/useCerberus";

// Navigation Adapters & Types
export {
  EmbeddedNavigationAdapter,
  StandaloneNavigationAdapter,
} from "./adapters/navigation";
export type {
  NavigationIntent,
  NavigationIntentAdapter,
  NavigationState,
  ActiveViewType,
  GridLayoutType,
  PerformanceProfile,
  HostCallbacks,
} from "./types/navigation";

// Stream Types
export type {
  StreamConfig,
  StreamProtocol,
  Credentials,
  CredentialType,
  RestreamConfig,
  RestreamStatus,
  ActiveClient,
  DiscoveredDevice,
  StreamStatus,
} from "./types/stream";
