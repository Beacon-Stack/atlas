import { useState } from "react";
import { Link } from "react-router-dom";
import { useRenameDialog } from "@/components/RenameDialog";
import { APIError } from "@/api/client";
import type { MediaFile } from "@/api/files";
import { useNamesReport, useRename, type RenameScope } from "@/api/names";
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
  const { ask: askFirst, dialog } = useRenameDialog();
  const rename = useRename();
  const [picked, setPicked] = useState<RenameScope>("both");
  // What the last rename came to; it stays while the page is open.
  const [outcome, setOutcome] = useState<{ ok: boolean; text: string }>();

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
  if (!listed) {
    if (result) return result;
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
    if (r && source?.checked_at && !source.error && r.files.length >= r.total) {
      return (
        <p style={text}>
          This file already has the name {app} gives it; there is nothing to
          rename.
        </p>
      );
    }
    return null;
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

  const ask = async () => {
    const q = renameQuestion(listed, r?.files ?? [], app, scope, libraryRoot);
    if (!(await askFirst(q))) return;
    setOutcome(undefined);
    rename.mutate(
      { fileId: file.id, scope },
      {
        onSuccess: (done) =>
          setOutcome({ ok: true, text: renamedText(done, app, title) }),
        onError: (err) =>
          setOutcome({
            ok: false,
            text: (err instanceof APIError && err.detail) || err.message,
          }),
      },
    );
  };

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
        {listed.title_id && (
          <button
            type="button"
            style={{
              ...control,
              cursor: rename.isPending ? "default" : "pointer",
            }}
            disabled={rename.isPending}
            onClick={() => void ask()}
          >
            Rename in {app}
          </button>
        )}
      </div>
      {result}
    </div>
  );
}
