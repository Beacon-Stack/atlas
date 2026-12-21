import { describe, expect, it } from "vitest";
import { nameChange } from "./names";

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
      nameChange("/data/tv/Show/Season 1/a.mkv", "/data/tv/Show/Season 01/a.mkv", "/data/tv"),
    ).toEqual({ folder: "Show", from: "Season 1/a.mkv", to: "Season 01/a.mkv" });
  });

  it("keeps the whole path when the library folder is not known", () => {
    expect(nameChange("/x/a.mkv", "/x/b.mkv", "")).toEqual({
      folder: "/x",
      from: "a.mkv",
      to: "b.mkv",
    });
  });
});
