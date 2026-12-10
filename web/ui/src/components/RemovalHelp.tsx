import { useState } from "react";
import { toast } from "sonner";
import type { Removal } from "@/lib/removal";

const button = {
  height: 30,
  padding: "0 12px",
  fontSize: 13,
  borderRadius: 6,
  border: "1px solid var(--color-border-default)",
  background: "var(--color-bg-elevated)",
  color: "var(--color-text-primary)",
  cursor: "pointer",
} as const;

const text = {
  margin: "8px 0 0",
  fontSize: 13,
  lineHeight: 1.5,
  color: "var(--color-text-secondary)",
} as const;

/**
 * A button that shows how to remove files by hand: the command to copy,
 * and what to know first. Atlas itself removes nothing.
 */
export default function RemovalHelp({
  label,
  removal,
}: {
  /** The button's text: "How to remove this file". */
  label: string;
  removal: Removal;
}) {
  const [open, setOpen] = useState(false);
  const script = removal.commands.join("\n");

  async function copy() {
    try {
      await navigator.clipboard.writeText(script);
      toast.success("Command copied");
    } catch {
      toast.error("Could not copy. Select the command and copy it by hand.");
    }
  }

  return (
    <div>
      <button
        type="button"
        style={button}
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        {label}
      </button>
      {open && (
        <div style={{ marginTop: 4 }}>
          {removal.notes.map((n) => (
            <p key={n} style={text}>
              {n}
            </p>
          ))}
          {script && (
            <>
              <p style={text}>
                Atlas does not remove files. Run this yourself in a terminal on
                the machine that holds the library. It cannot be undone. The
                path is the one Atlas sees; outside its container the first part
                may differ (for example /mnt/media in place of /data).
              </p>
              <pre
                aria-label="Command"
                style={{
                  margin: "8px 0",
                  padding: 12,
                  borderRadius: 6,
                  background: "var(--color-bg-base)",
                  border: "1px solid var(--color-border-subtle)",
                  color: "var(--color-text-primary)",
                  fontFamily: "var(--font-mono, monospace)",
                  fontSize: 12,
                  lineHeight: 1.6,
                  whiteSpace: "pre-wrap",
                  overflowWrap: "anywhere",
                }}
              >
                {script}
              </pre>
              <button type="button" style={button} onClick={() => void copy()}>
                Copy command
              </button>
            </>
          )}
        </div>
      )}
    </div>
  );
}
