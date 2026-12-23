import { useState, type CSSProperties } from "react";
import { Link } from "react-router-dom";
import PageHeader from "@beacon-shared/PageHeader";
import type { RenameQuestion } from "@/components/RenameDialog";
import { useRenameFlow } from "@/components/useRenameFlow";
import TableScroll from "@beacon-shared/TableScroll";
import { card } from "@/lib/styles";
import { timeAgo } from "@/lib/utils";
import { nameChange, renameChanges } from "@/lib/names";
import { useRowLink } from "@/lib/rowLink";
import StatusPill from "@/components/StatusPill";
import { useLibraries, type Library } from "@/api/libraries";
import {
  useNamesReport,
  type NameFile,
  type NameSource,
  type RenameScope,
} from "@/api/names";

const PAGE = 500;
const MOST = 5000; // the most the server returns

const control: CSSProperties = {
  height: 32,
  padding: "0 10px",
  fontSize: 13,
  borderRadius: 6,
  border: "1px solid var(--color-border-default)",
  background: "var(--color-bg-elevated)",
  color: "var(--color-text-primary)",
};

const td: CSSProperties = {
  padding: "8px 12px",
  fontSize: 13,
  borderTop: "1px solid var(--color-border-subtle)",
  verticalAlign: "top",
  overflowWrap: "anywhere",
};

const th: CSSProperties = {
  padding: "8px 12px",
  fontSize: 12,
  fontWeight: 500,
  textAlign: "left",
  color: "var(--color-text-muted)",
};

const muted: CSSProperties = {
  marginTop: 2,
  fontSize: 12,
  color: "var(--color-text-muted)",
};

const appName = (name: string) =>
  name ? name.charAt(0).toUpperCase() + name.slice(1) : "The app";

/** "Heat (1995)", "The Wire · S01E02". */
export function fileTitle(f: NameFile): string {
  const two = (n: number) => String(n).padStart(2, "0");
  if (f.season !== undefined && f.episode !== undefined) {
    return `${f.title} · S${two(f.season)}E${two(f.episode)}`;
  }
  return f.year ? `${f.title} (${f.year})` : f.title;
}

const fileTitleOnly = (f: NameFile) =>
  f.year ? `${f.title} (${f.year})` : f.title;

/** "Prism renamed the folder and 1 file of Heat (1995)." */
export function renamedText(
  done: { files: unknown[]; folders: unknown[] },
  app: string,
  title: string,
): string {
  const n = done.files.length;
  const files = n === 1 ? "1 file" : `${n} files`;
  if (done.folders.length > 0) {
    // With only the folder renamed, the files in it are where they
    // were, under their own names.
    return scopeMovedOnlyFolder(done)
      ? `${app} renamed the folder of ${title}. The files in it kept their names.`
      : `${app} renamed the folder and ${files} of ${title}.`;
  }
  return n === 0
    ? `${app} renamed nothing.`
    : `${app} renamed ${files} of ${title}.`;
}

function scopeMovedOnlyFolder(done: { files: unknown[] }): boolean {
  const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  return (done.files as { path: string; new_path: string }[]).every(
    (f) => base(f.path) === base(f.new_path),
  );
}

/** One line on how an app's list stands. */
export function sourceLine(s: NameSource): string {
  const app = appName(s.name);
  if (!s.checked_at) {
    return s.error
      ? `${app} has not been asked yet: ${s.error}.`
      : `${app} has not been asked yet. It is asked after each scan.`;
  }
  const count =
    s.files === 0
      ? `${app} would rename none of its ${s.tracked} files.`
      : `${app} would rename ${s.files} of its ${s.tracked} files.`;
  return s.error
    ? `${count} That is from ${timeAgo(s.checked_at)}; since then ${s.error}.`
    : `${count} Asked ${timeAgo(s.checked_at)}.`;
}

export const scopeLabel: Record<RenameScope, string> = {
  both: "File and folder",
  folder: "Folder only",
  file: "File only",
};

/**
 * What a person agrees to before an app renames. The apps rename by
 * title, so it names every file of the title that is in the list. scope
 * is the choice made on the row, for an app that offers one. Folders in
 * the answer are relative to libraryRoot.
 */
export function renameQuestion(
  file: NameFile,
  all: NameFile[],
  app: string,
  scope?: RenameScope,
  libraryRoot = "",
): RenameQuestion & { message: string } {
  const title = all.filter(
    (f) => f.source_id === file.source_id && f.title_id === file.title_id,
  );
  const n = Math.max(title.length, 1);
  const name = file.year ? `${file.title} (${file.year})` : file.title;
  const many = n > 1 ? ` This goes for all ${n} listed files of it.` : "";
  const parts: string[] = [];
  if (scope === "both") {
    parts.push(
      `${app} will rename the file and the folder of ${name} to the names shown.${many}`,
    );
  } else if (scope === "folder") {
    parts.push(
      `${app} will rename the folder of ${name} to the name shown. The file keeps its name.${many}`,
    );
  } else if (scope === "file") {
    parts.push(
      `${app} will rename the file of ${name} to the name shown. It stays in the folder it is in.${many}`,
    );
  } else {
    parts.push(
      n === 1
        ? `${app} will rename 1 file of ${name} to the name shown.`
        : `${app} will rename ${n} files of ${name} to the names shown: it renames a whole title at once.`,
    );
  }
  if (scope === "both" || scope === "folder") {
    parts.push(
      "Everything in the folder moves with it. A folder that also holds another title is left as it is.",
    );
  }
  // A subtitle loses its match only when the video's own name changes.
  const left =
    scope === "folder" ? 0 : title.reduce((sum, f) => sum + f.left_behind, 0);
  if (left > 0) {
    parts.push(
      left === 1
        ? `1 subtitle file beside the video may not be renamed with it. It is not deleted, but a player stops matching it to the video until you give it the same new name.`
        : `${left} subtitle files beside the videos may not be renamed with them. They are not deleted, but a player stops matching them to the videos until you give them the same new names.`,
    );
  }
  if (title.some((f) => f.name_taken)) {
    parts.push("A file whose new name is taken is left as it is.");
  }
  parts.push(`Atlas changes no file itself; ${app} does.`);
  const label: Record<RenameScope, string> = {
    both: "Rename file and folder",
    folder: "Rename folder",
    file: "Rename file",
  };
  // Where each file of the title ends up with this choice. A file
  // that has choices but not this one is not changed by it.
  const moves = title.flatMap((f) => {
    const to =
      f.choices.length === 0 || !scope
        ? f.new_path
        : f.choices.find((c) => c.scope === scope)?.new_path;
    return to && !f.name_taken ? [{ path: f.path, new_path: to }] : [];
  });
  return {
    title: `Rename in ${app}?`,
    message: parts.join(" "),
    lead: parts[0],
    notes: parts.slice(1),
    changes: renameChanges(moves, libraryRoot),
    confirmLabel: scope
      ? label[scope]
      : n === 1
        ? "Rename 1 file"
        : `Rename ${n} files`,
  };
}

function FileRow({
  file,
  library,
  onRename,
  busy,
}: {
  file: NameFile;
  library?: Library;
  onRename: (file: NameFile, scope?: RenameScope) => void;
  /** A rename is being asked for; one at a time. */
  busy: boolean;
}) {
  // The widest choice first; the row shows where the chosen one leads.
  const [picked, setPicked] = useState<RenameScope>("both");
  const choice =
    file.choices.find((c) => c.scope === picked) ?? file.choices[0];
  const scope = choice?.scope;
  const newPath = choice?.new_path ?? file.new_path;
  const dirOf = (p: string) => p.slice(0, p.lastIndexOf("/"));
  const folderChanges = choice
    ? dirOf(newPath) !== dirOf(file.path)
    : file.folder_changes;
  const change = nameChange(file.path, newPath, library?.root_path ?? "");
  const row = useRowLink(`/browse/${file.file_id}`);
  return (
    <tr {...row}>
      <td style={{ ...td, minWidth: 180 }}>
        <Link
          to={`/browse/${file.file_id}`}
          style={{ color: "var(--color-text-primary)", textDecoration: "none" }}
        >
          {fileTitle(file)}
        </Link>
        <div style={muted}>
          {[library?.name, change.folder].filter(Boolean).join(" / ")}
        </div>
      </td>
      <td
        style={{ ...td, minWidth: 260, color: "var(--color-text-secondary)" }}
      >
        {change.from}
      </td>
      <td style={{ ...td, minWidth: 260 }}>
        {change.to}
        <div
          style={{ display: "flex", flexWrap: "wrap", gap: 6, marginTop: 4 }}
        >
          {file.duplicate_of && (
            <span title="Its app already has this title under this very name, in another file. This one is a second copy, so there is nothing to rename: remove the copy you do not want.">
              <StatusPill tone="warn">Duplicate</StatusPill>
            </span>
          )}
          {file.name_taken && !file.duplicate_of && (
            <span title="A file already has this name, or another file in this list would get it too. The app does not overwrite, so it would leave this file as it is.">
              <StatusPill tone="warn">Name is taken</StatusPill>
            </span>
          )}
          {folderChanges && (
            <StatusPill tone="idle">Moves to another folder</StatusPill>
          )}
          {file.left_behind > 0 && scope !== "folder" && (
            <span title="Nothing is deleted. These sit beside the video and share its name. The app did not say it would rename them too, so they may keep the old name. A player then stops matching them to the video until you give them the same new name.">
              <StatusPill tone="warn">
                {file.left_behind === 1
                  ? "1 subtitle file may not be renamed"
                  : `${file.left_behind} subtitle files may not be renamed`}
              </StatusPill>
            </span>
          )}
          {file.extra_files > 0 && (
            <StatusPill tone="idle">
              {file.extra_files === 1
                ? "1 subtitle file moves with it"
                : `${file.extra_files} subtitle files move with it`}
            </StatusPill>
          )}
        </div>
      </td>
      <td style={{ ...td, whiteSpace: "nowrap" }}>
        {file.title_id && !file.duplicate_of && file.choices.length > 1 && (
          <select
            aria-label={`What to rename for ${fileTitle(file)}`}
            value={scope}
            onClick={(e) => e.stopPropagation()}
            onChange={(e) => setPicked(e.target.value as RenameScope)}
            style={{ ...control, marginRight: 8 }}
          >
            {file.choices.map((c) => (
              <option key={c.scope} value={c.scope}>
                {scopeLabel[c.scope]}
              </option>
            ))}
          </select>
        )}
        {file.duplicate_of ? (
          <span style={{ display: "inline-flex", gap: 8 }}>
            <Link
              to={`/browse/${file.duplicate_of.file_id}`}
              onClick={(e) => e.stopPropagation()}
              style={{
                ...control,
                display: "inline-flex",
                alignItems: "center",
                textDecoration: "none",
              }}
            >
              See the other copy
            </Link>
            <Link
              to={`/browse/${file.file_id}`}
              onClick={(e) => e.stopPropagation()}
              style={{
                ...control,
                display: "inline-flex",
                alignItems: "center",
                textDecoration: "none",
              }}
            >
              Remove this copy
            </Link>
          </span>
        ) : file.title_id ? (
          <button
            type="button"
            style={{ ...control, cursor: busy ? "default" : "pointer" }}
            disabled={busy}
            onClick={(e) => {
              e.stopPropagation();
              onRename(file, scope);
            }}
          >
            Rename in {appName(library?.source_name ?? "")}
          </button>
        ) : (
          <span
            style={muted}
            title="This list was made before Atlas could ask for a rename. The next scan makes it again."
          >
            After the next scan
          </span>
        )}
      </td>
    </tr>
  );
}

export default function NamesPage() {
  const libraries = useLibraries();
  const [libraryId, setLibraryId] = useState("");
  const [limit, setLimit] = useState(PAGE);
  const report = useNamesReport(libraryId, limit);

  // What the last request came to. It stays until the next one: a
  // refusal says which files may have been renamed all the same.
  const { run, busy, outcome, dialog } = useRenameFlow();

  const libs = libraries.data?.libraries ?? [];
  const r = report.data;

  const askRename = (file: NameFile, scope?: RenameScope) => {
    const lib = libs.find((l) => l.id === file.library_id);
    const app = appName(lib?.source_name ?? "");
    return run({
      fileId: file.file_id,
      app,
      scope,
      question: renameQuestion(
        file,
        r?.files ?? [],
        app,
        scope,
        lib?.root_path,
      ),
      renamed: (done) => renamedText(done, app, fileTitleOnly(file)),
    });
  };

  return (
    <div style={{ padding: 24, maxWidth: 1400 }}>
      {dialog}
      <PageHeader
        title="Names"
        description="Files whose names differ from the ones Pilot and Prism give the files they import now."
        action={
          <select
            aria-label="Library"
            value={libraryId}
            onChange={(e) => {
              setLibraryId(e.target.value);
              setLimit(PAGE);
            }}
            style={control}
          >
            <option value="">All libraries</option>
            {libs.map((l) => (
              <option key={l.id} value={l.id}>
                {l.name}
              </option>
            ))}
          </select>
        }
      />

      {report.isLoading && (
        <div className="skeleton" style={{ height: 120 }} aria-busy />
      )}
      {report.isError && (
        <div role="alert" style={{ ...card, color: "var(--color-danger)" }}>
          Could not load the names: {report.error.message}
        </div>
      )}

      {r && (
        <div style={{ ...card, marginBottom: 16, fontSize: 13 }}>
          <p style={{ margin: 0 }}>
            Each app was asked what it would rename, and changed no file. Atlas
            renames nothing itself: "Rename" asks the app to do it, for every
            file of that movie or series at once. Where the app can rename the
            file and its folder apart, choose which before you press it.
          </p>
          {r.sources.length === 0 && (
            <p style={{ ...muted, marginTop: 8 }}>
              No app is known yet, so there is nothing to compare.
            </p>
          )}
          {r.sources.map((s) => (
            <p
              key={s.id}
              style={{
                margin: "8px 0 0",
                color: s.error
                  ? "var(--color-warning)"
                  : "var(--color-text-secondary)",
              }}
            >
              {sourceLine(s)}
            </p>
          ))}
          {r.untracked_videos > 0 && (
            <p style={{ ...muted, marginTop: 8 }}>
              {r.untracked_videos === 1
                ? "1 video is in no app, so no app has a name for it. It is not listed here. "
                : `${r.untracked_videos} videos are in no app, so no app has a name for them. They are not listed here. `}
              <Link to="/browse?owner=untracked">See them in Browse</Link>
            </p>
          )}
        </div>
      )}

      {outcome && (
        <div
          role={outcome.ok ? "status" : "alert"}
          style={{
            ...card,
            marginBottom: 16,
            fontSize: 13,
            color: outcome.ok
              ? "var(--color-text-primary)"
              : "var(--color-danger)",
          }}
        >
          {outcome.text}
        </div>
      )}

      {r && r.total === 0 && r.sources.some((s) => s.checked_at) && (
        <div style={{ ...card, padding: 40, textAlign: "center" }}>
          <p style={{ margin: 0, fontSize: 14 }}>
            {libraryId
              ? "Every tracked file in this library has the name its app would give it."
              : "Every tracked file has the name its app would give it."}
          </p>
        </div>
      )}

      {r && r.total > 0 && (
        <div style={{ ...card, padding: 0 }}>
          <TableScroll>
            <table style={{ width: "100%", borderCollapse: "collapse" }}>
              <thead>
                <tr>
                  <th style={th}>Title</th>
                  <th style={th}>Name now</th>
                  <th style={th}>Name its app would give it</th>
                  <th style={th} aria-label="Rename" />
                </tr>
              </thead>
              <tbody>
                {r.files.map((f) => (
                  <FileRow
                    key={f.file_id}
                    file={f}
                    library={libs.find((l) => l.id === f.library_id)}
                    onRename={(file, scope) => void askRename(file, scope)}
                    busy={busy}
                  />
                ))}
              </tbody>
            </table>
          </TableScroll>
          {r.files.length < r.total && (
            <div
              style={{
                padding: 12,
                fontSize: 13,
                borderTop: "1px solid var(--color-border-subtle)",
                display: "flex",
                gap: 12,
                alignItems: "center",
              }}
            >
              <span style={{ color: "var(--color-text-muted)" }}>
                Showing {r.files.length} of {r.total} files.
              </span>
              {limit < MOST && (
                <button
                  type="button"
                  style={{ ...control, cursor: "pointer" }}
                  onClick={() => setLimit(MOST)}
                >
                  Show more
                </button>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
