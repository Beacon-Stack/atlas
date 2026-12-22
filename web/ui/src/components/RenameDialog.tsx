import { useCallback, useRef, useState, type ReactNode } from "react";
import Modal from "@beacon-shared/Modal";
import { formatBytes } from "@beacon-shared/utils";
import type { JunkFile, JunkKind } from "@/api/cleanup";
import type { RenameChange } from "@/lib/names";

/** What a person is asked before an app renames. */
export interface RenameQuestion {
  title: string;
  /** One sentence on what will happen. */
  lead: string;
  /** Each folder and file name that changes, before and after. */
  changes: RenameChange[];
  /** Nothing is renamed: the question is only about removing clutter. */
  cleanupOnly?: boolean;
  /**
   * Clutter in the title's folder that the app can move to its recycle
   * bin. Each file is listed with a checkbox, ticked to begin with.
   */
  junk?: JunkFile[];
  /** The app that would remove it, for the wording. */
  app?: string;
  /** What else to know: subtitles, taken names, who does the rename. */
  notes: string[];
  confirmLabel: string;
}

const MOST = 8; // changes shown; a series can have hundreds
const MOST_JUNK = 8; // files shown per kind until "Show all"

const kinds: { kind: JunkKind; label: string }[] = [
  { kind: "text", label: "Text and leftovers" },
  { kind: "sample", label: "Sample videos" },
  { kind: "archive", label: "Archive parts" },
  { kind: "image", label: "Images" },
];

const files = (n: number) => (n === 1 ? "1 file" : `${n} files`);

/** The label of the button that agrees, given what is ticked. */
export function confirmLabel(q: RenameQuestion, ticked: number): string {
  if (q.cleanupOnly) return `Remove ${files(ticked)}`;
  return ticked > 0
    ? `${q.confirmLabel} and remove ${files(ticked)}`
    : q.confirmLabel;
}

const link = {
  background: "none",
  border: "none",
  padding: 0,
  fontSize: 12,
  color: "var(--color-accent)",
  cursor: "pointer",
} as const;

function JunkList({
  junk,
  app,
  ticked,
  setTicked,
  alone,
}: {
  junk: JunkFile[];
  app: string;
  ticked: Set<string>;
  setTicked: (next: Set<string>) => void;
  /** Nothing is renamed; the list is the whole question. */
  alone: boolean;
}) {
  const [open, setOpen] = useState<Set<JunkKind>>(new Set());
  const toggle = (ids: string[], on: boolean) => {
    const next = new Set(ticked);
    for (const id of ids) {
      if (on) next.add(id);
      else next.delete(id);
    }
    setTicked(next);
  };
  const chosen = junk.filter((j) => ticked.has(j.file_id));
  const freed = chosen.reduce((n, j) => n + (j.linked ? 0 : j.size_bytes), 0);
  return (
    <div style={{ marginTop: 18 }}>
      <div style={{ display: "flex", alignItems: "baseline", gap: 12 }}>
        <div style={label}>
          {alone ? "Remove from this folder" : "Also remove from this folder"}
        </div>
        <button
          type="button"
          style={link}
          onClick={() => setTicked(new Set(junk.map((j) => j.file_id)))}
        >
          Select all
        </button>
        <button type="button" style={link} onClick={() => setTicked(new Set())}>
          Select none
        </button>
      </div>
      {kinds.map(({ kind, label: kindLabel }) => {
        const group = junk.filter((j) => j.kind === kind);
        if (group.length === 0) return null;
        const ids = group.map((j) => j.file_id);
        const on = ids.filter((id) => ticked.has(id)).length;
        const shown = open.has(kind) ? group : group.slice(0, MOST_JUNK);
        const size = group.reduce((n, j) => n + j.size_bytes, 0);
        return (
          <fieldset
            key={kind}
            style={{ border: "none", margin: "10px 0 0", padding: 0 }}
          >
            <legend style={{ padding: 0 }}>
              <label style={{ ...name, display: "flex", gap: 8 }}>
                <input
                  type="checkbox"
                  checked={on === ids.length}
                  ref={(el) => {
                    if (el) el.indeterminate = on > 0 && on < ids.length;
                  }}
                  onChange={(e) => toggle(ids, e.target.checked)}
                />
                <span style={{ color: "var(--color-text-primary)" }}>
                  {kindLabel}
                </span>
                <span style={{ color: "var(--color-text-muted)" }}>
                  {files(group.length)}, {formatBytes(size)}
                </span>
              </label>
            </legend>
            {shown.map((j) => (
              <label
                key={j.file_id}
                style={{
                  ...name,
                  display: "flex",
                  gap: 8,
                  margin: "4px 0 0 22px",
                  color: "var(--color-text-secondary)",
                }}
              >
                <input
                  type="checkbox"
                  aria-label={j.name}
                  checked={ticked.has(j.file_id)}
                  onChange={(e) => toggle([j.file_id], e.target.checked)}
                />
                <span style={{ flex: 1 }}>
                  {j.name}
                  {j.linked && (
                    <span style={{ color: "var(--color-text-muted)" }}>
                      {" "}
                      (has another name elsewhere: removing it frees no space)
                    </span>
                  )}
                </span>
                <span
                  style={{
                    color: "var(--color-text-muted)",
                    whiteSpace: "nowrap",
                  }}
                >
                  {formatBytes(j.size_bytes)}
                </span>
              </label>
            ))}
            {group.length > shown.length && (
              <button
                type="button"
                style={{ ...link, margin: "6px 0 0 22px" }}
                onClick={() => setOpen(new Set(open).add(kind))}
              >
                Show all {group.length}
              </button>
            )}
          </fieldset>
        );
      })}
      <p style={text}>
        {chosen.length === 0
          ? "No file is ticked, so none is removed."
          : `${app} moves ${
              chosen.length === 1
                ? "this 1 file"
                : `these ${chosen.length} files`
            } to its recycle bin, which frees ${formatBytes(freed)} once the bin is emptied. Until then each can be put back by hand.`}
      </p>
    </div>
  );
}

const label = {
  fontSize: 11,
  fontWeight: 600,
  letterSpacing: "0.04em",
  textTransform: "uppercase",
  color: "var(--color-text-muted)",
} as const;

const name = {
  margin: 0,
  fontSize: 13,
  lineHeight: 1.45,
  overflowWrap: "anywhere",
} as const;

const text = {
  margin: "10px 0 0",
  fontSize: 13,
  lineHeight: 1.5,
  color: "var(--color-text-secondary)",
} as const;

function Change({ change }: { change: RenameChange }) {
  const here = "(directly in the library folder)";
  return (
    <div
      style={{
        padding: "10px 12px",
        borderRadius: 6,
        border: "1px solid var(--color-border-subtle)",
        background: "var(--color-bg-elevated)",
      }}
    >
      <div style={label}>{change.what === "folder" ? "Folder" : "File"}</div>
      <dl
        style={{
          display: "grid",
          gridTemplateColumns: "auto 1fr",
          gap: "4px 12px",
          margin: "6px 0 0",
        }}
      >
        <dt style={{ ...name, color: "var(--color-text-muted)" }}>Before</dt>
        <dd style={{ ...name, color: "var(--color-text-secondary)" }}>
          {change.from || here}
        </dd>
        <dt style={{ ...name, color: "var(--color-text-muted)" }}>After</dt>
        <dd style={{ ...name, color: "var(--color-text-primary)" }}>
          {change.to || here}
        </dd>
      </dl>
    </div>
  );
}

/**
 * The question before a rename, with each name before and after, and
 * the clutter that can be removed with it. `ask` opens it and answers
 * with the ids of the files ticked for removal (none: an empty list)
 * when the person agrees, or null when they do not. Render `dialog`
 * somewhere in the page.
 */
export function useRenameDialog(): {
  ask: (q: RenameQuestion) => Promise<string[] | null>;
  dialog: ReactNode;
} {
  const [question, setQuestion] = useState<RenameQuestion>();
  const [ticked, setTicked] = useState<Set<string>>(new Set());
  const answer = useRef<(ids: string[] | null) => void>(undefined);
  const ask = useCallback(
    (q: RenameQuestion) =>
      new Promise<string[] | null>((resolve) => {
        answer.current = resolve;
        setTicked(new Set((q.junk ?? []).map((j) => j.file_id)));
        setQuestion(q);
      }),
    [],
  );
  const close = (yes: boolean) => {
    // In the order of the list, not of the ticking.
    const ids = (question?.junk ?? [])
      .map((j) => j.file_id)
      .filter((id) => ticked.has(id));
    answer.current?.(yes ? ids : null);
    answer.current = undefined;
    setQuestion(undefined);
  };
  const junk = question?.junk ?? [];
  const nothingToDo = !!question?.cleanupOnly && ticked.size === 0;
  const button = {
    borderRadius: 6,
    padding: "6px 14px",
    fontSize: 13,
    cursor: "pointer",
  } as const;
  const more = question ? question.changes.length - MOST : 0;

  const dialog = question && (
    <Modal onClose={() => close(false)} width={620}>
      <div style={{ padding: 24, overflowY: "auto" }}>
        <h3
          style={{
            margin: 0,
            fontSize: 15,
            fontWeight: 600,
            color: "var(--color-text-primary)",
          }}
        >
          {question.title}
        </h3>
        <p style={text}>{question.lead}</p>
        <div
          style={{
            display: "flex",
            flexDirection: "column",
            gap: 8,
            marginTop: 14,
          }}
        >
          {question.changes.slice(0, MOST).map((c) => (
            <Change key={`${c.what}:${c.from}`} change={c} />
          ))}
        </div>
        {more > 0 && (
          <p style={text}>And {more} more, as listed on the Names page.</p>
        )}
        {junk.length > 0 && (
          <JunkList
            junk={junk}
            app={question.app ?? "The app"}
            ticked={ticked}
            setTicked={setTicked}
            alone={!!question.cleanupOnly}
          />
        )}
        {question.notes.map((n) => (
          <p key={n} style={text}>
            {n}
          </p>
        ))}
      </div>
      <div
        style={{
          display: "flex",
          justifyContent: "flex-end",
          gap: 8,
          padding: "12px 24px",
          borderTop: "1px solid var(--color-border-subtle)",
        }}
      >
        <button
          type="button"
          onClick={() => close(false)}
          style={{
            ...button,
            background: "var(--color-bg-elevated)",
            border: "1px solid var(--color-border-default)",
            color: "var(--color-text-secondary)",
          }}
        >
          Cancel
        </button>
        <button
          type="button"
          autoFocus
          disabled={nothingToDo}
          onClick={() => close(true)}
          style={{
            ...button,
            background: "var(--color-accent)",
            border: "none",
            color: "#fff",
            fontWeight: 600,
            opacity: nothingToDo ? 0.5 : 1,
          }}
        >
          {confirmLabel(question, ticked.size)}
        </button>
      </div>
    </Modal>
  );
  return { ask, dialog };
}
