import { useQuery } from "@tanstack/react-query";
import { apiFetch } from "./client";

export type FindingKind =
  | "unreadable"
  | "zero_length"
  | "missing"
  | "record_without_file"
  | "leftovers";

/** One thing that needs a look. Mirrors findingBody in internal/api/v1/findings.go. */
export interface Finding {
  library_id: string;
  /**
   * The file to open: the file itself, or for leftovers a tracked video
   * in the folder, from whose page its app can be asked to clean up.
   */
  file_id?: string;
  /** The file's path; for leftovers the folder, relative to its library. */
  path: string;
  /** ffprobe's reason, since when a file is missing, or the title an app tracks. */
  detail?: string;
  /** 1, or for leftovers the files of clutter in the folder. */
  files: number;
  /** The file's size, or for leftovers what removing the clutter frees. */
  bytes: number;
}

export interface FindingGroup {
  kind: FindingKind;
  /** All findings of this kind; items carries the first 500. */
  total: number;
  items: Finding[];
}

export interface FindingsReport {
  total: number;
  /** Only kinds that have findings. */
  groups: FindingGroup[];
  /** Apps whose lost records could not be told from "not looked". */
  unsure: string[];
}

export function useFindings(libraryId: string) {
  return useQuery({
    queryKey: ["files", "findings", libraryId],
    queryFn: () =>
      apiFetch<FindingsReport>(
        `/findings${libraryId ? `?library_id=${encodeURIComponent(libraryId)}` : ""}`,
      ),
  });
}
