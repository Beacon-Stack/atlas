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

const MOST = 8; // renames shown; a series can have hundreds

const kindLabel: Record<JunkKind, string> = {
  text: "Text",
  sample: "Sample",
  archive: "Archive",
  image: "Image",
};
const kindOrder: JunkKind[] = ["text", "sample", "archive", "image"];

const files = (n: number) => (n === 1 ? "1 file" : `${n} files`);

/** The label of the button that agrees, given what is ticked. */
export function confirmLabel(q: RenameQuestion, ticked: number): string {
  if (q.cleanupOnly) return `Remove ${files(ticked)}`;
  return ticked > 0
    ? `${q.confirmLabel} and remove ${files(ticked)}`
    : q.confirmLabel;
}

const heading = {
  margin: "20px 0 8px",
  fontSize: 11,
  fontWeight: 600,
  letterSpacing: "0.04em",
  textTransform: "uppercase",
  color: "var(--color-text-muted)",
} as const;

const frame = {
  border: "1px solid var(--color-border-subtle)",
  borderRadius: 6,
  overflow: "hidden",
} as const;

const table = {
  width: "100%",
  borderCollapse: "collapse",
  fontSize: 13,
  tableLayout: "fixed",
} as const;

const th = {
  padding: "7px 12px",
  fontSize: 12,
  fontWeight: 500,
  textAlign: "left",
  color: "var(--color-text-muted)",
  background: "var(--color-bg-elevated)",
  position: "sticky",
  top: 0,
} as const;

const td = {
  padding: "7px 12px",
  borderTop: "1px solid var(--color-border-subtle)",
  verticalAlign: "top",
  overflowWrap: "anywhere",
  lineHeight: 1.4,
} as const;

const text = {
  margin: "10px 0 0",
  fontSize: 13,
  lineHeight: 1.5,
  color: "var(--color-text-secondary)",
} as const;

const here = "(the library folder)";

/** What is renamed: one row per folder or file, before and after. */
function Renames({ changes }: { changes: RenameChange[] }) {
  const more = changes.length - MOST;
  return (
    <>
      <h4 style={heading}>Rename</h4>
      <div style={frame}>
        <table style={table} aria-label="What is renamed">
          <colgroup>
            <col style={{ width: 70 }} />
            <col />
            <col />
          </colgroup>
          <thead>
            <tr>
              <th style={th} />
              <th style={th}>Before</th>
              <th style={th}>After</th>
            </tr>
          </thead>
          <tbody>
            {changes.slice(0, MOST).map((c) => (
              <tr key={`${c.what}:${c.from}`}>
                <td style={{ ...td, color: "var(--color-text-muted)" }}>
                  {c.what === "folder" ? "Folder" : "File"}
                </td>
                <td style={{ ...td, color: "var(--color-text-secondary)" }}>
                  {c.from || here}
                </td>
                <td style={{ ...td, color: "var(--color-text-primary)" }}>
                  {c.to || here}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {more > 0 && (
        <p style={text}>And {more} more, as listed on the Names page.</p>
      )}
    </>
  );
}

/** The clutter that can go: one row per file, with a checkbox. */
function Removals({
  junk,
  app,
  ticked,
  setTicked,
}: {
  junk: JunkFile[];
  app: string;
  ticked: Set<string>;
  setTicked: (next: Set<string>) => void;
}) {
  const rows = [...junk].sort(
    (a, b) =>
      kindOrder.indexOf(a.kind) - kindOrder.indexOf(b.kind) ||
      a.name.localeCompare(b.name),
  );
  const chosen = junk.filter((j) => ticked.has(j.file_id));
  const freed = chosen.reduce((n, j) => n + (j.linked ? 0 : j.size_bytes), 0);
  const all = chosen.length === junk.length;
  const toggle = (id: string, on: boolean) => {
    const next = new Set(ticked);
    if (on) next.add(id);
    else next.delete(id);
    setTicked(next);
  };
  return (
    <>
      <h4 style={heading}>Remove</h4>
      <div style={{ ...frame, maxHeight: 264, overflowY: "auto" }}>
        <table style={table} aria-label="Files to remove">
          <colgroup>
            <col style={{ width: 38 }} />
            <col />
            <col style={{ width: 84 }} />
            <col style={{ width: 84 }} />
          </colgroup>
          <thead>
            <tr>
              <th style={th}>
                <input
                  type="checkbox"
                  aria-label="All files"
                  checked={all}
                  ref={(el) => {
                    if (el) el.indeterminate = chosen.length > 0 && !all;
                  }}
                  onChange={(e) =>
                    setTicked(
                      new Set(
                        e.target.checked ? junk.map((j) => j.file_id) : [],
                      ),
                    )
                  }
                />
              </th>
              <th style={th}>File</th>
              <th style={th}>Kind</th>
              <th style={{ ...th, textAlign: "right" }}>Size</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((j) => {
              const on = ticked.has(j.file_id);
              return (
                <tr key={j.file_id}>
                  <td style={td}>
                    <input
                      type="checkbox"
                      aria-label={j.name}
                      checked={on}
                      onChange={(e) => toggle(j.file_id, e.target.checked)}
                    />
                  </td>
                  <td
                    style={{
                      ...td,
                      color: on
                        ? "var(--color-text-primary)"
                        : "var(--color-text-muted)",
                    }}
                  >
                    {j.name}
                  </td>
                  <td style={{ ...td, color: "var(--color-text-secondary)" }}>
                    {kindLabel[j.kind]}
                  </td>
                  <td
                    style={{
                      ...td,
                      textAlign: "right",
                      whiteSpace: "nowrap",
                      color: "var(--color-text-secondary)",
                    }}
                    title={
                      j.linked
                        ? "This file has another name elsewhere, so removing it frees no space."
                        : undefined
                    }
                  >
                    {formatBytes(j.size_bytes)}
                    {j.linked && " *"}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <p style={text}>
        {chosen.length === 0
          ? "No file is ticked, so none is removed."
          : `${chosen.length} of ${junk.length} ticked. ${app} moves them to its recycle bin, which frees ${formatBytes(freed)} once the bin is emptied.`}
      </p>
      {junk.some((j) => j.linked) && (
        <p style={{ ...text, marginTop: 4, fontSize: 12 }}>
          * has another name elsewhere, so removing it frees no space.
        </p>
      )}
    </>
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

  const dialog = question && (
    <Modal onClose={() => close(false)} width={720}>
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
        {question.changes.length > 0 && <Renames changes={question.changes} />}
        {junk.length > 0 && (
          <Removals
            junk={junk}
            app={question.app ?? "The app"}
            ticked={ticked}
            setTicked={setTicked}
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
