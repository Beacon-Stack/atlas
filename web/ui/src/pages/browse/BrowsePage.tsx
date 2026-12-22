import { useEffect, useState, type CSSProperties } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useRowLink } from "@/lib/rowLink";
import PageHeader from "@beacon-shared/PageHeader";
import TableScroll from "@beacon-shared/TableScroll";
import { card } from "@/lib/styles";
import { formatBytes } from "@/lib/utils";
import {
  audioLabel,
  durationLabel,
  hdrLabel,
  languageList,
  notInLabel,
  videoCodecLabel,
} from "@/lib/media";
import StatusPill from "@/components/StatusPill";
import { useLibraries } from "@/api/libraries";
import {
  useFacets,
  useFiles,
  type Facet,
  type FileClass,
  type FileFilters,
  type MediaFile,
} from "@/api/files";

export const classLabel: Record<FileClass, string> = {
  video: "Video",
  sample: "Sample",
  extra: "Extra",
  subtitle: "Subtitle",
  image: "Image",
  metadata: "Metadata",
  other: "Other",
};

/** The kinds Browse lists: video files only, never subtitles or images. */
const listedClasses: FileClass[] = ["video", "sample", "extra"];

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

const muted: CSSProperties = {
  marginTop: 2,
  fontSize: 12,
  color: "var(--color-text-muted)",
};

const resolutionOrder = ["2160p", "1080p", "720p", "576p", "480p", "SD"];

/** "1,234 files, 1.6 TB", or the plain count when nothing matches. */
export function summary(total: number, bytes: number): string {
  if (total === 0) return "No files";
  const n = total.toLocaleString("en-US");
  return `${n} ${total === 1 ? "file" : "files"}, ${formatBytes(bytes)}`;
}

/** The picture in a few words: "2160p · HEVC · Dolby Vision". */
export function videoLine(f: MediaFile): string {
  return [
    f.resolution,
    f.video_codec && videoCodecLabel(f.video_codec),
    f.hdr && hdrLabel(f.hdr),
  ]
    .filter(Boolean)
    .join(" · ");
}

/** The sound and subtitles: "TrueHD Atmos 7.1 · English, French · 12 subtitles". */
export function audioLine(f: MediaFile): string {
  const parts: string[] = [];
  if (f.audio_codec)
    parts.push(
      audioLabel(f.audio_codec, f.audio_profile, f.audio_channels ?? 0, false),
    );
  // Atmos may sit on a track other than the default one.
  if (f.atmos) parts.push("Atmos");
  if (f.audio_languages.length > 0) parts.push(languageList(f.audio_languages));
  if (f.subtitle_count > 0)
    parts.push(
      `${f.subtitle_count} ${f.subtitle_count === 1 ? "subtitle" : "subtitles"}`,
    );
  return parts.join(" · ");
}

function Details({ file }: { file: MediaFile }) {
  if (file.probe_state === "ok") {
    return (
      <>
        <div style={{ color: "var(--color-text-primary)" }}>
          {videoLine(file) || classLabel[file.class]}
        </div>
        <div style={muted}>{audioLine(file)}</div>
      </>
    );
  }
  return (
    <>
      <div style={{ color: "var(--color-text-secondary)" }}>
        {classLabel[file.class]}
      </div>
      {file.probe_state === "failed" && (
        <div style={{ marginTop: 4 }} title={file.probe_error}>
          <StatusPill tone="bad">Could not be read</StatusPill>
        </div>
      )}
    </>
  );
}

function FileRow({
  file,
  libraryName,
  sourceName,
}: {
  file: MediaFile;
  libraryName: string;
  sourceName?: string;
}) {
  const folder = file.rel_path.includes("/")
    ? file.rel_path.slice(0, file.rel_path.lastIndexOf("/"))
    : "";
  const row = useRowLink(`/browse/${file.id}`);
  return (
    <tr {...row} style={file.missing_since ? { opacity: 0.6 } : undefined}>
      <td style={{ ...td, minWidth: 280 }}>
        <Link
          to={`/browse/${file.id}`}
          style={{
            color: "var(--color-text-primary)",
            textDecoration: "none",
            overflowWrap: "anywhere",
          }}
        >
          {file.name}
        </Link>
        {folder && (
          <div style={{ ...muted, overflowWrap: "anywhere" }}>{folder}</div>
        )}
        {(file.missing_since ||
          file.link_count > 1 ||
          file.owner_state === "untracked") && (
          <div
            style={{ display: "flex", flexWrap: "wrap", gap: 6, marginTop: 4 }}
          >
            {file.missing_since && (
              <StatusPill tone="warn">Not found in the last scan</StatusPill>
            )}
            {file.owner_state === "untracked" && (
              <span title="This file is in the library folder, but the app has no record of it.">
                <StatusPill tone="idle">{notInLabel(sourceName)}</StatusPill>
              </span>
            )}
            {file.link_count > 1 && (
              <span title="This file has more than one name on disk, usually because the download is still being shared. Removing this name alone frees no space.">
                <StatusPill tone="idle">Linked copy</StatusPill>
              </span>
            )}
          </div>
        )}
      </td>
      <td style={{ ...td, minWidth: 240 }}>
        <Details file={file} />
      </td>
      <td
        style={{
          ...td,
          whiteSpace: "nowrap",
          color: "var(--color-text-secondary)",
        }}
      >
        {durationLabel(file.duration_ms ?? 0)}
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
        {libraryName}
      </td>
    </tr>
  );
}

function withCount(label: string, f: Facet): string {
  return `${label} (${f.files.toLocaleString("en-US")})`;
}

export default function BrowsePage() {
  const libraries = useLibraries();
  const facets = useFacets();
  // A link from another page (a bar of a report) arrives with filters in
  // the address; they set where the page starts.
  const [params] = useSearchParams();
  const start = (name: string) => params.get(name) ?? "";
  const [libraryId, setLibraryId] = useState(start("library_id"));
  const [fileClass, setFileClass] = useState<FileClass | "">(
    listedClasses.includes(start("class") as FileClass)
      ? (start("class") as FileClass)
      : "",
  );
  const [resolution, setResolution] = useState(start("resolution"));
  const [videoCodec, setVideoCodec] = useState(start("video_codec"));
  const [hdr, setHdr] = useState(start("hdr"));
  const [owner, setOwner] = useState(start("owner"));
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
  const files = useFiles({
    libraryId,
    fileClass,
    query,
    resolution,
    videoCodec,
    hdr,
    owner,
    sort,
    order,
  });

  const libs = libraries.data?.libraries ?? [];
  const nameOf = (id: string) => libs.find((l) => l.id === id)?.name ?? "";
  const rows = files.data?.pages.flatMap((p) => p.files) ?? [];
  const first = files.data?.pages[0];
  const filtered =
    libraryId !== "" ||
    fileClass !== "" ||
    query.trim() !== "" ||
    resolution !== "" ||
    videoCodec !== "" ||
    hdr !== "" ||
    owner !== "";
  const neverScanned = libs.length > 0 && libs.every((l) => !l.last_scan_at);
  const scanning = libs.some((l) => l.scanning);

  const resolutions = [...(facets.data?.resolutions ?? [])].sort(
    (a, b) =>
      resolutionOrder.indexOf(a.value) - resolutionOrder.indexOf(b.value),
  );
  const codecs = [...(facets.data?.video_codecs ?? [])].sort(
    (a, b) => b.files - a.files,
  );
  const hdrKinds = [...(facets.data?.hdr ?? [])].sort(
    (a, b) => b.files - a.files,
  );
  // Track details exist once at least one video has been read.
  const haveDetails = resolutions.length > 0;

  return (
    <div style={{ padding: 24 }}>
      <PageHeader title="Browse" description="Every video file in your libraries." />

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
          aria-label="Search file names and titles"
          placeholder="Search file names and titles"
          value={typed}
          onChange={(e) => setTyped(e.target.value)}
          style={{ ...control, flex: "1 1 220px", maxWidth: 320 }}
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
          <option value="">All video files</option>
          {listedClasses.map((c) => (
            <option key={c} value={c}>
              {classLabel[c]}
            </option>
          ))}
        </select>
        {haveDetails && (
          <>
            <select
              aria-label="Resolution"
              value={resolution}
              onChange={(e) => setResolution(e.target.value)}
              style={control}
            >
              <option value="">Any resolution</option>
              {resolutions.map((f) => (
                <option key={f.value} value={f.value}>
                  {withCount(f.value, f)}
                </option>
              ))}
            </select>
            <select
              aria-label="Video codec"
              value={videoCodec}
              onChange={(e) => setVideoCodec(e.target.value)}
              style={control}
            >
              <option value="">Any codec</option>
              {codecs.map((f) => (
                <option key={f.value} value={f.value}>
                  {withCount(videoCodecLabel(f.value), f)}
                </option>
              ))}
            </select>
            <select
              aria-label="HDR"
              value={hdr}
              onChange={(e) => setHdr(e.target.value)}
              style={control}
            >
              <option value="">HDR or not</option>
              <option value="any">Any HDR</option>
              <option value="none">No HDR</option>
              {hdrKinds.map((f) => (
                <option key={f.value} value={f.value}>
                  {withCount(hdrLabel(f.value), f)}
                </option>
              ))}
            </select>
          </>
        )}
        <select
          aria-label="In an app or not"
          value={owner}
          onChange={(e) => setOwner(e.target.value)}
          style={control}
        >
          <option value="">In an app or not</option>
          <option value="tracked">In Pilot or Prism</option>
          <option value="untracked">Not in Pilot or Prism</option>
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
          {haveDetails && <option value="duration:desc">Longest first</option>}
          {haveDetails && (
            <option value="bitrate:desc">Highest bitrate first</option>
          )}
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
          <TableScroll minWidth={900}>
            <table style={{ width: "100%", borderCollapse: "collapse" }}>
              <thead>
                <tr>
                  <th style={th}>File</th>
                  <th style={th}>Details</th>
                  <th style={th}>Length</th>
                  <th style={{ ...th, textAlign: "right" }}>Size</th>
                  <th style={th}>Library</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((f) => (
                  <FileRow
                    key={f.id}
                    file={f}
                    libraryName={nameOf(f.library_id)}
                    sourceName={
                      libs.find((l) => l.id === f.library_id)?.source_name
                    }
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
