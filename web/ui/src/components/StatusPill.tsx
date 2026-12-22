import type { ReactNode } from "react";

export type Tone = "ok" | "warn" | "bad" | "idle";

const toneColor: Record<Tone, string> = {
  ok: "var(--color-success)",
  warn: "var(--color-warning)",
  bad: "var(--color-danger)",
  idle: "var(--color-text-muted)",
};

/** A short coloured status label. */
export default function StatusPill({
  tone,
  children,
}: {
  tone: Tone;
  children: ReactNode;
}) {
  const color = toneColor[tone];
  return (
    <span
      style={{
        display: "inline-flex",
        alignItems: "center",
        padding: "2px 8px",
        borderRadius: 4,
        fontSize: 12,
        fontWeight: 500,
        whiteSpace: "nowrap",
        color,
        background:
          tone === "idle"
            ? "var(--color-bg-subtle)"
            : `color-mix(in srgb, ${color} 12%, transparent)`,
      }}
    >
      {children}
    </span>
  );
}
