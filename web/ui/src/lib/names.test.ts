import { describe, expect, it } from "vitest";
import { nameChange, renameChanges } from "./names";

describe("nameChange", () => {
  it("says the shared folder once when only the name changes", () => {
    expect(
      nameChange(
        "/data/movies/Heat (1995)/heat.1995.mkv",
        "/data/movies/Heat (1995)/Heat (1995) Bluray-1080p.mkv",
        "/data/movies",
      ),
    ).toEqual({
      folder: "Heat (1995)",
      from: "heat.1995.mkv",
      to: "Heat (1995) Bluray-1080p.mkv",
    });
  });

  it("shows the folders when the file moves", () => {
    expect(
      nameChange(
        "/data/tv/The Wire/s01e02.mkv",
        "/data/tv/The Wire (2002)/Season 01/The Wire - S01E02.mkv",
        "/data/tv/",
      ),
    ).toEqual({
      folder: "",
      from: "The Wire/s01e02.mkv",
      to: "The Wire (2002)/Season 01/The Wire - S01E02.mkv",
    });
  });

  it("shares whole folders only, never part of a name", () => {
    expect(
      nameChange(
        "/data/tv/Show/Season 1/a.mkv",
        "/data/tv/Show/Season 01/a.mkv",
        "/data/tv",
      ),
    ).toEqual({
      folder: "Show",
      from: "Season 1/a.mkv",
      to: "Season 01/a.mkv",
    });
  });

  it("keeps the whole path when the library folder is not known", () => {
    expect(nameChange("/x/a.mkv", "/x/b.mkv", "")).toEqual({
      folder: "/x",
      from: "a.mkv",
      to: "b.mkv",
    });
  });
});

describe("renameChanges", () => {
  const root = "/data/tv";
  it("lists a folder once and each file whose own name changes", () => {
    expect(
      renameChanges(
        [
          {
            path: "/data/tv/Wire/S1/a.mkv",
            new_path: "/data/tv/The Wire/Season 01/A.mkv",
          },
          {
            path: "/data/tv/Wire/S1/b.mkv",
            new_path: "/data/tv/The Wire/Season 01/b.mkv",
          },
        ],
        root,
      ),
    ).toEqual([
      { what: "folder", from: "Wire/S1", to: "The Wire/Season 01" },
      { what: "file", from: "a.mkv", to: "A.mkv" },
    ]);
  });

  it("gives no folder when only the name changes, and the library itself as an empty folder", () => {
    expect(
      renameChanges(
        [{ path: "/data/tv/x/a.mkv", new_path: "/data/tv/x/b.mkv" }],
        root,
      ),
    ).toEqual([{ what: "file", from: "a.mkv", to: "b.mkv" }]);
    expect(
      renameChanges(
        [{ path: "/data/tv/a.mkv", new_path: "/data/tv/Heat/a.mkv" }],
        root,
      ),
    ).toEqual([{ what: "folder", from: "", to: "Heat" }]);
  });
});
