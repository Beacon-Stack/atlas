import { useState, type CSSProperties } from "react";
import { Link } from "react-router-dom";
import { useRowLink } from "@/lib/rowLink";
import PageHeader from "@beacon-shared/PageHeader";
import TableScroll from "@beacon-shared/TableScroll";
import { card } from "@/lib/styles";
import { formatBytes } from "@/lib/utils";
import { notInLabel } from "@/lib/media";
import StatusPill from "@/components/StatusPill";
import { useLibraries, type Library } from "@/api/libraries";
import {
  useDuplicates,
  useSetIgnored,
  type DuplicateGroup,
  type DuplicateKind,
  type DuplicateMember,
  type KeeperReason,
} from "@/api/duplicates";
import { audioLine, videoLine } from "@/pages/browse/BrowsePage";
import RemovalHelp from "@/components/RemovalHelp";
import MarkForRemoval from "@/components/MarkForRemoval";
import { groupRemoval } from "@/lib/removal";

const button: CSSProperties = {
  height: 30,
  padding: "0 12px",
  fontSize: 13,
  borderRadius: 6,
  border: "1px solid var(--color-border-default)",
  background: "var(--color-bg-elevated)",
  color: "var(--color-text-primary)",
  cursor: "pointer",
};

const td: CSSProperties = {
  padding: "8px 12px",
  fontSize: 13,
  borderTop: "1px solid var(--color-border-subtle)",
  verticalAlign: "top",
};

const muted: CSSProperties = {
  marginTop: 2,
  fontSize: 12,
  color: "var(--color-text-muted)",
};

const reasonText: Record<KeeperReason, string> = {
  tracked: "it is the copy its app tracks",
  resolution: "highest resolution",
  hdr: "the only one with HDR",
  bitrate: "highest bitrate",
  size: "largest",
  linked: "it is also linked from elsewhere, so removing it would free nothing",
  first: "nothing tells them apart",
};

/** "Glass (2019)", "Andor · S01E02", "Brazil (1985) · Director's Cut · part 2". */
export function groupTitle(g: DuplicateGroup): string {
  const parts = [g.year ? `${g.title} (${g.year})` : g.title];
  if (g.season !== undefined && g.episode !== undefined) {
    const two = (n: number) => String(n).padStart(2, "0");
    parts.push(`S${two(g.season)}E${two(g.episode)}`);
  }
  if (g.edition) parts.push(g.edition);
  if (g.part) parts.push(`part ${g.part}`);
  return parts.join(" · ");
}

/** "6 titles with more than one copy. Removing the extra copies would free 15.4 GB." */
export function summaryText(
  kind: DuplicateKind,
  groups: DuplicateGroup[],
  bytes: number,
): string {
  const n = groups.filter((g) => !g.ignored).length;
  if (n === 0) return "";
  const what =
    kind === "title"
      ? `${n} ${n === 1 ? "title has" : "titles have"} more than one copy.`
      : `${n} ${n === 1 ? "file exists" : "files exist"} more than once.`;
  return bytes > 0
    ? `${what} Removing the extra copies would free ${formatBytes(bytes)}.`
    : what;
}

function MemberRow({
  member,
  library,
  keeper,
  kind,
}: {
  member: DuplicateMember;
  library?: Library;
  /** The group's suggested keeper. */
  keeper?: DuplicateMember["file"];
  kind: DuplicateKind;
}) {
  const f = member.file;
  const folder = f.rel_path.includes("/")
    ? f.rel_path.slice(0, f.rel_path.lastIndexOf("/"))
    : "";
  const row = useRowLink(`/browse/${f.id}`);
  return (
    <tr {...row}>
      <td style={{ ...td, minWidth: 300 }}>
        <Link
          to={`/browse/${f.id}`}
          style={{
            color: "var(--color-text-primary)",
            textDecoration: "none",
            overflowWrap: "anywhere",
          }}
        >
          {f.name}
        </Link>
        <div style={{ ...muted, overflowWrap: "anywhere" }}>
          {[library?.name, folder].filter(Boolean).join(" / ")}
        </div>
        <div
          style={{ display: "flex", flexWrap: "wrap", gap: 6, marginTop: 4 }}
        >
          {member.keeper && (
            <span
              title={
                member.reason
                  ? `Suggested because ${reasonText[member.reason]}.`
                  : undefined
              }
            >
              <StatusPill tone="ok">Keep</StatusPill>
            </span>
          )}
          {f.owner_state === "untracked" && (
            <StatusPill tone="idle">
              {notInLabel(library?.source_name)}
            </StatusPill>
          )}
          {member.linked_paths.length > 0 && (
            <span title={member.linked_paths.join("\n")}>
              <StatusPill tone="idle">
                {member.linked_paths.length + 1} names, one file
              </StatusPill>
            </span>
          )}
        </div>
        {member.keeper && member.reason && (
          <div style={muted}>
            Suggested keeper: {reasonText[member.reason]}.
          </div>
        )}
        {!member.keeper && (
          <div style={{ marginTop: 8 }}>
            <MarkForRemoval
              file={f}
              sourceName={library?.source_name}
              linkedPaths={member.linked_paths}
              keep={keeper}
              reason={
                kind === "identical" ? "duplicate_identical" : "duplicate_title"
              }
            />
          </div>
        )}
      </td>
      <td style={{ ...td, minWidth: 220 }}>
        <div style={{ color: "var(--color-text-primary)" }}>
          {videoLine(f) || "Details not read yet"}
        </div>
        <div style={muted}>{audioLine(f)}</div>
      </td>
      <td
        style={{
          ...td,
          whiteSpace: "nowrap",
          textAlign: "right",
          fontVariantNumeric: "tabular-nums",
        }}
      >
        {formatBytes(f.size_bytes)}
      </td>
    </tr>
  );
}

function GroupCard({
  group,
  libraries,
}: {
  group: DuplicateGroup;
  libraries: Library[];
}) {
  const setIgnored = useSetIgnored();
  return (
    <section
      style={{
        ...card,
        padding: 0,
        marginBottom: 16,
        opacity: group.ignored ? 0.6 : 1,
      }}
    >
      <header
        style={{
          display: "flex",
          flexWrap: "wrap",
          alignItems: "center",
          gap: 12,
          padding: "12px 12px 10px",
        }}
      >
        <h2
          style={{
            margin: 0,
            fontSize: 15,
            fontWeight: 600,
            color: "var(--color-text-primary)",
          }}
        >
          {groupTitle(group)}
        </h2>
        <span style={{ fontSize: 13, color: "var(--color-text-secondary)" }}>
          {group.members.length} copies
          {group.reclaimable_bytes > 0
            ? ` · ${formatBytes(group.reclaimable_bytes)} in extra copies`
            : ""}
        </span>
        <button
          type="button"
          onClick={() => setIgnored.mutate({ group, ignored: !group.ignored })}
          disabled={setIgnored.isPending}
          title={
            group.ignored
              ? undefined
              : "For copies you keep on purpose. The files are not touched."
          }
          style={{ ...button, marginLeft: "auto" }}
        >
          {group.ignored ? "Show again" : "Ignore"}
        </button>
      </header>
      <TableScroll minWidth={680}>
        <table style={{ width: "100%", borderCollapse: "collapse" }}>
          <tbody>
            {group.members.map((m) => (
              <MemberRow
                key={m.file.id}
                member={m}
                keeper={group.members.find((k) => k.keeper)?.file}
                kind={group.kind}
                library={libraries.find((l) => l.id === m.file.library_id)}
              />
            ))}
          </tbody>
        </table>
      </TableScroll>
      <div
        style={{
          padding: 12,
          borderTop: "1px solid var(--color-border-subtle)",
        }}
      >
        <RemovalHelp
          label="How to remove the extra copies"
          removal={groupRemoval(
            group,
            (id) => libraries.find((l) => l.id === id)?.source_name,
          )}
        />
      </div>
    </section>
  );
}

export default function DuplicatesPage() {
  const [kind, setKind] = useState<DuplicateKind>("title");
  const [showIgnored, setShowIgnored] = useState(false);
  const duplicates = useDuplicates(kind, showIgnored);
  const libraries = useLibraries();
  const libs = libraries.data?.libraries ?? [];
  const groups = duplicates.data?.groups ?? [];

  const tab = (value: DuplicateKind, label: string) => (
    <button
      type="button"
      aria-pressed={kind === value}
      onClick={() => setKind(value)}
      style={{
        ...button,
        background:
          kind === value
            ? "var(--color-accent-muted, var(--color-bg-subtle))"
            : button.background,
        fontWeight: kind === value ? 600 : 400,
      }}
    >
      {label}
    </button>
  );

  return (
    <div style={{ padding: 24 }}>
      <PageHeader
        title="Duplicates"
        description="Videos you have more than once. Atlas does not remove anything; it can show you the command to do it yourself."
      />

      <div
        style={{
          display: "flex",
          flexWrap: "wrap",
          gap: 8,
          alignItems: "center",
          marginBottom: 12,
        }}
      >
        {tab("title", "Same title")}
        {tab("identical", "Identical files")}
        <label
          style={{
            marginLeft: "auto",
            display: "inline-flex",
            alignItems: "center",
            gap: 6,
            fontSize: 13,
            color: "var(--color-text-secondary)",
          }}
        >
          <input
            type="checkbox"
            checked={showIgnored}
            onChange={(e) => setShowIgnored(e.target.checked)}
          />
          Show ignored
        </label>
      </div>

      <p
        style={{
          margin: "0 0 12px",
          fontSize: 13,
          color: "var(--color-text-muted)",
          maxWidth: 760,
          lineHeight: 1.5,
        }}
      >
        {kind === "title"
          ? "The same movie, or the same episode, in more than one file. Different cuts of a film and the parts of a film split over several files are not counted."
          : "Files with the same size and the same fingerprint, taken from three samples of each file. That makes them almost certainly identical, but it is not proof."}
      </p>

      {duplicates.error && (
        <div
          role="alert"
          style={{
            ...card,
            marginBottom: 12,
            color: "var(--color-danger)",
            fontSize: 13,
          }}
        >
          {duplicates.error instanceof Error
            ? duplicates.error.message
            : "Could not look for duplicates."}
        </div>
      )}
      {duplicates.isLoading && (
        <p style={{ fontSize: 13, color: "var(--color-text-muted)" }}>
          Loading…
        </p>
      )}

      {duplicates.data &&
        summaryText(kind, groups, duplicates.data.reclaimable_bytes) && (
          <p
            style={{
              margin: "0 0 12px",
              fontSize: 13,
              color: "var(--color-text-primary)",
            }}
          >
            {summaryText(kind, groups, duplicates.data.reclaimable_bytes)}
          </p>
        )}

      {duplicates.data && groups.length === 0 && (
        <div style={{ ...card, padding: 32, textAlign: "center" }}>
          <p
            style={{
              margin: 0,
              fontSize: 14,
              fontWeight: 500,
              color: "var(--color-text-secondary)",
            }}
          >
            No duplicates found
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
            {kind === "title"
              ? "No title appears in more than one file. A file whose name gives no title and year cannot be matched."
              : "No two files have the same size and fingerprint. Files are fingerprinted during a scan."}
          </p>
        </div>
      )}

      {groups.map((g) => (
        <GroupCard key={g.key} group={g} libraries={libs} />
      ))}
    </div>
  );
}
