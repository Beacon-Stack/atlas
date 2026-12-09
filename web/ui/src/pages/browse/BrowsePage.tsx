import { useEffect, useState, type CSSProperties } from "react";
import PageHeader from "@beacon-shared/PageHeader";
import TableScroll from "@beacon-shared/TableScroll";
import { card } from "@/lib/styles";
import { formatBytes, formatDate } from "@/lib/utils";
import StatusPill from "@/components/StatusPill";
import { useLibraries } from "@/api/libraries";
import {
  useFiles,
  type FileClass,
  type FileFilters,
  type MediaFile,
} from "@/api/files";

const classLabel: Record<FileClass, string> = {
  video: "Video",
  sample: "Sample",
  extra: "Extra",
  subtitle: "Subtitle",
  image: "Image",
  metadata: "Metadata",
  other: "Other",
};

const control: CSSProperties = {
  height: 32,
  padding: "0 10px",
  fontSize: 13,
  borderRadius: 6,
  border: "1px solid var(--color-border-default)",
  background: "var(--color-bg-elevated)",
  color: "var(--color-text-primary)",
};

const th: CSSProperties = {
  textAlign: "left",
  padding: "8px 12px",
  fontSize: 11,
  fontWeight: 600,
  letterSpacing: "0.04em",
  textTransform: "uppercase",
  color: "var(--color-text-muted)",
  borderBottom: "1px solid var(--color-border-subtle)",
  whiteSpace: "nowrap",
};

const td: CSSProperties = {
  padding: "8px 12px",
  fontSize: 13,
  borderBottom: "1px solid var(--color-border-subtle)",
  verticalAlign: "top",
};

/** "1,234 files, 1.6 TB", or the plain count when nothing matches. */
export function summary(total: number, bytes: number): string {
  if (total === 0) return "No files";
  const n = total.toLocaleString("en-US");
  return `${n} ${total === 1 ? "file" : "files"}, ${formatBytes(bytes)}`;
}

function FileRow({
  file,
  libraryName,
}: {
  file: MediaFile;
  libraryName: string;
}) {
  const folder = file.rel_path.includes("/")
    ? file.rel_path.slice(0, file.rel_path.lastIndexOf("/"))
    : "";
  return (
    <tr style={file.missing_since ? { opacity: 0.6 } : undefined}>
      <td style={{ ...td, minWidth: 280 }}>
        <div
          style={{
            color: "var(--color-text-primary)",
            overflowWrap: "anywhere",
          }}
        >
          {file.name}
        </div>
        {folder && (
          <div
            style={{
              marginTop: 2,
              fontSize: 12,
              color: "var(--color-text-muted)",
              overflowWrap: "anywhere",
            }}
          >
            {folder}
          </div>
        )}
        {(file.missing_since || file.link_count > 1) && (
          <div
            style={{ display: "flex", flexWrap: "wrap", gap: 6, marginTop: 4 }}
          >
            {file.missing_since && (
              <StatusPill tone="warn">Not found in the last scan</StatusPill>
            )}
            {file.link_count > 1 && (
              <span title="This file has more than one name on disk, usually because the download is still being shared. Removing this name alone frees no space.">
                <StatusPill tone="idle">Linked copy</StatusPill>
              </span>
            )}
          </div>
        )}
      </td>
      <td
        style={{
          ...td,
          whiteSpace: "nowrap",
          color: "var(--color-text-secondary)",
        }}
      >
        {classLabel[file.class]}
      </td>
      <td
        style={{
          ...td,
          whiteSpace: "nowrap",
          textAlign: "right",
          fontVariantNumeric: "tabular-nums",
        }}
      >
        {formatBytes(file.size_bytes)}
      </td>
      <td
        style={{
          ...td,
          whiteSpace: "nowrap",
          color: "var(--color-text-secondary)",
        }}
      >
        {formatDate(file.modified_at, true)}
      </td>
      <td
        style={{
          ...td,
          whiteSpace: "nowrap",
          color: "var(--color-text-secondary)",
        }}
      >
        {libraryName}
      </td>
    </tr>
  );
}

export default function BrowsePage() {
  const libraries = useLibraries();
  const [libraryId, setLibraryId] = useState("");
  const [fileClass, setFileClass] = useState<FileClass | "">("");
  const [sortKey, setSortKey] = useState("path:asc");
  const [typed, setTyped] = useState("");
  const [query, setQuery] = useState("");

  // Search after a pause in typing, not on every key.
  useEffect(() => {
    const t = setTimeout(() => setQuery(typed), 300);
    return () => clearTimeout(t);
  }, [typed]);

  const [sort, order] = sortKey.split(":") as [
    FileFilters["sort"],
    FileFilters["order"],
  ];
  const files = useFiles({ libraryId, fileClass, query, sort, order });

  const libs = libraries.data?.libraries ?? [];
  const nameOf = (id: string) => libs.find((l) => l.id === id)?.name ?? "";
  const rows = files.data?.pages.flatMap((p) => p.files) ?? [];
  const first = files.data?.pages[0];
  const filtered = libraryId !== "" || fileClass !== "" || query.trim() !== "";
  const neverScanned = libs.length > 0 && libs.every((l) => !l.last_scan_at);
  const scanning = libs.some((l) => l.scanning);

  return (
    <div style={{ padding: 24 }}>
      <PageHeader title="Browse" description="Every file in your libraries." />

      <div
        style={{
          display: "flex",
          flexWrap: "wrap",
          gap: 8,
          alignItems: "center",
          marginBottom: 12,
        }}
      >
        <input
          type="search"
          aria-label="Search file names"
          placeholder="Search file names"
          value={typed}
          onChange={(e) => setTyped(e.target.value)}
          style={{ ...control, flex: "1 1 220px", maxWidth: 360 }}
        />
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
        <select
          aria-label="Kind of file"
          value={fileClass}
          onChange={(e) => setFileClass(e.target.value as FileClass | "")}
          style={control}
        >
          <option value="">All kinds</option>
          {(Object.keys(classLabel) as FileClass[]).map((c) => (
            <option key={c} value={c}>
              {classLabel[c]}
            </option>
          ))}
        </select>
        <select
          aria-label="Sort by"
          value={sortKey}
          onChange={(e) => setSortKey(e.target.value)}
          style={control}
        >
          <option value="path:asc">Folder, A to Z</option>
          <option value="name:asc">Name, A to Z</option>
          <option value="size:desc">Largest first</option>
          <option value="size:asc">Smallest first</option>
        </select>
        {first && (
          <span
            style={{
              marginLeft: "auto",
              fontSize: 13,
              color: "var(--color-text-secondary)",
            }}
          >
            {summary(first.total, first.total_bytes)}
          </span>
        )}
      </div>

      {files.error && (
        <div
          role="alert"
          style={{
            ...card,
            marginBottom: 12,
            color: "var(--color-danger)",
            fontSize: 13,
          }}
        >
          {files.error instanceof Error
            ? files.error.message
            : "Could not load the files."}
        </div>
      )}

      {files.isLoading && (
        <p style={{ fontSize: 13, color: "var(--color-text-muted)" }}>
          Loading…
        </p>
      )}

      {first && rows.length === 0 && (
        <div style={{ ...card, padding: 32, textAlign: "center" }}>
          <p
            style={{
              margin: 0,
              fontSize: 14,
              fontWeight: 500,
              color: "var(--color-text-secondary)",
            }}
          >
            {filtered ? "No files match" : "No files yet"}
          </p>
          <p
            style={{
              margin: "6px auto 0",
              maxWidth: 520,
              fontSize: 13,
              lineHeight: 1.5,
              color: "var(--color-text-muted)",
            }}
          >
            {filtered
              ? "Nothing fits this search and these filters."
              : scanning
                ? "Atlas is reading your libraries now. Files appear here when the scan finishes."
                : neverScanned
                  ? "Your libraries have not been scanned yet. Start a scan from the Libraries page."
                  : libs.length === 0
                    ? "Atlas knows no library yet. See the Libraries page."
                    : "The last scan found no files."}
          </p>
        </div>
      )}

      {rows.length > 0 && (
        <div style={{ ...card, padding: 0 }}>
          <TableScroll minWidth={760}>
            <table style={{ width: "100%", borderCollapse: "collapse" }}>
              <thead>
                <tr>
                  <th style={th}>File</th>
                  <th style={th}>Kind</th>
                  <th style={{ ...th, textAlign: "right" }}>Size</th>
                  <th style={th}>Modified</th>
                  <th style={th}>Library</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((f) => (
                  <FileRow
                    key={f.id}
                    file={f}
                    libraryName={nameOf(f.library_id)}
                  />
                ))}
              </tbody>
            </table>
          </TableScroll>
        </div>
      )}

      {files.hasNextPage && (
        <div style={{ marginTop: 12, textAlign: "center" }}>
          <button
            type="button"
            onClick={() => void files.fetchNextPage()}
            disabled={files.isFetchingNextPage}
            style={{ ...control, cursor: "pointer" }}
          >
            {files.isFetchingNextPage
              ? "Loading…"
              : `Show more (${rows.length.toLocaleString("en-US")} of ${(first?.total ?? 0).toLocaleString("en-US")})`}
          </button>
        </div>
      )}
    </div>
  );
}
