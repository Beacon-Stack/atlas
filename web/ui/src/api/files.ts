import { useInfiniteQuery } from "@tanstack/react-query";
import { apiFetch } from "./client";

export type FileClass =
  "video" | "sample" | "extra" | "subtitle" | "image" | "metadata" | "other";

/** Mirrors fileBody in internal/api/v1/files.go. */
export interface MediaFile {
  id: string;
  library_id: string;
  path: string;
  rel_path: string;
  dir: string;
  name: string;
  ext: string;
  class: FileClass;
  size_bytes: number;
  modified_at: string;
  /** More than 1: hardlinked, usually from the download folder. */
  link_count: number;
  first_seen_at: string;
  last_seen_at: string;
  /** Set when the last scan did not find the file. */
  missing_since?: string;
}

export interface FilesPage {
  files: MediaFile[];
  next_cursor?: string;
  total: number;
  total_bytes: number;
}

export interface FileFilters {
  libraryId: string;
  fileClass: FileClass | "";
  query: string;
  sort: "path" | "name" | "size";
  order: "asc" | "desc";
}

export function filesPath(f: FileFilters, cursor?: string): string {
  const p = new URLSearchParams();
  if (f.libraryId) p.set("library_id", f.libraryId);
  if (f.fileClass) p.set("class", f.fileClass);
  if (f.query.trim()) p.set("q", f.query.trim());
  p.set("sort", f.sort);
  p.set("order", f.order);
  p.set("limit", "100");
  if (cursor) p.set("cursor", cursor);
  return `/files?${p.toString()}`;
}

export function useFiles(f: FileFilters) {
  return useInfiniteQuery({
    queryKey: ["files", f],
    queryFn: ({ pageParam }) => apiFetch<FilesPage>(filesPath(f, pageParam)),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor,
  });
}
