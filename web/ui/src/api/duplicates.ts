import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "./client";
import type { MediaFile } from "./files";

export type DuplicateKind = "title" | "identical";

export type KeeperReason =
  "tracked" | "resolution" | "hdr" | "bitrate" | "size" | "linked" | "first";

/** Mirrors duplicateMemberBody in internal/api/v1/duplicates.go. */
export interface DuplicateMember {
  file: MediaFile;
  /** Other names of this same file on disk. One file, not copies. */
  linked_paths: string[];
  keeper: boolean;
  reason?: KeeperReason;
}

export interface DuplicateGroup {
  kind: DuplicateKind;
  key: string;
  title: string;
  year?: number;
  season?: number;
  episode?: number;
  edition?: string;
  part?: number;
  members: DuplicateMember[];
  /** What removing every copy but the keeper would free. */
  reclaimable_bytes: number;
  ignored: boolean;
}

export interface DuplicatesAnswer {
  groups: DuplicateGroup[];
  reclaimable_bytes: number;
}

export function useDuplicates(kind: DuplicateKind, includeIgnored: boolean) {
  return useQuery({
    queryKey: ["duplicates", kind, includeIgnored],
    queryFn: () =>
      apiFetch<DuplicatesAnswer>(
        `/duplicates?kind=${kind}${includeIgnored ? "&include_ignored=true" : ""}`,
      ),
  });
}

/** Hides a group, or shows it again. The files are not touched. */
export function useSetIgnored() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({
      group,
      ignored,
    }: {
      group: DuplicateGroup;
      ignored: boolean;
    }) =>
      ignored
        ? apiFetch<void>("/duplicates/ignore", {
            method: "POST",
            body: JSON.stringify({ kind: group.kind, key: group.key }),
          })
        : apiFetch<void>(
            `/duplicates/ignore?kind=${group.kind}&key=${encodeURIComponent(group.key)}`,
            { method: "DELETE" },
          ),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["duplicates"] }),
  });
}
