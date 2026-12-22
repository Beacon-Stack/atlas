import { useState, type CSSProperties } from "react";
import { Link } from "react-router-dom";
import PageHeader from "@beacon-shared/PageHeader";
import { useConfirm } from "@beacon-shared/ConfirmDialog";
import { APIError } from "@/api/client";
import TableScroll from "@beacon-shared/TableScroll";
import { card } from "@/lib/styles";
import { timeAgo } from "@/lib/utils";
import { nameChange } from "@/lib/names";
import { useRowLink } from "@/lib/rowLink";
import StatusPill from "@/components/StatusPill";
import { useLibraries, type Library } from "@/api/libraries";
import {
  useNamesReport,
  useRename,
  type NameFile,
  type NameSource,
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

/**
 * What a person agrees to before an app renames. The apps rename by
 * title, so it names every file of the title that is in the list.
 */
export function renameQuestion(file: NameFile, all: NameFile[], app: string) {
  const title = all.filter(
    (f) => f.source_id === file.source_id && f.title_id === file.title_id,
  );
  const n = Math.max(title.length, 1);
  const name = file.year ? `${file.title} (${file.year})` : file.title;
  const parts = [
    n === 1
      ? `${app} will rename 1 file of ${name} to the name shown.`
      : `${app} will rename ${n} files of ${name} to the names shown: it renames a whole title at once.`,
  ];
  const left = title.reduce((sum, f) => sum + f.left_behind, 0);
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
  return {
    title: `Rename in ${app}?`,
    message: parts.join(" "),
    confirmLabel: n === 1 ? "Rename 1 file" : `Rename ${n} files`,
    danger: false,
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
  onRename: (file: NameFile) => void;
  /** A rename is being asked for; one at a time. */
  busy: boolean;
}) {
  const change = nameChange(file.path, file.new_path, library?.root_path ?? "");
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
      <td style={{ ...td, minWidth: 260, color: "var(--color-text-secondary)" }}>
        {change.from}
      </td>
      <td style={{ ...td, minWidth: 260 }}>
        {change.to}
        <div style={{ display: "flex", flexWrap: "wrap", gap: 6, marginTop: 4 }}>
          {file.name_taken && (
            <span title="A file already has this name, or another file in this list would get it too. The app does not overwrite, so it would leave this file as it is.">
              <StatusPill tone="warn">Name is taken</StatusPill>
            </span>
          )}
          {file.folder_changes && (
            <StatusPill tone="idle">Moves to another folder</StatusPill>
          )}
          {file.left_behind > 0 && (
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
        {file.title_id ? (
          <button
            type="button"
            style={{ ...control, cursor: busy ? "default" : "pointer" }}
            disabled={busy}
            onClick={(e) => {
              e.stopPropagation();
              onRename(file);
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

  const confirm = useConfirm();
  const rename = useRename();
  // What the last rename came to. It stays until the next one: a
  // refusal says which files may have been renamed all the same.
  const [outcome, setOutcome] = useState<{ ok: boolean; text: string }>();

  const libs = libraries.data?.libraries ?? [];
  const r = report.data;

  const askRename = async (file: NameFile) => {
    const lib = libs.find((l) => l.id === file.library_id);
    const app = appName(lib?.source_name ?? "");
    if (!(await confirm(renameQuestion(file, r?.files ?? [], app)))) return;
    setOutcome(undefined);
    rename.mutate(file.file_id, {
      onSuccess: (done) => {
        const n = done.files.length;
        setOutcome({
          ok: true,
          text:
            n === 0
              ? `${app} renamed nothing.`
              : `${app} renamed ${n === 1 ? "1 file" : `${n} files`} of ${fileTitleOnly(file)}.`,
        });
      },
      onError: (err) =>
        setOutcome({
          ok: false,
          text: (err instanceof APIError && err.detail) || err.message,
        }),
    });
  };

  return (
    <div style={{ padding: 24, maxWidth: 1400 }}>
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
            file of that movie or series at once.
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
                    onRename={(file) => void askRename(file)}
                    busy={rename.isPending}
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
