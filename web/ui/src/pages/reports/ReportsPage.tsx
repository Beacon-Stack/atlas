import { useState, type CSSProperties } from "react";
import { Link } from "react-router-dom";
import PageHeader from "@beacon-shared/PageHeader";
import { card, sectionHeader } from "@/lib/styles";
import { formatBytes } from "@/lib/utils";
import { audioLabel, hdrLabel, videoCodecLabel } from "@/lib/media";
import { useLibraries } from "@/api/libraries";
import { useSpaceReport, type SpaceSlice } from "@/api/reports";
import type { FileClass } from "@/api/files";
import { classLabel } from "@/pages/browse/BrowsePage";

const control: CSSProperties = {
  height: 32,
  padding: "0 10px",
  fontSize: 13,
  borderRadius: 6,
  border: "1px solid var(--color-border-default)",
  background: "var(--color-bg-elevated)",
  color: "var(--color-text-primary)",
};

const resolutionOrder = ["2160p", "1080p", "720p", "576p", "480p", "SD"];

/** What a video that has not been read, or could not be, is listed under. */
const NOT_KNOWN = "Not known";

/** One bar: a name, how much space it takes, and where to see its files. */
export interface Row {
  key: string;
  label: string;
  /** A second, quieter line under the label. */
  detail?: string;
  bytes: number;
  files: number;
  /** The Browse page showing these files. */
  to?: string;
}

/** 0.4567 → "46%"; small shares keep one decimal, tiny ones say "<0.1%". */
export function shareLabel(part: number, whole: number): string {
  if (whole <= 0 || part <= 0) return "0%";
  const pct = (part / whole) * 100;
  if (pct < 0.1) return "<0.1%";
  return pct < 10 ? `${parseFloat(pct.toFixed(1))}%` : `${Math.round(pct)}%`;
}

function filesLabel(n: number): string {
  return `${n.toLocaleString("en-US")} ${n === 1 ? "file" : "files"}`;
}

/** A link to Browse with these filters set; undefined when a filter has no value. */
export function browseLink(
  filters: Record<string, string>,
  libraryId: string,
): string | undefined {
  const p = new URLSearchParams();
  if (libraryId) p.set("library_id", libraryId);
  for (const [k, v] of Object.entries(filters)) {
    if (!v) return undefined;
    p.set(k, v);
  }
  return `/browse?${p.toString()}`;
}

/**
 * Bars for one way of dividing the files, each as long as its share of
 * the largest. Every bar says its size, share and file count in words, so
 * nothing is read from the bar alone.
 */
export function BarList({
  title,
  rows,
  whole,
}: {
  title: string;
  rows: Row[];
  /** What a share is a share of, when the rows are only a part of it. */
  whole?: number;
}) {
  const total = whole ?? rows.reduce((n, r) => n + r.bytes, 0);
  const max = rows.reduce((n, r) => Math.max(n, r.bytes), 0);
  return (
    <section style={card} aria-label={title}>
      <h2 style={sectionHeader}>{title}</h2>
      <ul style={{ listStyle: "none", margin: 0, padding: 0 }}>
        {rows.map((r) => (
          <li key={r.key} style={{ marginBottom: 12 }}>
            <div
              style={{
                display: "flex",
                alignItems: "baseline",
                justifyContent: "space-between",
                gap: 12,
                fontSize: 13,
              }}
            >
              <span
                style={{
                  minWidth: 0,
                  overflow: "hidden",
                  textOverflow: "ellipsis",
                  whiteSpace: "nowrap",
                }}
                title={r.label}
              >
                {r.to ? (
                  <Link
                    to={r.to}
                    style={{
                      color: "var(--color-text-primary)",
                      textDecoration: "none",
                    }}
                  >
                    {r.label}
                  </Link>
                ) : (
                  <span style={{ color: "var(--color-text-primary)" }}>
                    {r.label}
                  </span>
                )}
                {r.detail && (
                  <span
                    style={{ marginLeft: 8, color: "var(--color-text-muted)" }}
                  >
                    {r.detail}
                  </span>
                )}
              </span>
              <span
                style={{
                  flexShrink: 0,
                  color: "var(--color-text-secondary)",
                  fontVariantNumeric: "tabular-nums",
                  whiteSpace: "nowrap",
                }}
              >
                <span style={{ color: "var(--color-text-primary)" }}>
                  {formatBytes(r.bytes)}
                </span>
                {" · "}
                {shareLabel(r.bytes, total)}
                {" · "}
                {filesLabel(r.files)}
              </span>
            </div>
            <div
              aria-hidden
              style={{
                marginTop: 5,
                height: 6,
                borderRadius: 3,
                background: "var(--color-bg-elevated)",
              }}
            >
              <div
                style={{
                  width: max > 0 ? `${(r.bytes / max) * 100}%` : 0,
                  minWidth: r.bytes > 0 ? 2 : 0,
                  height: "100%",
                  borderRadius: 3,
                  background: "var(--color-accent)",
                }}
              />
            </div>
          </li>
        ))}
      </ul>
    </section>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div style={{ ...card, padding: "14px 20px", flex: "1 1 160px" }}>
      <div style={{ ...sectionHeader, marginBottom: 6 }}>{label}</div>
      <div
        style={{
          fontSize: 22,
          fontWeight: 600,
          color: "var(--color-text-primary)",
        }}
      >
        {value}
      </div>
    </div>
  );
}

/** Rows for a list of slices; a slice with no value is "Not known" and comes last. */
function rowsOf(
  slices: SpaceSlice[],
  label: (value: string) => string,
  to: (value: string) => string | undefined,
): Row[] {
  return [...slices]
    .sort((a, b) => Number(a.value === "") - Number(b.value === ""))
    .map((s) => ({
      key: s.value,
      label: s.value === "" ? NOT_KNOWN : label(s.value),
      bytes: s.bytes,
      files: s.files,
      to: s.value === "" ? undefined : to(s.value),
    }));
}

const ownerLabel: Record<string, string> = {
  tracked: "In Pilot or Prism",
  untracked: "Not in Pilot or Prism",
  "": "Not compared yet",
};

export default function ReportsPage() {
  const libraries = useLibraries();
  const [libraryId, setLibraryId] = useState("");
  const report = useSpaceReport(libraryId);

  const libs = libraries.data?.libraries ?? [];
  const libraryName = (id: string) =>
    libs.find((l) => l.id === id)?.name ?? "A library no longer listed";
  const link = (filters: Record<string, string>) =>
    browseLink(filters, libraryId);

  const r = report.data;
  const videos = r?.classes.find((c) => c.value === "video");

  const sections: { title: string; rows: Row[] }[] = r
    ? [
        {
          title: "By library",
          // One library selected: nothing to compare.
          rows: libraryId
            ? []
            : r.libraries.map((s) => ({
                key: s.value,
                label: libraryName(s.value),
                bytes: s.bytes,
                files: s.files,
                to: `/browse?library_id=${encodeURIComponent(s.value)}`,
              })),
        },
        {
          title: "By kind of file",
          rows: rowsOf(
            r.classes,
            (v) => classLabel[v as FileClass] ?? v,
            (v) => link({ class: v }),
          ),
        },
        {
          title: "Video by resolution",
          rows: rowsOf(
            [...r.resolutions].sort(
              (a, b) =>
                resolutionOrder.indexOf(a.value) -
                resolutionOrder.indexOf(b.value),
            ),
            (v) => v,
            (v) => link({ resolution: v }),
          ),
        },
        {
          title: "Video by codec",
          rows: rowsOf(r.video_codecs, videoCodecLabel, (v) =>
            link({ video_codec: v }),
          ),
        },
        {
          title: "Video by HDR",
          rows: rowsOf(
            r.hdr,
            (v) => (v === "sdr" ? "No HDR" : hdrLabel(v)),
            (v) => link({ hdr: v === "sdr" ? "none" : v }),
          ),
        },
        {
          title: "Video by main audio track",
          rows: r.audio
            .map((a) => ({
              key: `${a.codec}|${a.profile ?? ""}|${a.atmos}`,
              label: a.codec
                ? audioLabel(a.codec, a.profile, 0, a.atmos)
                : NOT_KNOWN,
              bytes: a.bytes,
              files: a.files,
              known: a.codec !== "",
            }))
            .sort((a, b) => Number(!a.known) - Number(!b.known)),
        },
        {
          title: "Video by container",
          rows: rowsOf(
            r.containers,
            (v) => v.toUpperCase(),
            () => undefined,
          ),
        },
        {
          title: "Video in an app or not",
          rows: r.owners.map((s) => ({
            key: s.value,
            label: ownerLabel[s.value] ?? s.value,
            bytes: s.bytes,
            files: s.files,
            to: link({ owner: s.value }),
          })),
        },
      ].filter((s) => s.rows.length > 0)
    : [];

  return (
    <div style={{ padding: 24, maxWidth: 1400 }}>
      <PageHeader
        title="Reports"
        description="Where the space goes."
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

      {report.isLoading && (
        <div className="skeleton" style={{ height: 120 }} aria-busy />
      )}
      {report.isError && (
        <div role="alert" style={{ ...card, color: "var(--color-danger)" }}>
          Could not load the report: {report.error.message}
        </div>
      )}

      {r && r.files === 0 && (
        <div style={{ ...card, padding: 40, textAlign: "center" }}>
          <p
            style={{
              margin: 0,
              fontSize: 14,
              color: "var(--color-text-secondary)",
            }}
          >
            No files yet
          </p>
          <p
            style={{
              margin: "6px 0 0",
              fontSize: 13,
              color: "var(--color-text-muted)",
            }}
          >
            The report fills in once a scan has found files.
          </p>
        </div>
      )}

      {r && r.files > 0 && (
        <>
          <div
            style={{
              display: "flex",
              flexWrap: "wrap",
              gap: 16,
              marginBottom: 16,
            }}
          >
            <Stat label="Space used" value={formatBytes(r.bytes)} />
            <Stat label="Files" value={r.files.toLocaleString("en-US")} />
            <Stat
              label="Videos"
              value={(videos?.files ?? 0).toLocaleString("en-US")}
            />
            <Stat label="Video size" value={formatBytes(videos?.bytes ?? 0)} />
          </div>
          <p
            style={{
              margin: "0 0 16px",
              fontSize: 12,
              color: "var(--color-text-muted)",
            }}
          >
            Files the last scan did not find are left out.
            {r.other_names > 0 &&
              ` A file with several names (hard links) is counted once; ${r.other_names.toLocaleString("en-US")} other ${r.other_names === 1 ? "name is" : "names are"} not counted.`}
          </p>

          {/* Columns, not a grid: the lists differ in length, and a grid
              would leave a gap beside each short one. */}
          <div style={{ columns: "2 420px", columnGap: 16 }}>
            {sections.map((s) => (
              <div
                key={s.title}
                style={{ breakInside: "avoid", marginBottom: 16 }}
              >
                <BarList title={s.title} rows={s.rows} />
              </div>
            ))}
          </div>

          {r.folders.length > 0 && (
            <div>
              <BarList
                title="Largest folders"
                whole={r.bytes}
                rows={r.folders.map((f) => ({
                  key: `${f.library_id}/${f.name}`,
                  label: f.name,
                  detail: libraryId ? undefined : libraryName(f.library_id),
                  bytes: f.bytes,
                  files: f.files,
                }))}
              />
            </div>
          )}
        </>
      )}
    </div>
  );
}
