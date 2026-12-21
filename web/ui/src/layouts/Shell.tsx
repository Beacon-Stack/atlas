import { useEffect, useState } from "react";
import {
  ChartPie,
  Copy,
  FileText,
  LibraryBig,
  ListChecks,
  LogOut,
  Map as MapIcon,
  Server,
  ShieldCheck,
  TextCursorInput,
  Table2,
} from "lucide-react";
import Shell, { type NavItem } from "@beacon-shared/Shell";
import { applyTheme } from "@/theme";
import { getAuthStatus, logout } from "@/lib/auth";

const mainNav: NavItem[] = [
  { to: "/", icon: LibraryBig, label: "Libraries" },
  { to: "/browse", icon: Table2, label: "Browse" },
  { to: "/duplicates", icon: Copy, label: "Duplicates" },
  { to: "/names", icon: TextCursorInput, label: "Names" },
  { to: "/findings", icon: ListChecks, label: "Findings" },
  { to: "/reports", icon: ChartPie, label: "Reports" },
];

const settingsNav: NavItem[] = [
  { to: "/settings/security", icon: ShieldCheck, label: "Security" },
  { to: "/settings/system", icon: Server, label: "System" },
  { to: "/settings/system/logs", icon: FileText, label: "Logs" },
];

function AppIcon() {
  return (
    <div
      aria-hidden
      style={{
        width: 32,
        height: 32,
        borderRadius: 8,
        background: "var(--color-accent)",
        color: "var(--color-accent-fg)",
        display: "flex",
        alignItems: "center",
        justifyContent: "center",
        flexShrink: 0,
      }}
    >
      <MapIcon size={18} strokeWidth={2} />
    </div>
  );
}

// Only a login session can be logged out of. On the local network there
// is nothing to log out of, so the button stays hidden.
function LogoutButton() {
  const [hasSession, setHasSession] = useState(false);
  useEffect(() => {
    getAuthStatus()
      .then((s) => setHasSession(s.method === "session"))
      .catch(() => setHasSession(false));
  }, []);
  if (!hasSession) return null;
  return (
    <button
      type="button"
      onClick={() => void logout()}
      style={{
        display: "flex",
        alignItems: "center",
        gap: 8,
        padding: "0 12px",
        height: 36,
        width: "100%",
        color: "var(--color-text-muted)",
        fontSize: 12,
        background: "none",
        border: "none",
        borderRadius: 6,
        cursor: "pointer",
        textAlign: "left",
      }}
    >
      <LogOut size={16} strokeWidth={1.5} style={{ flexShrink: 0 }} />
      <span>Log out</span>
    </button>
  );
}

export default function AtlasShell() {
  useEffect(() => {
    applyTheme();
  }, []);

  return (
    <Shell
      appName="Atlas"
      appIcon={<AppIcon />}
      mainNav={mainNav}
      settingsNav={settingsNav}
      collapsedStorageKey="atlas-sidebar-collapsed"
      sidebarFooterExtras={<LogoutButton />}
    />
  );
}
