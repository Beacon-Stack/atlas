import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "./client";

/** Mirrors removalBody in internal/api/v1/removal.go. */
export interface RemovalRequest {
  file_id: string;
  source_id: string;
  /** The app that was asked, as Pulse names it: "prism". */
  app: string;
  /**
   * pending: waits on the app's review list. checking: approved there, the
   * app is moving the file to its recycle bin. removed: it is in that bin.
   * dismissed: a person kept it.
   */
  status: "pending" | "checking" | "removed" | "dismissed";
  /** Why the app last left the file alone. */
  detail?: string;
  requested_at: string;
  checked_at: string;
}

/** Every file Atlas asked an app to review. */
export function useRemovalRequests() {
  return useQuery({
    queryKey: ["removal-requests"],
    queryFn: () =>
      apiFetch<{ requests: RemovalRequest[] }>("/removal-requests"),
    // The decision is made in the other app; look again now and then.
    refetchInterval: 30_000,
  });
}

interface MarkInput {
  fileId: string;
  /** The copy that is kept, when the file is a duplicate. */
  keepFileId?: string;
  reason?: "duplicate_title" | "duplicate_identical" | "other";
}

/** Asks the owning app to put a file on its review list. Removes nothing. */
export function useMarkForRemoval() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ fileId, keepFileId, reason }: MarkInput) =>
      apiFetch<RemovalRequest>(`/files/${fileId}/removal-request`, {
        method: "POST",
        body: JSON.stringify({ keep_file_id: keepFileId, reason }),
      }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["removal-requests"] }),
  });
}
