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
