import { RefreshCw } from "lucide-react";
import PageHeader from "@beacon-shared/PageHeader";
import { card, sectionHeader } from "@/lib/styles";
import { formatBytes, timeAgo } from "@/lib/utils";
import StatusPill, { type Tone } from "@/components/StatusPill";
import { useConfirm } from "@beacon-shared/ConfirmDialog";
import {
  useKeepLibrary,
  useLibraries,
  useRemoveLibrary,
  useSources,
  useStartScan,
  useSyncSources,
  type Library,
  type LibraryState,
  type Source,
  type SourcesAnswer,
} from "@/api/libraries";

const mono = {
  fontFamily: "var(--font-mono, monospace)",
  fontSize: 12,
} as const;
const hint = {
  margin: "6px 0 0",
  fontSize: 12,
  lineHeight: 1.5,
  color: "var(--color-text-muted)",
} as const;

export function libraryStateSummary(state: LibraryState): {
  tone: Tone;
  label: string;
} {
  switch (state) {
    case "ok":
      return { tone: "ok", label: "Ready" };
    case "unreachable":
      return { tone: "bad", label: "Cannot be reached" };
    case "empty":
      return { tone: "warn", label: "Empty" };
    case "excluded":
      return { tone: "idle", label: "Excluded" };
    default:
      return { tone: "idle", label: "Not checked yet" };
  }
}

export function sourceSummary(s: Source): { tone: Tone; label: string } {
  if (s.status === "unregistered")
    return { tone: "bad", label: "No longer in Pulse" };
  if (s.sync_error) return { tone: "bad", label: "Did not answer" };
  if (s.status === "online") return { tone: "ok", label: "Online" };
  if (s.status === "offline") return { tone: "bad", label: "Offline" };
  if (s.status === "degraded") return { tone: "warn", label: "Degraded" };
  return { tone: "idle", label: "Unknown" };
}

const kindLabel = { tv: "TV", movies: "Movies" } as const;

/** Why there is nothing to show, or null when there is. */
export function emptyReason(a: SourcesAnswer): string | null {
  if (a.sources.length > 0) return null;
  if (!a.pulse_enabled) {
    return "Atlas finds your libraries through Pulse, and no Pulse address is set. Set ATLAS_PULSE_URL and ATLAS_PULSE_API_KEY, then restart Atlas.";
  }
  if (a.last_sync_error) {
    return `Atlas could not ask Pulse for your apps: ${a.last_sync_error}`;
  }
  if (!a.last_sync_at) return "Atlas is asking Pulse for your apps.";
  return "Pulse lists no app that manages a library. Once Pilot or Prism is registered with Pulse, its libraries appear here.";
}

/** What a library holds, from its last scan, in one line. */
export function contentsText(lib: Library): string {
  if (lib.scanning && lib.scan_stage === "fingerprints") {
    return `Fingerprinting… ${lib.probe_done.toLocaleString("en-US")} of ${lib.probe_total.toLocaleString("en-US")} videos`;
  }
  if (lib.scanning && lib.scan_stage === "details") {
    return `Reading track details… ${lib.probe_done.toLocaleString("en-US")} of ${lib.probe_total.toLocaleString("en-US")} videos`;
  }
  if (lib.scanning) {
    return lib.scan_found > 0
      ? `Scanning… ${lib.scan_found.toLocaleString("en-US")} files so far`
      : "Scanning…";
  }
  if (!lib.last_scan_at) {
    return lib.state === "ok" ? "Not scanned yet" : "Not scanned";
  }
  const files = lib.file_count.toLocaleString("en-US");
  const videos = lib.video_count.toLocaleString("en-US");
  return `${videos} ${lib.video_count === 1 ? "video" : "videos"} · ${files} ${lib.file_count === 1 ? "file" : "files"} · ${formatBytes(lib.total_bytes)} · scanned ${timeAgo(lib.last_scan_at)}`;
}

/** Why a library has no owner, in words; null while it has one. */
export function ownerProblemText(lib: Library): string | null {
  switch (lib.owner_problem) {
    case "unlisted":
      return `${capitalize(lib.source_name)} no longer lists this library.`;
    case "source_gone":
      return `${capitalize(lib.source_name)}, the app that managed this library, is no longer registered with Pulse.`;
    default:
      return null;
  }
}

function capitalize(s: string): string {
  return s ? s[0].toUpperCase() + s.slice(1) : s;
}

/** "1 folder could not be read", "3 folders could not be read". */
export function unreadableHeading(n: number): string {
  return n === 1
    ? "1 folder could not be read"
    : `${n.toLocaleString("en-US")} folders could not be read`;
}

/** Every folder the last scans could not read, across the libraries. */
function UnreadableFolders({ libs }: { libs: Library[] }) {
  const rows = libs.flatMap((l) =>
    l.unreadable_folders.map((f) => ({ ...f, library: l.name })),
  );
  if (rows.length === 0) return null;
  return (
    <section
      style={{
        ...card,
        marginBottom: 16,
        borderColor: "var(--color-warning)",
      }}
      aria-labelledby="lib-unreadable"
    >
      <p
        id="lib-unreadable"
        role="alert"
        style={{
          margin: 0,
          fontSize: 14,
          fontWeight: 600,
          color: "var(--color-text-primary)",
        }}
      >
        {unreadableHeading(rows.length)}
      </p>
      <p style={hint}>
        Atlas left these folders out of the last scan, so files in them are not
        listed. Files it already knew there are kept as they were. Check that
        the user Atlas runs as may read each folder, then scan again.
      </p>
      {rows.map((f) => (
        <div
          key={f.path}
          style={{
            marginTop: 10,
            paddingTop: 10,
            borderTop: "1px solid var(--color-border-subtle)",
          }}
        >
          <p
            style={{
              ...mono,
              margin: 0,
              color: "var(--color-text-primary)",
              overflowWrap: "anywhere",
            }}
          >
            {f.path}
          </p>
          <p style={{ ...hint, margin: "2px 0 0" }}>
            {f.library} · {f.detail} · first seen {timeAgo(f.since)}
          </p>
        </div>
      ))}
    </section>
  );
}

const button = {
  padding: "6px 12px",
  fontSize: 13,
  borderRadius: 6,
  border: "1px solid var(--color-border-default)",
  background: "var(--color-bg-elevated)",
  color: "var(--color-text-primary)",
  cursor: "pointer",
} as const;

function LibraryCard({ lib }: { lib: Library }) {
  const s = libraryStateSummary(lib.state);
  const problem = ownerProblemText(lib);
  const confirm = useConfirm();
  const keep = useKeepLibrary();
  const remove = useRemoveLibrary();
  const busy = keep.isPending || remove.isPending;
  const failure = keep.error ?? remove.error;

  async function onRemove() {
    const ok = await confirm({
      title: `Remove ${lib.name} from Atlas?`,
      message:
        "Atlas forgets this library and everything it recorded about its files. The files themselves are not touched.",
      confirmLabel: "Remove from Atlas",
    });
    if (ok) remove.mutate(lib.id);
  }

  return (
    <section
      style={
        lib.needs_attention
          ? { ...card, borderColor: "var(--color-warning)" }
          : card
      }
      aria-label={lib.name}
    >
      <div
        style={{
          display: "flex",
          flexWrap: "wrap",
          alignItems: "center",
          gap: 8,
        }}
      >
        <span
          style={{
            fontSize: 14,
            fontWeight: 600,
            color: "var(--color-text-primary)",
          }}
        >
          {lib.name}
        </span>
        {lib.needs_attention && (
          <StatusPill tone="warn">Needs attention</StatusPill>
        )}
        {lib.kept && <StatusPill tone="idle">Kept without an owner</StatusPill>}
        <StatusPill tone={s.tone}>
          {problem ? `Folder: ${s.label.toLowerCase()}` : s.label}
        </StatusPill>
      </div>
      <p
        style={{
          margin: "6px 0 0",
          fontSize: 12,
          color: "var(--color-text-secondary)",
        }}
      >
        {kindLabel[lib.kind] ?? lib.kind} library from {lib.source_name}
      </p>
      <p
        style={{
          ...mono,
          margin: "6px 0 0",
          color: "var(--color-text-secondary)",
          overflowWrap: "anywhere",
        }}
      >
        {lib.root_path}
      </p>
      {lib.state_detail && <p style={hint}>{lib.state_detail}</p>}
      <p
        style={{
          margin: "10px 0 0",
          fontSize: 13,
          color: "var(--color-text-primary)",
        }}
      >
        {contentsText(lib)}
      </p>
      {lib.ownership_error && (
        <p role="alert" style={{ ...hint, color: "var(--color-warning)" }}>
          Could not compare with {lib.source_name}: {lib.ownership_error}
          {lib.ownership_at
            ? " The tags in Browse are from the last time it worked."
            : ""}
        </p>
      )}
      {lib.last_scan_error && !lib.scanning && (
        <p role="alert" style={{ ...hint, color: "var(--color-warning)" }}>
          Last scan: {lib.last_scan_error}
        </p>
      )}

      {problem && (
        <div
          style={{
            marginTop: 12,
            paddingTop: 12,
            borderTop: "1px solid var(--color-border-subtle)",
          }}
        >
          <p
            style={{
              margin: 0,
              fontSize: 13,
              lineHeight: 1.5,
              color: "var(--color-text-primary)",
            }}
          >
            {problem}{" "}
            {lib.kept
              ? "You chose to keep it. Atlas still holds everything it recorded about it."
              : "Atlas still holds everything it recorded about it. Keep it, or remove it from Atlas?"}
          </p>
          <p style={hint}>
            Neither choice changes any file on disk. If the app lists the
            library again, it goes back to normal.
          </p>
          <div
            style={{ display: "flex", flexWrap: "wrap", gap: 8, marginTop: 10 }}
          >
            {!lib.kept && (
              <button
                type="button"
                style={button}
                disabled={busy}
                onClick={() => keep.mutate(lib.id)}
              >
                Keep in Atlas
              </button>
            )}
            <button
              type="button"
              style={{ ...button, color: "var(--color-danger)" }}
              disabled={busy}
              onClick={() => void onRemove()}
            >
              Remove from Atlas
            </button>
          </div>
          {failure && (
            <p role="alert" style={{ ...hint, color: "var(--color-danger)" }}>
              {failure instanceof Error
                ? failure.message
                : "That did not work."}
            </p>
          )}
        </div>
      )}
    </section>
  );
}

export default function LibrariesPage() {
  const sources = useSources();
  const libraries = useLibraries();
  const sync = useSyncSources();
  const scan = useStartScan();

  const error = sources.error ?? libraries.error ?? sync.error ?? scan.error;
  const reason = sources.data ? emptyReason(sources.data) : null;
  // Libraries waiting for a decision come first.
  const libs = [...(libraries.data?.libraries ?? [])].sort(
    (a, b) => Number(b.needs_attention) - Number(a.needs_attention),
  );
  const waiting = libs.filter((l) => l.needs_attention).length;
  const scanningNow = libs.some((l) => l.scanning);

  return (
    <div style={{ padding: 24, maxWidth: 900 }}>
      <PageHeader
        title="Libraries"
        description="The libraries Pilot and Prism manage, and whether Atlas can see each one."
        action={
          <span style={{ display: "inline-flex", gap: 8 }}>
            <button
              type="button"
              onClick={() => scan.mutate()}
              disabled={scan.isPending || scanningNow}
              style={{
                ...button,
                opacity: scan.isPending || scanningNow ? 0.6 : 1,
              }}
            >
              {scanningNow ? "Scanning…" : "Scan files now"}
            </button>
            <button
              type="button"
              onClick={() => sync.mutate()}
              disabled={sync.isPending}
              style={{
                display: "inline-flex",
                alignItems: "center",
                gap: 6,
                padding: "6px 12px",
                fontSize: 13,
                borderRadius: 6,
                border: "1px solid var(--color-border-default)",
                background: "var(--color-bg-elevated)",
                color: "var(--color-text-primary)",
                cursor: sync.isPending ? "default" : "pointer",
                opacity: sync.isPending ? 0.6 : 1,
              }}
            >
              <RefreshCw size={14} strokeWidth={1.75} />
              {sync.isPending ? "Checking…" : "Check again"}
            </button>
          </span>
        }
      />

      {error && (
        <div
          role="alert"
          style={{
            ...card,
            marginBottom: 16,
            color: "var(--color-danger)",
            fontSize: 13,
          }}
        >
          {error instanceof Error ? error.message : "Something went wrong."}
        </div>
      )}

      {(sources.isLoading || libraries.isLoading) && (
        <p style={{ fontSize: 13, color: "var(--color-text-muted)" }}>
          Loading…
        </p>
      )}

      {reason && (
        <div style={{ ...card, padding: 32, textAlign: "center" }}>
          <p
            style={{
              margin: 0,
              fontSize: 14,
              fontWeight: 500,
              color: "var(--color-text-secondary)",
            }}
          >
            No libraries yet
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
            {reason}
          </p>
        </div>
      )}

      {sources.data && sources.data.sources.length > 0 && (
        <>
          <UnreadableFolders libs={libs} />
          {waiting > 0 && (
            <p
              style={{
                margin: "0 0 12px",
                fontSize: 13,
                color: "var(--color-warning)",
              }}
            >
              {waiting === 1
                ? "1 library no longer has an owner and needs your decision."
                : `${waiting} libraries no longer have an owner and need your decision.`}
            </p>
          )}
          <div style={{ display: "flex", flexDirection: "column", gap: 12 }}>
            {libs.map((l) => (
              <LibraryCard key={l.id} lib={l} />
            ))}
            {libraries.data && libs.length === 0 && (
              <div
                style={{
                  ...card,
                  fontSize: 13,
                  color: "var(--color-text-muted)",
                }}
              >
                Your apps are connected but none has a library set up yet.
              </div>
            )}
          </div>

          <section
            style={{ ...card, marginTop: 24 }}
            aria-labelledby="lib-sources"
          >
            <p id="lib-sources" style={sectionHeader}>
              Where these come from
            </p>
            {sources.data.last_sync_error && (
              <p
                style={{
                  ...hint,
                  margin: "0 0 4px",
                  color: "var(--color-danger)",
                }}
              >
                Atlas could not ask Pulse for your apps:{" "}
                {sources.data.last_sync_error}
              </p>
            )}
            {sources.data.sources.map((s) => {
              const sum = sourceSummary(s);
              return (
                <div
                  key={s.id}
                  style={{
                    display: "flex",
                    flexWrap: "wrap",
                    alignItems: "baseline",
                    gap: "4px 12px",
                    padding: "10px 0",
                    borderTop: "1px solid var(--color-border-subtle)",
                    fontSize: 13,
                  }}
                >
                  <span
                    style={{
                      flex: "0 0 120px",
                      color: "var(--color-text-primary)",
                      textTransform: "capitalize",
                    }}
                  >
                    {s.name}
                  </span>
                  <StatusPill tone={sum.tone}>{sum.label}</StatusPill>
                  <span
                    style={{ ...mono, color: "var(--color-text-secondary)" }}
                  >
                    {s.api_url}
                  </span>
                  {s.sync_error && (
                    <p style={{ ...hint, flexBasis: "100%", margin: 0 }}>
                      {s.sync_error}
                    </p>
                  )}
                </div>
              );
            })}
          </section>
        </>
      )}
    </div>
  );
}
