import { useState } from "react";
import { Link } from "react-router-dom";
import { useCleanupList } from "@/api/cleanup";
import { useRenameFlow } from "@/components/useRenameFlow";
import type { MediaFile } from "@/api/files";
import { useNamesReport, type RenameScope } from "@/api/names";
import { nameChange } from "@/lib/names";
import { appName } from "@/lib/removal";
import {
  renamedText,
  renameQuestion,
  scopeLabel,
} from "@/pages/names/NamesPage";

const MOST = 5000; // the most the server returns

const control = {
  height: 30,
  padding: "0 12px",
  fontSize: 13,
  borderRadius: 6,
  border: "1px solid var(--color-border-default)",
  background: "var(--color-bg-elevated)",
  color: "var(--color-text-primary)",
} as const;

const text = {
  margin: 0,
  fontSize: 13,
  lineHeight: 1.5,
  color: "var(--color-text-secondary)",
  overflowWrap: "anywhere",
} as const;

/**
 * Asks the app that owns a file to rename it, as the Names page does.
 * Atlas renames nothing. The button is there only for a file its app
 * said it would rename; otherwise one line says why there is none.
 */
export default function RenameInApp({
  file,
  sourceName,
  libraryRoot = "",
}: {
  file: MediaFile;
  /** The owning app, as Pulse names it. */
  sourceName: string | undefined;
  libraryRoot?: string;
}) {
  const report = useNamesReport(file.library_id, MOST);
  const clutter = useCleanupList(file.id);
  // What the last request came to stays while the page is open.
  const { run, busy, outcome, dialog } = useRenameFlow();
  const [picked, setPicked] = useState<RenameScope>("both");

  if (!sourceName || file.missing_since) return null;
  const app = appName(sourceName);
  const result = outcome && (
    <p
      role={outcome.ok ? "status" : "alert"}
      style={{
        ...text,
        color: outcome.ok
          ? "var(--color-text-secondary)"
          : "var(--color-danger)",
      }}
    >
      {outcome.text}
    </p>
  );

  const r = report.data;
  const listed = r?.files.find((f) => f.file_id === file.id);
  const button = (label: string, onClick: () => void) => (
    <button
      type="button"
      style={{ ...control, cursor: busy ? "default" : "pointer" }}
      disabled={busy}
      onClick={onClick}
    >
      {label}
    </button>
  );
  // Clutter beside the file can go whether or not there is a rename.
  const junk = clutter.data?.files.length ?? 0;
  if (!listed) {
    if (file.owner_state === "untracked") {
      return (
        <p style={text}>
          {app} does not track this file, so it has no name to give it.
        </p>
      );
    }
    // "Nothing to rename" is said only when the app was asked and the
    // whole list is here.
    const source = r?.sources.find((s) => s.name === sourceName);
    const nameIsRight =
      r && source?.checked_at && !source.error && r.files.length >= r.total;
    if (!nameIsRight && junk === 0 && !result) return null;
    return (
      <div>
        {dialog}
        {nameIsRight && (
          <p style={text}>
            This file already has the name {app} gives it; there is nothing to
            rename.
          </p>
        )}
        {junk > 0 && (
          <>
            <p style={{ ...text, marginTop: nameIsRight ? 8 : 0 }}>
              Its folder holds {junk === 1 ? "1 file" : `${junk} files`} of
              clutter (release notes, samples, archives, images) that {app} can
              move to its recycle bin.
            </p>
            <div style={{ marginTop: 8 }}>
              {button(
                "Clean up folder",
                () =>
                  void run({
                    fileId: file.id,
                    app,
                    question: {
                      title: `Clean up in ${app}?`,
                      lead: `Nothing is renamed. ${app} removes only the files ticked below.`,
                      changes: [],
                      cleanupOnly: true,
                      notes: [`Atlas changes no file itself; ${app} does.`],
                      confirmLabel: "",
                    },
                    renamed: () => "",
                  }),
              )}
            </div>
          </>
        )}
        {result}
      </div>
    );
  }

  if (listed.duplicate_of) {
    return (
      <p style={text}>
        This is a second copy: {app} already has this title as{" "}
        <Link to={`/browse/${listed.duplicate_of.file_id}`}>
          {nameChange(listed.path, listed.duplicate_of.path, libraryRoot).to}
        </Link>
        , the name this file would get. There is nothing to rename. Remove the
        copy you do not want.
      </p>
    );
  }
  const choice =
    listed.choices.find((c) => c.scope === picked) ?? listed.choices[0];
  const scope = choice?.scope;
  const change = nameChange(
    listed.path,
    choice?.new_path ?? listed.new_path,
    libraryRoot,
  );
  const title = listed.year ? `${listed.title} (${listed.year})` : listed.title;

  const ask = () =>
    run({
      fileId: file.id,
      app,
      scope,
      question: renameQuestion(listed, r?.files ?? [], app, scope, libraryRoot),
      renamed: (done) => renamedText(done, app, title),
    });

  return (
    <div>
      {dialog}
      <p style={text}>
        {app} would name this{" "}
        <span style={{ color: "var(--color-text-primary)" }}>{change.to}</span>
        {listed.name_taken &&
          " (that name is taken, so it would be left as it is)"}
        . <Link to="/names">All names</Link>
      </p>
      <div style={{ display: "flex", flexWrap: "wrap", gap: 8, marginTop: 8 }}>
        {listed.choices.length > 1 && (
          <select
            aria-label="What to rename"
            value={scope}
            onChange={(e) => setPicked(e.target.value as RenameScope)}
            style={control}
          >
            {listed.choices.map((c) => (
              <option key={c.scope} value={c.scope}>
                {scopeLabel[c.scope]}
              </option>
            ))}
          </select>
        )}
        {listed.title_id && button(`Rename in ${app}`, () => void ask())}
      </div>
      {result}
    </div>
  );
}
