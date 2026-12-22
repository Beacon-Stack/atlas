// How a rename is shown: the part of the path that stays is said once,
// and only what changes is set side by side.

export interface NameChange {
  /** The folder both paths share, relative to the library; "" when none. */
  folder: string;
  from: string;
  to: string;
}

function relative(path: string, root: string): string {
  const base = root.endsWith("/") ? root : `${root}/`;
  return root && path.startsWith(base) ? path.slice(base.length) : path;
}

/**
 * Splits a rename into the folder that stays and the two ends that
 * differ. Whole path segments only: "Heat (1995)/a.mkv" to
 * "Heat (1995)/b.mkv" shares "Heat (1995)", not "Heat (1995)/" plus a
 * common prefix of the names.
 */
export function nameChange(
  path: string,
  newPath: string,
  libraryRoot: string,
): NameChange {
  const a = relative(path, libraryRoot).split("/");
  const b = relative(newPath, libraryRoot).split("/");
  let shared = 0;
  while (
    shared < a.length - 1 &&
    shared < b.length - 1 &&
    a[shared] === b[shared]
  ) {
    shared++;
  }
  return {
    folder: a.slice(0, shared).join("/"),
    from: a.slice(shared).join("/"),
    to: b.slice(shared).join("/"),
  };
}

/** One thing a rename changes: a folder or a file's name. */
export interface RenameChange {
  what: "folder" | "file";
  /** Folders are relative to the library; "" is the library itself. */
  from: string;
  to: string;
}

/**
 * What a set of moves changes, as a person thinks of it: each folder
 * that gets another name once, however many files are in it, then each
 * file whose own name changes.
 */
export function renameChanges(
  moves: { path: string; new_path: string }[],
  libraryRoot: string,
): RenameChange[] {
  const dir = (p: string) => p.slice(0, Math.max(p.lastIndexOf("/"), 0));
  const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const folders: RenameChange[] = [];
  const files: RenameChange[] = [];
  for (const m of moves) {
    const a = relative(m.path, libraryRoot);
    const b = relative(m.new_path, libraryRoot);
    if (
      dir(a) !== dir(b) &&
      !folders.some((f) => f.from === dir(a) && f.to === dir(b))
    ) {
      folders.push({ what: "folder", from: dir(a), to: dir(b) });
    }
    if (base(a) !== base(b)) {
      files.push({ what: "file", from: base(a), to: base(b) });
    }
  }
  return [...folders, ...files];
}
