import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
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

  /** "": not read yet, or not a video. The fields below need "ok". */
  probe_state: "" | "ok" | "failed";
  probe_error?: string;
  container?: string;
  duration_ms?: number;
  /** Bits per second, whole file. */
  bitrate?: number;
  chapter_count?: number;
  video_codec?: string;
  width?: number;
  height?: number;
  resolution?: string;
  /** "dv", "hdr10" or "hlg". */
  hdr?: string;
  bit_depth?: number;
  fps?: number;
  /** The default audio track, or the first. */
  audio_codec?: string;
  audio_profile?: string;
  audio_channels?: number;
  atmos: boolean;
  audio_languages: string[];
  subtitle_languages: string[];
  audio_count: number;
  subtitle_count: number;

  /** "tracked": the owning app has a record for this path. "": not compared, or not a video. */
  owner_state: "" | "tracked" | "untracked";
  owner_title?: string;
  owner_year?: number;
  season?: number;
  episode?: number;
  episode_title?: string;
  /** The title read from the file or folder name. */
  parsed_title?: string;
  parsed_year?: number;
  edition?: string;
  part?: number;
}

/** One track of a file. Mirrors streamBody in internal/api/v1/files.go. */
export interface Stream {
  index: number;
  kind: "video" | "audio" | "subtitle";
  codec: string;
  profile?: string;
  language?: string;
  title?: string;
  default: boolean;
  forced: boolean;
  hearing_impaired: boolean;
  commentary: boolean;
  bitrate?: number;
  width?: number;
  height?: number;
  fps?: number;
  bit_depth?: number;
  hdr?: string;
  dv_profile?: number;
  channels?: number;
  channel_layout?: string;
  atmos: boolean;
  /** Subtitles: false for picture-based tracks. */
  text: boolean;
}

export interface FileDetail {
  file: MediaFile;
  /** Other names of this same file inside the libraries of the same app. */
  linked_paths: string[];
  streams: Stream[];
}

export interface Facet {
  value: string;
  files: number;
}

export interface Facets {
  resolutions: Facet[];
  video_codecs: Facet[];
  hdr: Facet[];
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
  resolution: string;
  videoCodec: string;
  /** "", "any", "none" or an HDR kind. */
  hdr: string;
  /** "", "tracked" or "untracked". */
  owner: string;
  sort: "path" | "name" | "size" | "duration" | "bitrate";
  order: "asc" | "desc";
}

export function filesPath(f: FileFilters, cursor?: string): string {
  const p = new URLSearchParams();
  if (f.libraryId) p.set("library_id", f.libraryId);
  if (f.fileClass) p.set("class", f.fileClass);
  if (f.query.trim()) p.set("q", f.query.trim());
  if (f.resolution) p.set("resolution", f.resolution);
  if (f.videoCodec) p.set("video_codec", f.videoCodec);
  if (f.hdr) p.set("hdr", f.hdr);
  if (f.owner) p.set("owner", f.owner);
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

export function useFile(id: string) {
  return useQuery({
    queryKey: ["file", id],
    queryFn: () => apiFetch<FileDetail>(`/files/${encodeURIComponent(id)}`),
    enabled: id !== "",
  });
}

/** Counts of videos by resolution, codec and HDR kind, for the filters. */
export function useFacets() {
  return useQuery({
    queryKey: ["files", "facets"],
    queryFn: () => apiFetch<Facets>("/files/facets"),
    staleTime: 60_000,
  });
}
