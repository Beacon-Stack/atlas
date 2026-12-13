import type { MediaFile } from "@/api/files";
import { useMarkForRemoval, useRemovalRequests } from "@/api/removal";
import { appName } from "@/lib/removal";

const button = {
  height: 30,
  padding: "0 12px",
  fontSize: 13,
  borderRadius: 6,
  border: "1px solid var(--color-border-default)",
  background: "var(--color-bg-elevated)",
  color: "var(--color-text-primary)",
  cursor: "pointer",
} as const;

const text = {
  margin: 0,
  fontSize: 13,
  lineHeight: 1.5,
  color: "var(--color-text-secondary)",
} as const;

/**
 * Marks a file for removal in the app that owns its library. Atlas
 * removes nothing: the app shows the file on its Review page, and moves
 * it to its recycle bin only when a person confirms there. Once marked,
 * this shows what became of the request. A file the app does not track
 * gets no button: the app removes only files it has a record of.
 */
export default function MarkForRemoval({
  file,
  sourceName,
  keep,
  reason,
}: {
  file: MediaFile;
  /** The owning app, as Pulse names it. Without one there is no button. */
  sourceName: string | undefined;
  /** The copy that is kept, when the file is a duplicate. */
  keep?: MediaFile;
  reason?: "duplicate_title" | "duplicate_identical";
}) {
  const requests = useRemovalRequests();
  const mark = useMarkForRemoval();
  if (!sourceName || file.missing_since || file.owner_state === "untracked")
    return null;

  const app = appName(sourceName);
  const request = requests.data?.requests.find((r) => r.file_id === file.id);

  if (request?.status === "pending") {
    return (
      <div>
        <p style={text}>
          Marked for removal. It waits on the Review page of {app}, and is
          removed only when you confirm there.
        </p>
        {request.detail && (
          <p style={{ ...text, color: "var(--color-warning)" }}>
            {app} did not remove it: {request.detail}
          </p>
        )}
      </div>
    );
  }
  if (request?.status === "checking") {
    return (
      <p style={text}>
        Approved in {app}, which is now moving it to its recycle bin.
      </p>
    );
  }
  if (request?.status === "removed") {
    return (
      <p style={text}>
        Removed in {app}. It is in the recycle bin of {app} and can be put
        back from its Review page. The next scan takes it off this list.
      </p>
    );
  }

  return (
    <div>
      {request?.status === "dismissed" && (
        <p style={{ ...text, marginBottom: 6 }}>
          You kept this file when {app} asked.
        </p>
      )}
      <button
        type="button"
        style={button}
        disabled={mark.isPending}
        title={`Atlas removes nothing. ${app} shows the file on its Review page; it goes to the recycle bin of ${app} only when you confirm there.`}
        onClick={() =>
          mark.mutate({
            fileId: file.id,
            keepFileId: keep?.id,
            reason: keep ? reason : undefined,
          })
        }
      >
        Mark for removal in {app}
      </button>
      {mark.error && (
        <p role="alert" style={{ ...text, marginTop: 6, color: "var(--color-danger)" }}>
          Not marked:{" "}
          {mark.error instanceof Error ? mark.error.message : "request failed"}
        </p>
      )}
    </div>
  );
}
