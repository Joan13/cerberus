import React, { useState, useEffect, useMemo, useCallback } from "react";
import {
  type Clip,
  listClips,
  updateClip,
  deleteClip,
  clipDownloadUrl,
  batchProtectClips,
  batchDeleteClips,
  batchDownloadClips,
} from "../../api/client";
import type { StreamConfig } from "../../types/stream";
import type { NavigationIntent } from "../../types/navigation";
import { Icon } from "../Icon";
import { ClipPlayerModal } from "./ClipPlayerModal";
import { ClipEditModal } from "./ClipEditModal";

export interface ClipLibraryScreenProps {
  cameras: StreamConfig[];
  selectedCameraId?: string | null;
  onDispatchIntent?: (intent: NavigationIntent) => void;
}

type SortField =
  | "date_desc"
  | "date_asc"
  | "duration_desc"
  | "duration_asc"
  | "size_desc"
  | "size_asc";
type ViewMode = "grid" | "table";

const getClipDurationSec = (clip: Clip): number => {
  if (
    typeof clip.duration_seconds === "number" &&
    !isNaN(clip.duration_seconds)
  ) {
    return clip.duration_seconds;
  }
  const d = clip.duration || 0;
  if (d >= 1_000_000) return d / 1_000_000_000;
  return d;
};

export const ClipLibraryScreen: React.FC<ClipLibraryScreenProps> = ({
  cameras,
  selectedCameraId,
  onDispatchIntent,
}) => {
  const [clips, setClips] = useState<Clip[]>([]);
  const [isLoading, setIsLoading] = useState<boolean>(true);
  const [error, setError] = useState<string | null>(null);

  // Filters & display state
  const [searchQuery, setSearchQuery] = useState<string>("");
  const [cameraFilter, setCameraFilter] = useState<string>(
    selectedCameraId || "all",
  );
  const [typeFilter, setTypeFilter] = useState<string>("all");
  const [protectedOnly, setProtectedOnly] = useState<boolean>(false);
  const [sortBy, setSortBy] = useState<SortField>("date_desc");
  const [viewMode, setViewMode] = useState<ViewMode>("grid");

  // Multi-selection state
  const [selectedClipIds, setSelectedClipIds] = useState<Set<string>>(
    new Set(),
  );
  const [isBatchProcessing, setIsBatchProcessing] = useState<boolean>(false);

  // Modals state
  const [playingClip, setPlayingClip] = useState<Clip | null>(null);
  const [editingClip, setEditingClip] = useState<Clip | null>(null);
  const [deletingClip, setDeletingClip] = useState<Clip | null>(null);
  const [isDeleting, setIsDeleting] = useState<boolean>(false);

  // Map camera ID to name
  const cameraMap = useMemo(() => {
    const map = new Map<string, string>();
    cameras.forEach((c) => {
      if (c.id) map.set(c.id, c.name || c.id);
    });
    return map;
  }, [cameras]);

  const fetchClips = useCallback(async () => {
    setIsLoading(true);
    setError(null);
    try {
      const res = await listClips();
      setClips(res || []);
    } catch (err: unknown) {
      setError(
        err instanceof Error ? err.message : "Failed to load clip library",
      );
    } finally {
      setIsLoading(false);
    }
  }, []);

  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect
    fetchClips();
  }, [fetchClips]);

  // Handle Protection Toggle (1-click quick action)
  const handleToggleProtection = async (clip: Clip, e?: React.MouseEvent) => {
    if (e) e.stopPropagation();
    const newProtected = !clip.protected;

    // Optimistic update
    setClips((prev) =>
      prev.map((c) =>
        c.id === clip.id ? { ...c, protected: newProtected } : c,
      ),
    );

    try {
      const updated = await updateClip(clip.id, { protected: newProtected });
      setClips((prev) => prev.map((c) => (c.id === clip.id ? updated : c)));
    } catch (err: unknown) {
      // Revert on error
      setClips((prev) =>
        prev.map((c) =>
          c.id === clip.id ? { ...c, protected: clip.protected } : c,
        ),
      );
      setError(
        err instanceof Error ? err.message : "Failed to toggle protection",
      );
    }
  };

  // Handle Save from Edit Modal
  const handleSaveMetadata = async (update: {
    name?: string;
    protected?: boolean;
    notes?: string;
    tags?: string[];
  }) => {
    if (!editingClip) return;
    const updated = await updateClip(editingClip.id, update);
    setClips((prev) =>
      prev.map((c) => (c.id === editingClip.id ? updated : c)),
    );
  };

  // Handle Delete
  const handleConfirmDelete = async () => {
    if (!deletingClip) return;
    setIsDeleting(true);
    try {
      await deleteClip(deletingClip.id);
      setClips((prev) => prev.filter((c) => c.id !== deletingClip.id));
      setDeletingClip(null);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Failed to delete clip");
    } finally {
      setIsDeleting(false);
    }
  };

  // Filtered and sorted clips
  const filteredClips = useMemo(() => {
    return clips
      .filter((clip) => {
        if (cameraFilter !== "all" && clip.stream_id !== cameraFilter)
          return false;
        if (typeFilter !== "all" && clip.type !== typeFilter) return false;
        if (protectedOnly && !clip.protected) return false;

        if (searchQuery.trim()) {
          const q = searchQuery.toLowerCase();
          const camName = (cameraMap.get(clip.stream_id) || "").toLowerCase();
          const name = (clip.name || "").toLowerCase();
          const notes = (clip.notes || "").toLowerCase();
          const id = clip.id.toLowerCase();
          const tags = (clip.tags || []).map((t) => t.toLowerCase());

          const matches =
            name.includes(q) ||
            camName.includes(q) ||
            notes.includes(q) ||
            id.includes(q) ||
            tags.some((t) => t.includes(q));

          if (!matches) return false;
        }

        return true;
      })
      .sort((a, b) => {
        switch (sortBy) {
          case "date_asc":
            return (
              new Date(a.start_time).getTime() -
              new Date(b.start_time).getTime()
            );
          case "date_desc":
            return (
              new Date(b.start_time).getTime() -
              new Date(a.start_time).getTime()
            );
          case "duration_desc":
            return getClipDurationSec(b) - getClipDurationSec(a);
          case "duration_asc":
            return getClipDurationSec(a) - getClipDurationSec(b);
          case "size_desc":
            return b.size_bytes - a.size_bytes;
          case "size_asc":
            return a.size_bytes - b.size_bytes;
          default:
            return 0;
        }
      });
  }, [
    clips,
    cameraFilter,
    typeFilter,
    protectedOnly,
    searchQuery,
    sortBy,
    cameraMap,
  ]);

  // Multi-select handlers
  const toggleSelectClip = (
    id: string,
    e?: React.MouseEvent | React.ChangeEvent,
  ) => {
    if (e) e.stopPropagation();
    setSelectedClipIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) {
        next.delete(id);
      } else {
        next.add(id);
      }
      return next;
    });
  };

  const clearSelection = () => {
    setSelectedClipIds(new Set());
  };

  const selectAllFiltered = () => {
    if (
      selectedClipIds.size === filteredClips.length &&
      filteredClips.length > 0
    ) {
      setSelectedClipIds(new Set());
    } else {
      setSelectedClipIds(new Set(filteredClips.map((c) => c.id)));
    }
  };

  // Batch actions
  const handleBatchDownload = async () => {
    if (selectedClipIds.size === 0) return;
    setIsBatchProcessing(true);
    try {
      const blob = await batchDownloadClips(Array.from(selectedClipIds));
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `cerberus_clips_${new Date().toISOString().replace(/[:.]/g, "-")}.zip`;
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      URL.revokeObjectURL(url);
    } catch (err: unknown) {
      setError(
        err instanceof Error
          ? err.message
          : "Failed to download batch zip archive",
      );
    } finally {
      setIsBatchProcessing(false);
    }
  };

  const handleBatchProtect = async (protect: boolean) => {
    if (selectedClipIds.size === 0) return;
    setIsBatchProcessing(true);
    const ids = Array.from(selectedClipIds);
    // Optimistic update
    setClips((prev) =>
      prev.map((c) =>
        selectedClipIds.has(c.id) ? { ...c, protected: protect } : c,
      ),
    );
    try {
      await batchProtectClips(ids, protect);
    } catch (err: unknown) {
      setError(
        err instanceof Error
          ? err.message
          : "Failed to update clips protection",
      );
      await fetchClips();
    } finally {
      setIsBatchProcessing(false);
    }
  };

  const handleBatchDelete = async () => {
    if (selectedClipIds.size === 0) return;
    if (
      !window.confirm(
        `Are you sure you want to delete ${selectedClipIds.size} selected clip(s)? Protected clips will be skipped.`,
      )
    ) {
      return;
    }
    setIsBatchProcessing(true);
    const ids = Array.from(selectedClipIds);
    try {
      await batchDeleteClips(ids);
      await fetchClips();
      setSelectedClipIds(new Set());
    } catch (err: unknown) {
      setError(
        err instanceof Error ? err.message : "Failed to delete selected clips",
      );
    } finally {
      setIsBatchProcessing(false);
    }
  };

  // Summary statistics
  const stats = useMemo(() => {
    let totalBytes = 0;
    let totalSec = 0;
    let protectedCount = 0;

    clips.forEach((c) => {
      totalBytes += c.size_bytes || 0;
      totalSec += getClipDurationSec(c);
      if (c.protected) protectedCount++;
    });

    const formatBytes = (bytes: number): string => {
      if (!bytes || bytes <= 0) return "0 MB";
      const mb = bytes / (1024 * 1024);
      if (mb < 1000) return `${mb.toFixed(1)} MB`;
      return `${(mb / 1024).toFixed(2)} GB`;
    };

    const formatTotalDuration = (sec: number): string => {
      const rounded = Math.round(sec);
      const h = Math.floor(rounded / 3600);
      const m = Math.floor((rounded % 3600) / 60);
      if (h > 0) return `${h}h ${m}m`;
      return `${m}m ${rounded % 60}s`;
    };

    return {
      count: clips.length,
      storageStr: formatBytes(totalBytes),
      durationStr: formatTotalDuration(totalSec),
      protectedCount,
    };
  }, [clips]);

  const formatFileSize = (bytes: number): string => {
    if (!bytes || bytes <= 0) return "0 B";
    const k = 1024;
    const sizes = ["B", "KB", "MB", "GB"];
    const i = Math.floor(Math.log(bytes) / Math.log(k));
    return `${(bytes / Math.pow(k, i)).toFixed(1)} ${sizes[i]}`;
  };

  const formatDuration = (sec: number): string => {
    if (!sec || isNaN(sec) || sec <= 0) return "0s";
    let s = sec;
    if (s >= 1_000_000) s = s / 1_000_000_000;
    const rounded = Math.round(s);
    const m = Math.floor(rounded / 60);
    const rem = rounded % 60;
    if (m >= 60) {
      const h = Math.floor(m / 60);
      const remM = m % 60;
      return `${h}h ${remM}m ${rem < 10 ? "0" : ""}${rem}s`;
    }
    if (m > 0) {
      return `${m}m ${rem < 10 ? "0" : ""}${rem}s`;
    }
    return `${rem}s`;
  };

  const formatDateTime = (isoStr: string): string => {
    try {
      const d = new Date(isoStr);
      return d.toLocaleString(undefined, {
        year: "numeric",
        month: "short",
        day: "numeric",
        hour: "2-digit",
        minute: "2-digit",
        second: "2-digit",
      });
    } catch {
      return isoStr;
    }
  };

  return (
    <div className="oc-library-screen" data-testid="clip-library-screen">
      {/* Top Header & Overview Stats */}
      <div className="oc-library-header">
        <div className="oc-library-header__left">
          <h1 className="oc-library-header__title">
            <Icon name="clips" size={20} />
            <span>CLIP LIBRARY</span>
          </h1>
          <span className="oc-library-header__subtitle">
            Archive of recorded footage, snapshots, and exported evidence
          </span>
        </div>

        <div className="oc-library-stats">
          <div className="oc-stat-item">
            <span className="oc-stat-item__value">{stats.count}</span>
            <span className="oc-stat-item__label">Total Clips</span>
          </div>
          <div className="oc-stat-item">
            <span className="oc-stat-item__value">{stats.storageStr}</span>
            <span className="oc-stat-item__label">Storage Used</span>
          </div>
          <div className="oc-stat-item">
            <span className="oc-stat-item__value">{stats.durationStr}</span>
            <span className="oc-stat-item__label">Total Footage</span>
          </div>
          <div className="oc-stat-item oc-stat-item--warn">
            <span
              className="oc-stat-item__value"
              style={{ display: "flex", alignItems: "center", gap: 4 }}
            >
              <Icon name="lock" size={14} />
              {stats.protectedCount}
            </span>
            <span className="oc-stat-item__label">Protected</span>
          </div>
        </div>
      </div>

      {/* Filter and Controls Toolbar */}
      <div className="oc-library-toolbar">
        {/* Search */}
        <div className="oc-library-search">
          <Icon name="search" size={14} className="oc-library-search__icon" />
          <input
            type="text"
            className="oc-input oc-library-search__input"
            placeholder="Search by title, camera, ID, notes or #tags..."
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            data-testid="library-search-input"
          />
          {searchQuery && (
            <button
              type="button"
              className="oc-btn oc-btn--ghost oc-btn--xs"
              onClick={() => setSearchQuery("")}
            >
              ✕
            </button>
          )}
        </div>

        {/* Filters */}
        <div className="oc-library-filters">
          {/* Camera Filter */}
          <select
            className="oc-select oc-select--sm"
            value={cameraFilter}
            onChange={(e) => setCameraFilter(e.target.value)}
            data-testid="library-camera-filter"
          >
            <option value="all">All Cameras ({cameras.length})</option>
            {cameras.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name || c.id}
              </option>
            ))}
          </select>

          {/* Type Filter Pills */}
          <div
            className="oc-filter-pills"
            role="group"
            aria-label="Type filter"
          >
            {["all", "manual", "continuous", "scheduled", "snapshot"].map(
              (t) => (
                <button
                  key={t}
                  type="button"
                  className={`oc-pill oc-pill--sm ${typeFilter === t ? "active" : ""}`}
                  onClick={() => setTypeFilter(t)}
                  data-testid={`filter-type-${t}`}
                >
                  {t === "manual" ? "RECORDING" : t.toUpperCase()}
                </button>
              ),
            )}
          </div>

          {/* Protected Only Toggle */}
          <button
            type="button"
            className={`oc-pill oc-pill--sm ${protectedOnly ? "active oc-pill--warn" : ""}`}
            onClick={() => setProtectedOnly(!protectedOnly)}
            data-testid="filter-protected-btn"
            style={{ display: "flex", alignItems: "center", gap: 5 }}
          >
            <Icon name={protectedOnly ? "lock" : "unlock"} size={13} />
            <span>PROTECTED ONLY</span>
          </button>

          {/* Sort Selector */}
          <select
            className="oc-select oc-select--sm"
            value={sortBy}
            onChange={(e) => setSortBy(e.target.value as SortField)}
            data-testid="library-sort-select"
          >
            <option value="date_desc">Newest First</option>
            <option value="date_asc">Oldest First</option>
            <option value="duration_desc">Longest Duration</option>
            <option value="duration_asc">Shortest Duration</option>
            <option value="size_desc">Largest Size</option>
            <option value="size_asc">Smallest Size</option>
          </select>

          {/* Batch Selection Button */}
          {filteredClips.length > 0 && (
            <button
              type="button"
              className={`oc-btn oc-btn--sm ${selectedClipIds.size > 0 ? "oc-btn--primary" : "oc-btn--outline"}`}
              onClick={selectAllFiltered}
              data-testid="select-all-btn"
              style={{ display: "flex", alignItems: "center", gap: 6 }}
            >
              <Icon name="check" size={13} />
              <span>
                {selectedClipIds.size === filteredClips.length &&
                filteredClips.length > 0
                  ? "Deselect All"
                  : selectedClipIds.size > 0
                    ? `Selected (${selectedClipIds.size})`
                    : "Select All"}
              </span>
            </button>
          )}

          {/* View Mode Toggle (Grid vs Table) */}
          <div className="oc-btn-group">
            <button
              type="button"
              className={`oc-btn oc-btn--sm ${viewMode === "grid" ? "oc-btn--primary" : "oc-btn--ghost"}`}
              onClick={() => setViewMode("grid")}
              title="Grid View"
              aria-label="Grid View"
              data-testid="view-mode-grid"
            >
              ⊞
            </button>
            <button
              type="button"
              className={`oc-btn oc-btn--sm ${viewMode === "table" ? "oc-btn--primary" : "oc-btn--ghost"}`}
              onClick={() => setViewMode("table")}
              title="Table View"
              aria-label="Table View"
              data-testid="view-mode-table"
            >
              ☰
            </button>
          </div>

          {/* Refresh */}
          <button
            type="button"
            className="oc-btn oc-btn--ghost oc-btn--sm"
            onClick={fetchClips}
            title="Refresh Clips"
          >
            ↻
          </button>
        </div>
      </div>

      {/* Main Content Area */}
      {error && (
        <div
          className="oc-alert oc-alert--danger"
          style={{ margin: "16px 24px 0" }}
        >
          {error}
        </div>
      )}

      {isLoading ? (
        <div className="oc-library-empty" style={{ padding: "80px 0" }}>
          <div className="oc-spinner" />
          <p style={{ marginTop: 16, color: "var(--oc-text-3)" }}>
            Loading clip library...
          </p>
        </div>
      ) : filteredClips.length === 0 ? (
        <div className="oc-library-empty" data-testid="library-empty-state">
          <Icon
            name="clips"
            size={48}
            style={{ opacity: 0.3, marginBottom: 12 }}
          />
          <h3>No clips found</h3>
          <p style={{ color: "var(--oc-text-muted)", maxWidth: 400 }}>
            {clips.length === 0
              ? "No recordings have been indexed yet. Start a manual recording or set up a schedule to generate clips."
              : "No clips matched your active filter criteria. Try adjusting your search or clearing filters."}
          </p>
          {(searchQuery ||
            cameraFilter !== "all" ||
            typeFilter !== "all" ||
            protectedOnly) && (
            <button
              type="button"
              className="oc-btn oc-btn--secondary oc-btn--sm"
              style={{ marginTop: 16 }}
              onClick={() => {
                setSearchQuery("");
                setCameraFilter("all");
                setTypeFilter("all");
                setProtectedOnly(false);
              }}
            >
              Clear All Filters
            </button>
          )}
        </div>
      ) : viewMode === "grid" ? (
        /* GRID VIEW */
        <div className="oc-library-grid" data-testid="clip-grid">
          {filteredClips.map((clip) => {
            const camName = cameraMap.get(clip.stream_id) || clip.stream_id;
            const title =
              clip.name ||
              `${camName} - ${clip.type === "manual" ? "RECORDING" : clip.type.toUpperCase()}`;
            const dateStr = formatDateTime(clip.start_time);
            const isImage = clip.type === "snapshot";

            return (
              <div
                key={clip.id}
                className={`oc-clip-card ${clip.protected ? "is-protected" : ""}`}
                data-testid={`clip-card-${clip.id}`}
              >
                {/* Card Thumbnail / Preview */}
                <div
                  className="oc-clip-card__thumb"
                  data-testid={`thumb-${clip.id}`}
                  onClick={() => setPlayingClip(clip)}
                >
                  <div className="oc-clip-card__thumb-placeholder">
                    <Icon name={isImage ? "camera" : "play"} size={28} />
                  </div>

                  {/* Badges Over Thumbnail */}
                  <div className="oc-clip-card__badge-top">
                    <div
                      style={{ display: "flex", alignItems: "center", gap: 6 }}
                    >
                      <input
                        type="checkbox"
                        checked={selectedClipIds.has(clip.id)}
                        onChange={(e) => toggleSelectClip(clip.id, e)}
                        onClick={(e) => e.stopPropagation()}
                        className="oc-clip-checkbox"
                        data-testid={`select-clip-${clip.id}`}
                        aria-label={`Select clip ${title}`}
                      />
                      <span className="oc-pill oc-pill--xs">
                        {clip.type === "manual"
                          ? "RECORDING"
                          : clip.type.toUpperCase()}
                      </span>
                    </div>
                    <button
                      type="button"
                      className={`oc-btn-lock ${clip.protected ? "is-locked" : ""}`}
                      onClick={(e) => handleToggleProtection(clip, e)}
                      title={
                        clip.protected
                          ? "Protected from retention purge (Click to unlock)"
                          : "Not protected (Click to lock)"
                      }
                      aria-label={clip.protected ? "Unlock clip" : "Lock clip"}
                      data-testid={`lock-btn-${clip.id}`}
                    >
                      <Icon
                        name={clip.protected ? "lock" : "unlock"}
                        size={13}
                      />
                    </button>
                  </div>

                  <div className="oc-clip-card__badge-bottom">
                    <span>{formatDuration(getClipDurationSec(clip))}</span>
                    <span>{formatFileSize(clip.size_bytes)}</span>
                  </div>
                </div>

                {/* Card Info */}
                <div className="oc-clip-card__body">
                  <div className="oc-clip-card__title" title={title}>
                    {title}
                  </div>
                  <div className="oc-clip-card__meta">
                    <span className="oc-clip-card__camera">{camName}</span>
                    <span className="oc-clip-card__date">{dateStr}</span>
                  </div>

                  {clip.notes && (
                    <div className="oc-clip-card__notes" title={clip.notes}>
                      {clip.notes}
                    </div>
                  )}

                  {clip.tags && clip.tags.length > 0 && (
                    <div className="oc-clip-card__tags">
                      {clip.tags.slice(0, 3).map((tag) => (
                        <span key={tag} className="oc-clip-card__tag">
                          #{tag}
                        </span>
                      ))}
                      {clip.tags.length > 3 && (
                        <span className="oc-clip-card__tag">
                          +{clip.tags.length - 3}
                        </span>
                      )}
                    </div>
                  )}
                </div>

                {/* Card Action Footer */}
                <div
                  className="oc-clip-card__actions"
                  onClick={(e) => e.stopPropagation()}
                >
                  <button
                    type="button"
                    className="oc-btn oc-btn--ghost oc-btn--xs"
                    onClick={() => setPlayingClip(clip)}
                    title="Play Preview"
                    data-testid={`play-btn-${clip.id}`}
                  >
                    <Icon name="play" size={13} />
                  </button>

                  {onDispatchIntent && (
                    <button
                      type="button"
                      className="oc-btn oc-btn--ghost oc-btn--xs"
                      onClick={() =>
                        onDispatchIntent({
                          type: "NAVIGATE_TIMELINE",
                          cameraId: clip.stream_id,
                          timestamp: clip.start_time,
                        })
                      }
                      title="View on Timeline"
                    >
                      <Icon name="timeline" size={13} />
                    </button>
                  )}

                  <a
                    href={clipDownloadUrl(clip.id)}
                    download={clip.name ? `${clip.name}.mp4` : undefined}
                    className="oc-btn oc-btn--ghost oc-btn--xs"
                    title="Download Clip"
                  >
                    <Icon name="download" size={13} />
                  </a>

                  <button
                    type="button"
                    className="oc-btn oc-btn--ghost oc-btn--xs"
                    onClick={() => setEditingClip(clip)}
                    title="Edit Metadata & Tags"
                    data-testid={`edit-btn-${clip.id}`}
                  >
                    <Icon name="edit" size={13} />
                  </button>

                  <button
                    type="button"
                    className="oc-btn oc-btn--ghost oc-btn--xs oc-btn--danger-hover"
                    onClick={() => setDeletingClip(clip)}
                    title="Delete Clip"
                    data-testid={`delete-btn-${clip.id}`}
                  >
                    <Icon name="trash" size={13} />
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      ) : (
        /* TABLE VIEW */
        <div className="oc-library-table-container" data-testid="clip-table">
          <table className="oc-library-table">
            <thead>
              <tr>
                <th style={{ width: 36 }}>
                  <input
                    type="checkbox"
                    checked={
                      filteredClips.length > 0 &&
                      selectedClipIds.size === filteredClips.length
                    }
                    onChange={selectAllFiltered}
                    data-testid="table-select-all"
                    aria-label="Select all clips"
                    className="oc-clip-checkbox"
                  />
                </th>
                <th style={{ width: 40 }}>Lock</th>
                <th>Title / ID</th>
                <th>Camera</th>
                <th>Type</th>
                <th>Recorded Time</th>
                <th>Duration</th>
                <th>Size</th>
                <th style={{ textAlign: "right" }}>Actions</th>
              </tr>
            </thead>
            <tbody>
              {filteredClips.map((clip) => {
                const camName = cameraMap.get(clip.stream_id) || clip.stream_id;
                const title = clip.name || clip.id;
                const dateStr = new Date(clip.start_time).toLocaleString();

                return (
                  <tr
                    key={clip.id}
                    className={clip.protected ? "is-protected" : ""}
                    data-testid={`clip-row-${clip.id}`}
                  >
                    <td
                      onClick={(e) => e.stopPropagation()}
                      style={{ width: 36 }}
                    >
                      <input
                        type="checkbox"
                        checked={selectedClipIds.has(clip.id)}
                        onChange={(e) => toggleSelectClip(clip.id, e)}
                        data-testid={`select-clip-${clip.id}`}
                        aria-label={`Select clip ${title}`}
                        className="oc-clip-checkbox"
                      />
                    </td>
                    <td>
                      <button
                        type="button"
                        className={`oc-btn-lock ${clip.protected ? "is-locked" : ""}`}
                        onClick={() => handleToggleProtection(clip)}
                        title={
                          clip.protected
                            ? "Protected (Click to unlock)"
                            : "Not protected (Click to lock)"
                        }
                        aria-label={
                          clip.protected ? "Unlock clip" : "Lock clip"
                        }
                      >
                        <Icon
                          name={clip.protected ? "lock" : "unlock"}
                          size={13}
                        />
                      </button>
                    </td>
                    <td>
                      <div
                        className="oc-table-clip-title"
                        style={{
                          fontWeight: 600,
                          cursor: "pointer",
                          color: "var(--oc-text)",
                        }}
                        onClick={() => setPlayingClip(clip)}
                      >
                        {title}
                      </div>
                      {clip.notes && (
                        <div
                          style={{
                            fontSize: 11,
                            color: "var(--oc-text-3)",
                            marginTop: 2,
                          }}
                        >
                          {clip.notes}
                        </div>
                      )}
                    </td>
                    <td>{camName}</td>
                    <td>
                      <span className="oc-pill oc-pill--xs">
                        {clip.type === "manual"
                          ? "RECORDING"
                          : clip.type.toUpperCase()}
                      </span>
                    </td>
                    <td
                      style={{
                        fontFamily: "var(--oc-font-mono)",
                        fontSize: 12,
                      }}
                    >
                      {dateStr}
                    </td>
                    <td>{formatDuration(getClipDurationSec(clip))}</td>
                    <td>{formatFileSize(clip.size_bytes)}</td>
                    <td style={{ textAlign: "right" }}>
                      <div style={{ display: "inline-flex", gap: 4 }}>
                        <button
                          type="button"
                          className="oc-btn oc-btn--ghost oc-btn--xs"
                          onClick={() => setPlayingClip(clip)}
                          title="Play"
                        >
                          <Icon name="play" size={13} />
                        </button>
                        {onDispatchIntent && (
                          <button
                            type="button"
                            className="oc-btn oc-btn--ghost oc-btn--xs"
                            onClick={() =>
                              onDispatchIntent({
                                type: "NAVIGATE_TIMELINE",
                                cameraId: clip.stream_id,
                                timestamp: clip.start_time,
                              })
                            }
                            title="Timeline"
                          >
                            <Icon name="timeline" size={13} />
                          </button>
                        )}
                        <a
                          href={clipDownloadUrl(clip.id)}
                          download={clip.name ? `${clip.name}.mp4` : undefined}
                          className="oc-btn oc-btn--ghost oc-btn--xs"
                          title="Download"
                        >
                          <Icon name="download" size={13} />
                        </a>
                        <button
                          type="button"
                          className="oc-btn oc-btn--ghost oc-btn--xs"
                          onClick={() => setEditingClip(clip)}
                          title="Edit"
                        >
                          <Icon name="edit" size={13} />
                        </button>
                        <button
                          type="button"
                          className="oc-btn oc-btn--ghost oc-btn--xs oc-btn--danger-hover"
                          onClick={() => setDeletingClip(clip)}
                          title="Delete"
                        >
                          <Icon name="trash" size={13} />
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {/* Video Player Modal */}
      {playingClip && (
        <ClipPlayerModal
          clip={playingClip}
          cameraName={
            cameraMap.get(playingClip.stream_id) || playingClip.stream_id
          }
          onClose={() => setPlayingClip(null)}
          onNavigateTimeline={
            onDispatchIntent
              ? (cameraId, timestamp) =>
                  onDispatchIntent({
                    type: "NAVIGATE_TIMELINE",
                    cameraId,
                    timestamp,
                  })
              : undefined
          }
        />
      )}

      {/* Edit Metadata Modal */}
      {editingClip && (
        <ClipEditModal
          clip={editingClip}
          cameraName={
            cameraMap.get(editingClip.stream_id) || editingClip.stream_id
          }
          onSave={handleSaveMetadata}
          onClose={() => setEditingClip(null)}
        />
      )}

      {/* Floating Batch Action Bar */}
      {selectedClipIds.size > 0 && (
        <div className="oc-floating-batch-bar" data-testid="floating-batch-bar">
          <div className="oc-floating-batch-bar__info">
            <span className="oc-floating-batch-bar__count">
              {selectedClipIds.size} clip{selectedClipIds.size > 1 ? "s" : ""}{" "}
              selected
            </span>
            <button
              type="button"
              className="oc-btn oc-btn--ghost oc-btn--xs"
              onClick={clearSelection}
              data-testid="batch-clear-btn"
            >
              Clear
            </button>
          </div>

          <div className="oc-floating-batch-bar__actions">
            <button
              type="button"
              className="oc-btn oc-btn--primary oc-btn--sm"
              onClick={handleBatchDownload}
              disabled={isBatchProcessing}
              data-testid="batch-download-btn"
              style={{ display: "flex", alignItems: "center", gap: 6 }}
            >
              <Icon name="download" size={13} />
              <span>
                {isBatchProcessing ? "Generating ZIP..." : "Download ZIP"}
              </span>
            </button>

            <button
              type="button"
              className="oc-btn oc-btn--secondary oc-btn--sm"
              onClick={() => handleBatchProtect(true)}
              disabled={isBatchProcessing}
              data-testid="batch-protect-btn"
              style={{ display: "flex", alignItems: "center", gap: 6 }}
            >
              <Icon name="lock" size={13} />
              <span>Protect</span>
            </button>

            <button
              type="button"
              className="oc-btn oc-btn--secondary oc-btn--sm"
              onClick={() => handleBatchProtect(false)}
              disabled={isBatchProcessing}
              data-testid="batch-unprotect-btn"
              style={{ display: "flex", alignItems: "center", gap: 6 }}
            >
              <Icon name="unlock" size={13} />
              <span>Unprotect</span>
            </button>

            <button
              type="button"
              className="oc-btn oc-btn--danger oc-btn--sm"
              onClick={handleBatchDelete}
              disabled={isBatchProcessing}
              data-testid="batch-delete-btn"
              style={{ display: "flex", alignItems: "center", gap: 6 }}
            >
              <Icon name="trash" size={13} />
              <span>Delete</span>
            </button>
          </div>
        </div>
      )}

      {/* Delete Confirmation Modal */}
      {deletingClip && (
        <div
          className="oc-scrim"
          role="dialog"
          aria-modal="true"
          onClick={() => !isDeleting && setDeletingClip(null)}
        >
          <div
            className="oc-modal"
            onClick={(e) => e.stopPropagation()}
            style={{ maxWidth: 420 }}
            data-testid="delete-clip-modal"
          >
            <div className="oc-modal__head">
              <div
                className="oc-modal__title"
                style={{ display: "flex", alignItems: "center", gap: 8 }}
              >
                <Icon name="trash" size={16} />
                <span>DELETE CLIP</span>
              </div>
              <button
                type="button"
                className="oc-btn oc-btn--ghost oc-btn--xs"
                onClick={() => setDeletingClip(null)}
                disabled={isDeleting}
              >
                ✕
              </button>
            </div>
            <div className="oc-modal__body">
              <p style={{ margin: 0 }}>
                Are you sure you want to permanently delete{" "}
                <strong>{deletingClip.name || deletingClip.id}</strong>?
              </p>
              <p
                style={{
                  fontSize: 12,
                  color: "var(--oc-text-muted)",
                  marginTop: 8,
                }}
              >
                This will delete the file from the disk and remove it from the
                catalogue. This action cannot be undone.
              </p>
            </div>
            <div
              className="oc-modal__actions"
              style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}
            >
              <button
                type="button"
                className="oc-btn oc-btn--ghost oc-btn--sm"
                onClick={() => setDeletingClip(null)}
                disabled={isDeleting}
              >
                Cancel
              </button>
              <button
                type="button"
                className="oc-btn oc-btn--danger oc-btn--sm"
                onClick={handleConfirmDelete}
                disabled={isDeleting}
                data-testid="confirm-delete-clip-btn"
              >
                {isDeleting ? "Deleting..." : "Delete Permanently"}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
