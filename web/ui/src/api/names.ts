import { useQuery } from "@tanstack/react-query";
import { apiFetch } from "./client";

/** A file its app would rename. Mirrors nameFileBody in internal/api/v1/names.go. */
export interface NameFile {
  file_id: string;
  library_id: string;
  source_id: string;
  path: string;
  /** The path the owning app would give the file. */
  new_path: string;
  title: string;
  year?: number;
  season?: number;
  episode?: number;
  /** Subtitle files the app would move with it. */
  extra_files: number;
  /** The file would move to another folder, not only get another name. */
  folder_changes: boolean;
  /** The new name is in use or wanted twice; the app would refuse. */
  name_taken: boolean;
}

export interface NameSource {
  id: string;
  name: string;
  kind: "tv" | "movies";
  /** When the app was last asked about all its titles. */
  checked_at?: string;
  /** Why the last round of asking did not complete. */
  error?: string;
  tracked: number;
  /** How many of its files it would rename. */
  files: number;
}

export interface NamesReport {
  sources: NameSource[];
  /** Ordered by path; at most the limit asked for. */
  files: NameFile[];
  total: number;
  /** Videos no app tracks; they are never in the list. */
  untracked_videos: number;
}

export function useNamesReport(libraryId: string, limit: number) {
  return useQuery({
    queryKey: ["reports", "names", libraryId, limit],
    queryFn: () => {
      const q = new URLSearchParams({ limit: String(limit) });
      if (libraryId) q.set("library_id", libraryId);
      return apiFetch<NamesReport>(`/reports/names?${q}`);
    },
  });
}
