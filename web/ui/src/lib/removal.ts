/**
 * Atlas does not remove files. These build the commands, and the advice,
 * a person can use to remove one by hand.
 */
import type { MediaFile } from "@/api/files";
import type { DuplicateGroup } from "@/api/duplicates";

/** Quotes a path for a POSIX shell, whatever characters it holds. */
export function shellQuote(s: string): string {
  return `'${s.replace(/'/g, `'\\''`)}'`;
}

/** "rm -- '/data/a.mkv' '/data/b.mkv'" */
export function removeCommand(paths: string[]): string {
  return `rm -- ${paths.map(shellQuote).join(" ")}`;
}

/**
 * Removes paths only if the first is byte for byte the same as keeper.
 * The fingerprint that calls two files identical reads three samples of
 * each, which is not proof; cmp reads all of both.
 */
export function removeIfSameCommand(paths: string[], keeper: string): string {
  return `cmp -- ${shellQuote(paths[0])} ${shellQuote(keeper)} && ${removeCommand(paths)}`;
}

/** "prism" as "Prism"; "its app" when the library has no app. */
export function appName(sourceName: string | undefined): string {
  return sourceName
    ? sourceName.charAt(0).toUpperCase() + sourceName.slice(1)
    : "its app";
}

export interface Removal {
  /** Commands to run, one per line. Empty when there is nothing to run. */
  commands: string[];
  /** What to know or do besides, in sentences. */
  notes: string[];
}

/** How to remove one file. */
export function fileRemoval(
  f: MediaFile,
  sourceName: string | undefined,
): Removal {
  if (f.missing_since) {
    return {
      commands: [],
      notes: [
        "The last scan did not find this file, so there may be nothing to remove.",
      ],
    };
  }
  if (f.owner_state === "tracked") {
    const app = appName(sourceName);
    return {
      commands: [],
      notes: [
        `${app} tracks this file. Remove it in ${app}, not by hand: ${app} would find the file gone and may download the title again.`,
      ],
    };
  }
  const notes: string[] = [];
  if (f.link_count > 1) {
    notes.push(
      `This file has ${f.link_count} names on disk. Removing this name frees no space while another remains, usually in the download folder.`,
    );
  }
  return { commands: [removeCommand([f.path])], notes };
}

/**
 * How to remove every copy in a group but the suggested keeper. A copy
 * an app tracks gets advice and no command. In a group of identical
 * files each command first compares the copy with the keeper in full.
 */
export function groupRemoval(
  g: DuplicateGroup,
  sourceNameOf: (libraryId: string) => string | undefined,
): Removal {
  const keeper = g.members.find((m) => m.keeper);
  const out: Removal = { commands: [], notes: [] };
  for (const m of g.members) {
    if (m.keeper) continue;
    if (m.file.owner_state === "tracked") {
      const app = appName(sourceNameOf(m.file.library_id));
      out.notes.push(
        `${app} tracks ${m.file.name}. Remove it in ${app}, not by hand.`,
      );
      continue;
    }
    const paths = [m.file.path, ...m.linked_paths];
    out.commands.push(
      g.kind === "identical" && keeper
        ? removeIfSameCommand(paths, keeper.file.path)
        : removeCommand(paths),
    );
    if (m.file.link_count > paths.length) {
      out.notes.push(
        `${m.file.name} has another name outside this list, so removing it frees no space.`,
      );
    }
  }
  return out;
}
