import type { CSSProperties, ReactNode } from "react";
import { Link, useParams } from "react-router-dom";
import TableScroll from "@beacon-shared/TableScroll";
import { card, sectionHeader } from "@/lib/styles";
import { formatBytes, formatDate } from "@/lib/utils";
import {
  audioLabel,
  bitrateLabel,
  durationLabel,
  hdrLabel,
  languageLabel,
  notInLabel,
  subtitleCodecLabel,
  trackedAs,
  videoCodecLabel,
} from "@/lib/media";
import StatusPill from "@/components/StatusPill";
import RemovalHelp from "@/components/RemovalHelp";
import MarkForRemoval from "@/components/MarkForRemoval";
import RenameInApp from "@/components/RenameInApp";
import { fileRemoval } from "@/lib/removal";
import { useLibraries } from "@/api/libraries";
import { useFile, type MediaFile, type Stream } from "@/api/files";
import { classLabel } from "./BrowsePage";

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

function Fact({ label, children }: { label: string; children: ReactNode }) {
  if (children === "" || children === null || children === undefined)
    return null;
  return (
    <div style={{ minWidth: 0 }}>
      <dt style={{ fontSize: 12, color: "var(--color-text-muted)" }}>
        {label}
      </dt>
      <dd
        style={{
          margin: "2px 0 0",
          fontSize: 13,
          color: "var(--color-text-primary)",
          overflowWrap: "anywhere",
        }}
      >
        {children}
      </dd>
    </div>
  );
}

const facts: CSSProperties = {
  display: "grid",
  gridTemplateColumns: "repeat(auto-fill, minmax(180px, 1fr))",
  gap: "14px 24px",
  margin: 0,
};

/** The notes on a track: "Default · Forced · For the hard of hearing · Commentary". */
export function trackNotes(s: Stream): string {
  return [
    s.default && "Default",
    s.forced && "Forced",
    s.hearing_impaired && "For the hard of hearing",
    s.commentary && "Commentary",
    s.kind === "subtitle" && !s.text && "Picture-based",
  ]
    .filter(Boolean)
    .join(" · ");
}

/** What a video track is: "3840×2160 · 10-bit · 23.976 fps · Dolby Vision profile 7". */
export function videoTrackLine(s: Stream): string {
  return [
    s.width && s.height ? `${s.width}×${s.height}` : "",
    s.bit_depth ? `${s.bit_depth}-bit` : "",
    s.fps ? `${s.fps} fps` : "",
    s.hdr
      ? hdrLabel(s.hdr) + (s.dv_profile ? ` profile ${s.dv_profile}` : "")
      : "",
  ]
    .filter(Boolean)
    .join(" · ");
}

function Tracks({
  title,
  streams,
  format,
}: {
  title: string;
  streams: Stream[];
  format: (s: Stream) => string;
}) {
  if (streams.length === 0) return null;
  return (
    <section style={{ marginTop: 20 }}>
      <h2 style={sectionHeader}>
        {title} ({streams.length})
      </h2>
      <div style={{ ...card, padding: 0 }}>
        <TableScroll minWidth={640}>
          <table style={{ width: "100%", borderCollapse: "collapse" }}>
            <thead>
              <tr>
                <th style={{ ...th, width: 40 }}>#</th>
                <th style={th}>Format</th>
                <th style={th}>Language</th>
                <th style={th}>Bitrate</th>
                <th style={th}>Name and notes</th>
              </tr>
            </thead>
            <tbody>
              {streams.map((s) => (
                <tr key={s.index}>
                  <td style={{ ...td, color: "var(--color-text-muted)" }}>
                    {s.index}
                  </td>
                  <td style={td}>{format(s)}</td>
                  <td style={{ ...td, whiteSpace: "nowrap" }}>
                    {languageLabel(s.language ?? "")}
                  </td>
                  <td
                    style={{
                      ...td,
                      whiteSpace: "nowrap",
                      color: "var(--color-text-secondary)",
                    }}
                  >
                    {bitrateLabel(s.bitrate ?? 0)}
                  </td>
                  <td style={{ ...td, color: "var(--color-text-secondary)" }}>
                    {s.title && (
                      <div style={{ overflowWrap: "anywhere" }}>{s.title}</div>
                    )}
                    {trackNotes(s) && (
                      <div
                        style={{
                          fontSize: 12,
                          color: "var(--color-text-muted)",
                        }}
                      >
                        {trackNotes(s)}
                      </div>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </TableScroll>
      </div>
    </section>
  );
}

function probeNote(f: MediaFile): ReactNode {
  if (f.probe_state === "failed") {
    return (
      <div role="alert" style={{ ...card, marginTop: 16, fontSize: 13 }}>
        <StatusPill tone="bad">Could not be read</StatusPill>
        <p style={{ margin: "8px 0 0", color: "var(--color-text-secondary)" }}>
          ffprobe could not read this file, so its tracks are unknown. The file
          may be damaged or incomplete.
        </p>
        {f.probe_error && (
          <p
            style={{
              margin: "6px 0 0",
              fontSize: 12,
              color: "var(--color-text-muted)",
              overflowWrap: "anywhere",
            }}
          >
            {f.probe_error}
          </p>
        )}
      </div>
    );
  }
  if (
    f.probe_state === "" &&
    (f.class === "video" || f.class === "sample" || f.class === "extra")
  ) {
    return (
      <p
        style={{
          marginTop: 16,
          fontSize: 13,
          color: "var(--color-text-muted)",
        }}
      >
        The tracks of this file have not been read yet. That happens during a
        scan, after the folders are listed.
      </p>
    );
  }
  return null;
}

export default function FileDetailPage() {
  const { id = "" } = useParams();
  const detail = useFile(id);
  const libraries = useLibraries();

  if (detail.isLoading) {
    return (
      <p
        style={{ padding: 24, fontSize: 13, color: "var(--color-text-muted)" }}
      >
        Loading…
      </p>
    );
  }
  if (detail.error || !detail.data) {
    return (
      <div style={{ padding: 24 }}>
        <p role="alert" style={{ fontSize: 13, color: "var(--color-danger)" }}>
          {detail.error instanceof Error
            ? detail.error.message
            : "Could not load the file."}
        </p>
        <Link to="/browse" style={{ fontSize: 13 }}>
          Back to Browse
        </Link>
      </div>
    );
  }

  const { file: f, streams } = detail.data;
  const library = libraries.data?.libraries.find((l) => l.id === f.library_id);
  const video = streams.filter((s) => s.kind === "video");
  const audio = streams.filter((s) => s.kind === "audio");
  const subtitles = streams.filter((s) => s.kind === "subtitle");
  const folder = f.rel_path.includes("/")
    ? f.rel_path.slice(0, f.rel_path.lastIndexOf("/"))
    : "";

  return (
    <div style={{ padding: 24 }}>
      <Link
        to="/browse"
        style={{
          fontSize: 13,
          color: "var(--color-text-secondary)",
          textDecoration: "none",
        }}
      >
        ← Browse
      </Link>
      <h1
        style={{
          margin: "8px 0 4px",
          fontSize: 20,
          fontWeight: 600,
          color: "var(--color-text-primary)",
          overflowWrap: "anywhere",
        }}
      >
        {f.name}
      </h1>
      <p
        style={{
          margin: 0,
          fontSize: 12,
          color: "var(--color-text-muted)",
          overflowWrap: "anywhere",
        }}
      >
        {f.path}
      </p>
      <div style={{ display: "flex", flexWrap: "wrap", gap: 6, marginTop: 8 }}>
        {f.missing_since && (
          <StatusPill tone="warn">Not found in the last scan</StatusPill>
        )}
        {f.owner_state === "untracked" && (
          <span title="This file is in the library folder, but the app has no record of it.">
            <StatusPill tone="idle">
              {notInLabel(library?.source_name)}
            </StatusPill>
          </span>
        )}
        {f.link_count > 1 && <StatusPill tone="idle">Linked copy</StatusPill>}
      </div>

      <div style={{ ...card, marginTop: 16 }}>
        <dl style={facts}>
          <Fact label="Library">{library?.name}</Fact>
          <Fact label="Folder">{folder}</Fact>
          <Fact label="Kind">{classLabel[f.class]}</Fact>
          {f.owner_state === "tracked" && (
            <Fact label={`Tracked by ${library?.source_name ?? "its app"} as`}>
              {trackedAs(f)}
            </Fact>
          )}
          <Fact label="Size">{formatBytes(f.size_bytes)}</Fact>
          <Fact label="Modified">{formatDate(f.modified_at, true)}</Fact>
          <Fact label="First seen by Atlas">
            {formatDate(f.first_seen_at, true)}
          </Fact>
          {f.link_count > 1 && (
            <Fact label="Names on disk">
              {f.link_count}. Removing this one alone frees no space; the
              download is probably still being shared.
            </Fact>
          )}
        </dl>
      </div>

      {probeNote(f)}

      {f.probe_state === "ok" && (
        <div style={{ ...card, marginTop: 16 }}>
          <dl style={facts}>
            <Fact label="Length">{durationLabel(f.duration_ms ?? 0)}</Fact>
            <Fact label="Container">{f.container?.toUpperCase()}</Fact>
            <Fact label="Overall bitrate">{bitrateLabel(f.bitrate ?? 0)}</Fact>
            <Fact label="Resolution">{f.resolution}</Fact>
            <Fact label="Video">
              {f.video_codec ? videoCodecLabel(f.video_codec) : ""}
            </Fact>
            <Fact label="HDR">
              {f.video_codec ? (f.hdr ? hdrLabel(f.hdr) : "No") : ""}
            </Fact>
            <Fact label="Chapters">
              {f.chapter_count ? String(f.chapter_count) : ""}
            </Fact>
          </dl>
        </div>
      )}

      <Tracks
        title="Video"
        streams={video}
        format={(s) =>
          [videoCodecLabel(s.codec), videoTrackLine(s)]
            .filter(Boolean)
            .join(" · ")
        }
      />
      <Tracks
        title="Audio"
        streams={audio}
        format={(s) => audioLabel(s.codec, s.profile, s.channels ?? 0, s.atmos)}
      />
      <Tracks
        title="Subtitles"
        streams={subtitles}
        format={(s) => subtitleCodecLabel(s.codec)}
      />

      <div
        style={{
          ...card,
          marginTop: 20,
          display: "flex",
          flexDirection: "column",
          gap: 12,
        }}
      >
        <RenameInApp
          file={f}
          sourceName={library?.source_name}
          libraryRoot={library?.root_path}
        />
        <MarkForRemoval
          file={f}
          sourceName={library?.source_name}
          linkedPaths={detail.data?.linked_paths}
        />
        <RemovalHelp
          label="How to remove this file"
          removal={fileRemoval(f, library?.source_name)}
        />
      </div>
    </div>
  );
}
