import { useQuery } from "@tanstack/react-query";
import { apiFetch } from "./client";

/** Files that share one value. Mirrors spaceSliceBody in internal/api/v1/reports.go. */
export interface SpaceSlice {
  /** As stored ("2160p", "hevc"). Empty when not known. */
  value: string;
  files: number;
  bytes: number;
}

export interface SpaceAudio {
  codec: string;
  /** For DTS only: which DTS it is. */
  profile?: string;
  atmos: boolean;
  files: number;
  bytes: number;
}

export interface SpaceFolder {
  library_id: string;
  name: string;
  files: number;
  bytes: number;
}

/** Every list is ordered largest first. */
export interface SpaceReport {
  files: number;
  bytes: number;
  /** Names left out because they are another name of a counted file. */
  other_names: number;
  /** Every file, by library id. */
  libraries: SpaceSlice[];
  /** Every file, by class. */
  classes: SpaceSlice[];
  /** Videos: "tracked", "untracked", or "" when not compared yet. */
  owners: SpaceSlice[];
  resolutions: SpaceSlice[];
  video_codecs: SpaceSlice[];
  /** "sdr": read and found to have no HDR. */
  hdr: SpaceSlice[];
  containers: SpaceSlice[];
  audio: SpaceAudio[];
  /** The largest folders directly inside a library. */
  folders: SpaceFolder[];
}

export function useSpaceReport(libraryId: string) {
  return useQuery({
    queryKey: ["reports", "space", libraryId],
    queryFn: () =>
      apiFetch<SpaceReport>(
        `/reports/space${libraryId ? `?library_id=${encodeURIComponent(libraryId)}` : ""}`,
      ),
  });
}
