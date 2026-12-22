import { useCallback, useRef, useState, type ReactNode } from "react";
import Modal from "@beacon-shared/Modal";
import type { RenameChange } from "@/lib/names";

/** What a person is asked before an app renames. */
export interface RenameQuestion {
  title: string;
  /** One sentence on what will happen. */
  lead: string;
  /** Each folder and file name that changes, before and after. */
  changes: RenameChange[];
  /** What else to know: subtitles, taken names, who does the rename. */
  notes: string[];
  confirmLabel: string;
}

const MOST = 8; // changes shown; a series can have hundreds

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
 * The question before a rename, with each name before and after. `ask`
 * opens it and answers true when the person agrees; render `dialog`
 * somewhere in the page.
 */
export function useRenameDialog(): {
  ask: (q: RenameQuestion) => Promise<boolean>;
  dialog: ReactNode;
} {
  const [question, setQuestion] = useState<RenameQuestion>();
  const answer = useRef<(yes: boolean) => void>(undefined);
  const ask = useCallback(
    (q: RenameQuestion) =>
      new Promise<boolean>((resolve) => {
        answer.current = resolve;
        setQuestion(q);
      }),
    [],
  );
  const close = (yes: boolean) => {
    answer.current?.(yes);
    answer.current = undefined;
    setQuestion(undefined);
  };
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
          onClick={() => close(true)}
          style={{
            ...button,
            background: "var(--color-accent)",
            border: "none",
            color: "#fff",
            fontWeight: 600,
          }}
        >
          {question.confirmLabel}
        </button>
      </div>
    </Modal>
  );
  return { ask, dialog };
}
