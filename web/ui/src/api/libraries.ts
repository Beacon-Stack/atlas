import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "./client";

/** Mirrors sourceBody in internal/api/v1/sources.go. */
export interface Source {
  id: string;
  name: string;
  kind: "tv" | "movies";
  api_url: string;
  status: string;
  last_synced_at?: string;
  sync_error?: string;
  records_synced_at?: string;
  records_error?: string;
  /** Files the app tracks. */
  record_count: number;
  /** Of those, files Atlas did not find on disk. */
  records_without_file: number;
}

export interface SourcesAnswer {
  sources: Source[];
  last_sync_at?: string;
  last_sync_error?: string;
  pulse_enabled: boolean;
}

export type LibraryState =
  "unknown" | "ok" | "unreachable" | "empty" | "excluded";

/** Mirrors libraryBody in internal/api/v1/sources.go. */
export interface Library {
  id: string;
  source_id: string;
  source_name: string;
  kind: "tv" | "movies";
  name: string;
  root_path: string;
  state: LibraryState;
  state_detail?: string;
  /** Set while no app claims the library: its app stopped listing it, or left Pulse. */
  owner_problem?: "unlisted" | "source_gone";
  owner_missing_since?: string;
  /** A person chose to keep it in Atlas without an owner. */
  kept: boolean;
  /** No owner, and nobody has chosen yet. */
  needs_attention: boolean;
  /** What the last scan found; files it did not find are not counted. */
  file_count: number;
  video_count: number;
  total_bytes: number;
  last_scan_at?: string;
  /** Why the last scan recorded nothing, or held something back. */
  last_scan_error?: string;
  scanning: boolean;
  /** Files the running scan has seen so far. */
  scan_found: number;
  /** "files": listing the folder. "details": reading each video's tracks. */
  scan_stage?: "files" | "details" | "fingerprints";
  probe_done: number;
  probe_total: number;
  /** Files the owning app has a record for. */
  tracked_count: number;
  /** Videos it has no record for. */
  untracked_count: number;
  ownership_at?: string;
  /** Why the last comparison with the app could not be made. */
  ownership_error?: string;
  /** Folders inside the library that the last scan could not read. */
  unreadable_folders: UnreadableFolder[];
}

/** Mirrors unreadableFolderBody in internal/api/v1/sources.go. */
export interface UnreadableFolder {
  path: string;
  /** Why, such as "permission denied". */
  detail: string;
  since: string;
}

export function useSources() {
  return useQuery({
    queryKey: ["sources"],
    queryFn: () => apiFetch<SourcesAnswer>("/sources"),
    refetchInterval: 30_000,
  });
}

export function useLibraries() {
  return useQuery({
    queryKey: ["libraries"],
    queryFn: () => apiFetch<{ libraries: Library[] }>("/libraries"),
    // Follow a running scan closely; otherwise check now and then.
    refetchInterval: (q) =>
      q.state.data?.libraries.some((l) => l.scanning) ? 1_500 : 30_000,
  });
}

/** Starts a scan of every library. It runs in the background. */
export function useStartScan() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => apiFetch<void>("/scans", { method: "POST" }),
    onSuccess: () => {
      // The scan starts a moment after the request returns.
      setTimeout(
        () => void qc.invalidateQueries({ queryKey: ["libraries"] }),
        500,
      );
    },
  });
}

/** Asks Pulse and each app for their libraries now; resolves when done. */
export function useSyncSources() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () =>
      apiFetch<SourcesAnswer>("/sources/sync", { method: "POST" }),
    onSuccess: (data) => {
      qc.setQueryData(["sources"], data);
      void qc.invalidateQueries({ queryKey: ["libraries"] });
    },
  });
}

/** Keeps an ownerless library in Atlas and stops asking about it. */
export function useKeepLibrary() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      apiFetch<void>(`/libraries/${encodeURIComponent(id)}/keep`, {
        method: "POST",
      }),
    onSettled: () => void qc.invalidateQueries({ queryKey: ["libraries"] }),
  });
}

/** Removes an ownerless library from Atlas. No file on disk is touched. */
export function useRemoveLibrary() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      apiFetch<void>(`/libraries/${encodeURIComponent(id)}`, {
        method: "DELETE",
      }),
    onSettled: () => void qc.invalidateQueries({ queryKey: ["libraries"] }),
  });
}
