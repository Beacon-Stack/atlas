import { useState, type ReactNode } from "react";
import { APIError } from "@/api/client";
import {
  fetchCleanupList,
  useCleanup,
  type CleanupResult,
  type JunkFile,
} from "@/api/cleanup";
import { useRename, type RenameResult, type RenameScope } from "@/api/names";
import { useRenameDialog, type RenameQuestion } from "./RenameDialog";

/** What the last request came to. */
export interface Outcome {
  ok: boolean;
  text: string;
}

/** "Prism moved 3 files to its recycle bin." */
export function removedText(done: CleanupResult, app: string): string {
  const n = (k: number) => (k === 1 ? "1 file" : `${k} files`);
  const failed =
    done.failed.length > 0
      ? ` ${n(done.failed.length)} could not be moved: ${done.failed[0].reason}.`
      : "";
  return done.files === 0
    ? `${app} removed nothing.${failed}`
    : `${app} moved ${n(done.files)} to its recycle bin.${failed}`;
}

const reason = (err: unknown) =>
  (err instanceof APIError && err.detail) ||
  (err instanceof Error ? err.message : String(err));

/**
 * The whole of a clean-up, as the Names page and the file page both do
 * it: read the clutter beside the file, ask once with every name before
 * and after and every file to remove, then have the app remove what was
 * ticked and, after that, rename. Removal comes first because Atlas
 * names the files by the paths they have now, and a removal that fails
 * stops before anything is renamed.
 */
export function useRenameFlow(): {
  /**
   * question says what is renamed; one marked cleanupOnly renames
   * nothing and only removes clutter. renamed puts the app's
   * answer to a rename into words.
   */
  run: (req: {
    fileId: string;
    app: string;
    question: RenameQuestion;
    scope?: RenameScope;
    renamed: (done: RenameResult) => string;
  }) => Promise<void>;
  busy: boolean;
  outcome: Outcome | undefined;
  dialog: ReactNode;
} {
  const { ask, dialog } = useRenameDialog();
  const rename = useRename();
  const cleanup = useCleanup();
  const [busy, setBusy] = useState(false);
  const [outcome, setOutcome] = useState<Outcome>();

  const run: ReturnType<typeof useRenameFlow>["run"] = async ({
    fileId,
    app,
    question,
    scope,
    renamed,
  }) => {
    const renames = !question.cleanupOnly;
    setBusy(true);
    try {
      // Without the list the rename is still offered, as it was before
      // there was a clean-up.
      let junk: JunkFile[] = [];
      try {
        junk = (await fetchCleanupList(fileId)).files;
      } catch {
        junk = [];
      }
      if (!renames && junk.length === 0) {
        setOutcome({
          ok: true,
          text: "There is nothing to remove in this folder.",
        });
        return;
      }
      const ids = await ask({ ...question, junk, app });
      if (ids === null) return;
      setOutcome(undefined);

      const said: string[] = [];
      // A file the app could not move makes the whole a failure to
      // look at, whatever else went through.
      let trouble = false;
      if (ids.length > 0) {
        try {
          const done = await cleanup.mutateAsync({ fileId, fileIds: ids });
          said.push(removedText(done, app));
          trouble = done.failed.length > 0;
          // Nothing went at all: stop, as when the app refuses.
          if (done.files === 0) {
            setOutcome({
              ok: false,
              text: renames ? `${said[0]} Nothing was renamed.` : said[0],
            });
            return;
          }
        } catch (err) {
          setOutcome({
            ok: false,
            text: renames ? `${reason(err)} Nothing was renamed.` : reason(err),
          });
          return;
        }
      }
      if (renames) {
        try {
          said.push(renamed(await rename.mutateAsync({ fileId, scope })));
        } catch (err) {
          setOutcome({ ok: false, text: [...said, reason(err)].join(" ") });
          return;
        }
      }
      setOutcome({ ok: !trouble, text: said.join(" ") });
    } finally {
      setBusy(false);
    }
  };
  return { run, busy, outcome, dialog };
}
