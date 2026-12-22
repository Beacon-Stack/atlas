import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "./client";

export type JunkKind = "text" | "sample" | "archive" | "image";

/** One file of clutter beside a title. */
export interface JunkFile {
  file_id: string;
  path: string;
  /** Its path below the title's folder. */
  name: string;
  kind: JunkKind;
  size_bytes: number;
  /** It has another name somewhere: removing this one frees no space. */
  linked: boolean;
}

export interface CleanupList {
  app: string;
  /** Why nothing can be cleaned up beside this file; empty when it can. */
  why_not?: string;
  folder: string;
  files: JunkFile[];
}

/** The clutter beside a video, as Atlas has it on record. No app is asked. */
export const fetchCleanupList = (fileId: string) =>
  apiFetch<CleanupList>(`/files/${fileId}/cleanup`);

/** The same list, kept for a page that shows whether there is any. */
export function useCleanupList(fileId: string) {
  return useQuery({
    queryKey: ["files", fileId, "cleanup"],
    queryFn: () => fetchCleanupList(fileId),
  });
}

export interface CleanupResult {
  app: string;
  /** Files the app moved to its recycle bin. */
  files: number;
  bytes: number;
  failed: { path: string; reason: string }[];
}

/**
 * Asks the owning app to move the chosen clutter to its recycle bin.
 * Atlas removes nothing itself.
 */
export function useCleanup() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ fileId, fileIds }: { fileId: string; fileIds: string[] }) =>
      apiFetch<CleanupResult>(`/files/${fileId}/cleanup`, {
        method: "POST",
        body: JSON.stringify({ file_ids: fileIds }),
      }),
    onSettled: () => void qc.invalidateQueries({ queryKey: ["files"] }),
  });
}
