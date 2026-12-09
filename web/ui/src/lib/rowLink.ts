import type { MouseEvent } from "react";
import { useNavigate } from "react-router-dom";

/**
 * Makes a whole table row open a page, so the small link inside it is
 * not the only target. The link stays, for the keyboard and for opening
 * in a new tab. A click on a link or button inside the row is left to
 * it, and dragging to select text does not navigate.
 */
export function useRowLink(to: string) {
  const navigate = useNavigate();
  return {
    className: "row-link",
    onClick: (e: MouseEvent<HTMLTableRowElement>) => {
      if (e.defaultPrevented || e.button !== 0) return;
      if ((e.target as HTMLElement).closest("a, button, input, select")) return;
      if (window.getSelection()?.toString()) return;
      if (e.metaKey || e.ctrlKey) {
        window.open(to, "_blank", "noopener");
        return;
      }
      void navigate(to);
    },
  };
}
