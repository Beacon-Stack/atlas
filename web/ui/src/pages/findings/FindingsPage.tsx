import { useState, type CSSProperties } from "react";
import { Link } from "react-router-dom";
import PageHeader from "@beacon-shared/PageHeader";
import TableScroll from "@beacon-shared/TableScroll";
import { formatBytes } from "@beacon-shared/utils";
import { card, sectionHeader } from "@/lib/styles";
import { timeAgo } from "@/lib/utils";
import { appName } from "@/lib/removal";
import { useLibraries, type Library } from "@/api/libraries";
import {
  useFindings,
  type Finding,
  type FindingGroup,
  type FindingKind,
} from "@/api/findings";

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
  margin: "4px 0 0",
  fontSize: 13,
  lineHeight: 1.5,
  color: "var(--color-text-muted)",
};

/** What each kind is called, what it means, and what its columns say. */
export const kinds: Record<
  FindingKind,
  { title: string; about: string; detail: string; size: string }
> = {
  unreadable: {
    title: "Videos that could not be read",
    about:
      "ffprobe could not make sense of these. A file like this is often damaged or was cut short while it was copied, and may not play.",
    detail: "What ffprobe said",
    size: "Size",
  },
  zero_length: {
    title: "Empty videos",
    about: "These files are 0 bytes: a copy or download that never happened.",
    detail: "",
    size: "",
  },
  missing: {
    title: "Videos the last scan did not find",
    about:
      "They were there before. If the next scan does not find them either, Atlas forgets them.",
    detail: "Not found since",
    size: "Size",
  },
  record_without_file: {
    title: "Tracked, but not on disk",
    about:
      "The app has a file on record at this path, and the last scan found none there. The app will go on saying it has the title.",
    detail: "Tracked as",
    size: "",
  },
  leftovers: {
    title: "Folders with leftovers",
    about:
      "Release notes, sample clips, packed archives and images beside a title. Open a folder to have its app move them to its recycle bin.",
    detail: "",
    size: "Frees",
  },
};

const fileCount = (n: number) => (n === 1 ? "1 file" : `${n} files`);

/** A file's path below its library; the path as it is when no library fits. */
function below(path: string, library?: Library): string {
  const root = library ? `${library.root_path.replace(/\/$/, "")}/` : "";
  return root && path.startsWith(root) ? path.slice(root.length) : path;
}

function Row({
  finding,
  kind,
  library,
  allLibraries,
}: {
  finding: Finding;
  kind: FindingKind;
  library?: Library;
  /** Every library is shown, so each row says which it is in. */
  allLibraries: boolean;
}) {
  const k = kinds[kind];
  const name =
    kind === "leftovers" ? finding.path : below(finding.path, library);
  return (
    <tr>
      <td style={{ ...td, minWidth: 280 }}>
        {finding.file_id ? (
          <Link
            to={`/browse/${finding.file_id}`}
            style={{ color: "var(--color-text-primary)" }}
          >
            {name}
          </Link>
        ) : (
          name
        )}
        {kind === "leftovers" && !finding.file_id && (
          <div style={{ ...muted, fontSize: 12 }}>
            No app tracks a video directly in this folder, so none can be asked
            to clean it up.
          </div>
        )}
      </td>
      {allLibraries && (
        <td style={{ ...td, color: "var(--color-text-secondary)" }}>
          {library?.name ?? ""}
        </td>
      )}
      {kind === "leftovers" && (
        <td style={{ ...td, whiteSpace: "nowrap" }}>
          {fileCount(finding.files)}
        </td>
      )}
      {k.detail && (
        <td style={{ ...td, color: "var(--color-text-secondary)" }}>
          {kind === "missing" && finding.detail
            ? timeAgo(finding.detail)
            : finding.detail}
        </td>
      )}
      {k.size && (
        <td style={{ ...td, whiteSpace: "nowrap", textAlign: "right" }}>
          {formatBytes(finding.bytes)}
        </td>
      )}
    </tr>
  );
}

function Section({
  group,
  libraries,
  allLibraries,
}: {
  group: FindingGroup;
  libraries: Library[];
  allLibraries: boolean;
}) {
  const k = kinds[group.kind];
  return (
    <section style={{ marginTop: 24 }} aria-label={k.title}>
      <h2 style={sectionHeader}>
        {k.title} ({group.total})
      </h2>
      <p style={{ ...muted, margin: "0 0 10px", maxWidth: 760 }}>{k.about}</p>
      <div style={{ ...card, padding: 0 }}>
        <TableScroll>
          <table style={{ width: "100%", borderCollapse: "collapse" }}>
            <thead>
              <tr>
                <th style={th}>
                  {group.kind === "leftovers" ? "Folder" : "File"}
                </th>
                {allLibraries && <th style={th}>Library</th>}
                {group.kind === "leftovers" && <th style={th}>Leftovers</th>}
                {k.detail && <th style={th}>{k.detail}</th>}
                {k.size && (
                  <th style={{ ...th, textAlign: "right" }}>{k.size}</th>
                )}
              </tr>
            </thead>
            <tbody>
              {group.items.map((f) => (
                <Row
                  key={`${f.library_id}:${f.path}`}
                  finding={f}
                  kind={group.kind}
                  library={libraries.find((l) => l.id === f.library_id)}
                  allLibraries={allLibraries}
                />
              ))}
            </tbody>
          </table>
        </TableScroll>
      </div>
      {group.items.length < group.total && (
        <p style={muted}>
          The first {group.items.length} of {group.total} are shown.
        </p>
      )}
    </section>
  );
}

/** What in the libraries needs a look, by kind. */
export default function FindingsPage() {
  const libraries = useLibraries();
  const [libraryId, setLibraryId] = useState("");
  const findings = useFindings(libraryId);
  const libs = libraries.data?.libraries ?? [];
  const r = findings.data;

  return (
    <div style={{ padding: 24, maxWidth: 1400 }}>
      <PageHeader
        title="Findings"
        description="Things in the library that need a look."
        action={
          <select
            aria-label="Library"
            value={libraryId}
            onChange={(e) => setLibraryId(e.target.value)}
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

      {findings.isError && (
        <div style={{ ...card, padding: 20 }} role="alert">
          The findings could not be read.
        </div>
      )}

      {r && (
        <p style={{ ...muted, margin: 0 }}>
          {r.total === 0
            ? "Nothing needs a look."
            : `${r.total === 1 ? "1 finding" : `${r.total} findings`}, from what the last scan recorded. A file no app tracks is not a finding; see Browse for those.`}
        </p>
      )}

      {r && r.unsure.length > 0 && (
        <p style={muted} role="note">
          Not checked for titles that are tracked but not on disk:{" "}
          {r.unsure.map(appName).join(", ")}. Its file list was not read, or its
          library was not scanned without an error, so a file that is not there
          cannot be told from one that was not looked for.
        </p>
      )}

      {r?.groups.map((g) => (
        <Section
          key={g.kind}
          group={g}
          libraries={libs}
          allLibraries={libraryId === ""}
        />
      ))}
    </div>
  );
}
