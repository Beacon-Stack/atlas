import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "./client";

/** What a rename may change: the file's name, its folder, or both. */
export type RenameScope = "both" | "folder" | "file";

/** One way a file can be renamed, and where it would then be. */
export interface NameChoice {
  scope: RenameScope;
  new_path: string;
}

/** A file its app would rename. Mirrors nameFileBody in internal/api/v1/names.go. */
export interface NameFile {
  file_id: string;
  library_id: string;
  source_id: string;
  /** The app's id for the movie or series. A rename covers every file with the same source and title. Empty in a list made before renames could be asked for. */
  title_id: string;
  path: string;
  /** The path the owning app would give the file. */
  new_path: string;
  title: string;
  year?: number;
  season?: number;
  episode?: number;
  /** Subtitle files the app would move with it. */
  extra_files: number;
  /** Subtitle files beside the video, named after it, that the app did not say it would move. */
  left_behind: number;
  /**
   * The ways the file can be renamed when its app can change the name
   * and the folder apart, widest first: three when both would change,
   * one when only one would. Empty for an app that renames one way only.
   */
  choices: NameChoice[];
  /** The file would move to another folder, not only get another name. */
  folder_changes: boolean;
  /** The new name is in use or wanted twice; the app would refuse. */
  name_taken: boolean;
  /**
   * Set when the new name is held by another file of the same title in
   * the same app: this file is a second copy, and renaming cannot help.
   */
  duplicate_of?: { file_id: string; path: string };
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

export interface RenameResult {
  /** The app that renamed, as Pulse names it. */
  app: string;
  /** Every file the app moved, subtitle files included. */
  files: { path: string; new_path: string }[];
  /** Folders the app renamed as a whole; everything inside moved with it. */
  folders: { path: string; new_path: string }[];
}

/**
 * Asks the owning app to rename the files of this file's title. Atlas
 * renames nothing itself. The list is read again whatever the answer:
 * a refusal can mean the list was corrected.
 */
export function useRename() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ fileId, scope }: { fileId: string; scope?: RenameScope }) =>
      apiFetch<RenameResult>(`/files/${fileId}/rename`, {
        method: "POST",
        body: JSON.stringify(scope ? { scope } : {}),
      }),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["reports", "names"] });
      void qc.invalidateQueries({ queryKey: ["files"] });
    },
  });
}
