import { describe, expect, it } from "vitest";
import type { MediaFile } from "@/api/files";
import type { DuplicateGroup } from "@/api/duplicates";
import {
  fileRemoval,
  groupRemoval,
  removeCommand,
  shellQuote,
} from "./removal";

const file = (over: Partial<MediaFile>): MediaFile =>
  ({
    id: "f",
    library_id: "l1",
    path: "/data/movies/Heat (1995)/Heat.mkv",
    name: "Heat.mkv",
    link_count: 1,
    owner_state: "untracked",
    ...over,
  }) as MediaFile;

describe("shellQuote", () => {
  it("keeps a path one word whatever it holds", () => {
    expect(shellQuote("/data/It's a $HOME; rm -rf `x`.mkv")).toBe(
      "'/data/It'\\''s a $HOME; rm -rf `x`.mkv'",
    );
    expect(removeCommand(["/data/-rf", "/data/a b.mkv"])).toBe(
      "rm -- '/data/-rf' '/data/a b.mkv'",
    );
  });
});

describe("fileRemoval", () => {
  it("gives the command for a file no app tracks", () => {
    expect(fileRemoval(file({}), "prism")).toEqual({
      commands: ["rm -- '/data/movies/Heat (1995)/Heat.mkv'"],
      notes: [],
    });
  });

  it("sends a tracked file to its app and gives no command", () => {
    const r = fileRemoval(file({ owner_state: "tracked" }), "prism");
    expect(r.commands).toEqual([]);
    expect(r.notes[0]).toMatch(/Remove it in Prism, not by hand/);
  });

  it("warns that a linked file frees no space, and gives none for a missing one", () => {
    expect(fileRemoval(file({ link_count: 2 }), "prism").notes[0]).toMatch(
      /2 names on disk/,
    );
    expect(
      fileRemoval(file({ missing_since: "2026-01-01T00:00:00Z" }), "prism")
        .commands,
    ).toEqual([]);
  });
});

describe("groupRemoval", () => {
  const group = (kind: "title" | "identical"): DuplicateGroup => ({
    kind,
    key: "k",
    title: "Heat",
    reclaimable_bytes: 0,
    ignored: false,
    members: [
      {
        file: file({ id: "a", path: "/data/keep.mkv" }),
        linked_paths: [],
        keeper: true,
      },
      {
        file: file({ id: "b", path: "/data/copy.mkv", link_count: 2 }),
        linked_paths: ["/data/copy2.mkv"],
        keeper: false,
      },
      {
        file: file({
          id: "c",
          name: "Tracked.mkv",
          path: "/data/t.mkv",
          owner_state: "tracked",
        }),
        linked_paths: [],
        keeper: false,
      },
    ],
  });
  const source = () => "pilot";

  it("removes every name of each extra copy, never the keeper, never a tracked one", () => {
    const r = groupRemoval(group("title"), source);
    expect(r.commands).toEqual(["rm -- '/data/copy.mkv' '/data/copy2.mkv'"]);
    expect(r.notes).toEqual([
      "Pilot tracks Tracked.mkv. Remove it in Pilot, not by hand.",
    ]);
  });

  it("compares identical files in full before removing one", () => {
    expect(groupRemoval(group("identical"), source).commands).toEqual([
      "cmp -- '/data/copy.mkv' '/data/keep.mkv' && rm -- '/data/copy.mkv' '/data/copy2.mkv'",
    ]);
  });
});
