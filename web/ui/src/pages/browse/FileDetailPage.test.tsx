import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import userEvent from "@testing-library/user-event";
import { ConfirmProvider } from "@beacon-shared/ConfirmDialog";
import FileDetailPage, { trackNotes, videoTrackLine } from "./FileDetailPage";
import type { FileDetail, MediaFile, Stream } from "@/api/files";

const file: MediaFile = {
  id: "f1",
  library_id: "l1",
  path: "/data/movies/Conan (1982)/Conan (1982).mkv",
  rel_path: "Conan (1982)/Conan (1982).mkv",
  dir: "/data/movies/Conan (1982)",
  name: "Conan (1982).mkv",
  ext: ".mkv",
  class: "video",
  size_bytes: 80 * 1024 ** 3,
  modified_at: "2026-01-01T00:00:00Z",
  link_count: 2,
  first_seen_at: "2026-01-01T00:00:00Z",
  last_seen_at: "2026-01-01T00:00:00Z",
  probe_state: "ok",
  container: "mkv",
  duration_ms: 7_824_768,
  bitrate: 88_663_729,
  chapter_count: 15,
  video_codec: "hevc",
  resolution: "2160p",
  hdr: "dv",
  atmos: true,
  audio_languages: ["eng"],
  subtitle_languages: ["eng", "fre"],
  audio_count: 2,
  subtitle_count: 2,
  owner_state: "",
};

const track = {
  default: false,
  forced: false,
  hearing_impaired: false,
  commentary: false,
  atmos: false,
  text: false,
};

const streams: Stream[] = [
  {
    ...track,
    index: 0,
    kind: "video",
    codec: "hevc",
    width: 3840,
    height: 2160,
    bit_depth: 10,
    fps: 23.976,
    hdr: "dv",
    dv_profile: 7,
    default: true,
  },
  {
    ...track,
    index: 1,
    kind: "audio",
    codec: "truehd",
    channels: 8,
    atmos: true,
    language: "eng",
    bitrate: 2_807_657,
  },
  {
    ...track,
    index: 2,
    kind: "audio",
    codec: "flac",
    channels: 2,
    language: "eng",
    title: "Commentary by the director",
    commentary: true,
  },
  {
    ...track,
    index: 3,
    kind: "subtitle",
    codec: "subrip",
    language: "eng",
    text: true,
    hearing_impaired: true,
  },
  {
    ...track,
    index: 4,
    kind: "subtitle",
    codec: "hdmv_pgs_subtitle",
    language: "fre",
  },
];

// What the names report answers, and every request the page made.
let names: unknown = { sources: [], files: [], total: 0, untracked_videos: 0 };
let calls: { url: string; init?: RequestInit }[] = [];
// The clutter beside the file.
let junk: unknown[] = [];

function renderWith(detail: FileDetail | null) {
  calls = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      calls.push({ url, init });
      if (url.includes("/cleanup")) {
        return new Response(
          JSON.stringify(
            init?.method === "POST"
              ? { app: "prism", files: 1, bytes: 31, failed: [] }
              : { app: "prism", folder: "Conan (1982)", files: junk },
          ),
          { status: 200 },
        );
      }
      if (url.includes("/reports/names")) {
        return new Response(JSON.stringify(names), { status: 200 });
      }
      if (url.includes("/rename")) {
        return new Response(
          JSON.stringify({
            app: "prism",
            files: [],
            folders: [
              {
                path: "/data/movies/Old",
                new_path: "/data/movies/Heat (1995)",
              },
            ],
          }),
          { status: 200 },
        );
      }
      if (url.includes("/removal-requests")) {
        return new Response(JSON.stringify({ requests: [] }), { status: 200 });
      }
      if (url.includes("/libraries")) {
        return new Response(
          JSON.stringify({
            libraries: [{ id: "l1", name: "Movies", source_name: "prism" }],
          }),
          { status: 200 },
        );
      }
      return detail
        ? new Response(JSON.stringify(detail), { status: 200 })
        : new Response(
            JSON.stringify({ title: "Not Found", detail: "file not found" }),
            { status: 404 },
          );
    }),
  );
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <ConfirmProvider>
        <MemoryRouter initialEntries={["/browse/f1"]}>
          <Routes>
            <Route path="/browse/:id" element={<FileDetailPage />} />
          </Routes>
        </MemoryRouter>
      </ConfirmProvider>
    </QueryClientProvider>,
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
  names = { sources: [], files: [], total: 0, untracked_videos: 0 };
  junk = [];
});

describe("track text", () => {
  it("describes a video track and a track's notes", () => {
    expect(videoTrackLine(streams[0])).toBe(
      "3840×2160 · 10-bit · 23.976 fps · Dolby Vision profile 7",
    );
    expect(trackNotes(streams[0])).toBe("Default");
    expect(trackNotes(streams[3])).toBe("For the hard of hearing");
    expect(trackNotes(streams[4])).toBe("Picture-based");
  });
});

describe("FileDetailPage", () => {
  it("shows the file, its summary and every track", async () => {
    renderWith({ file, streams });
    expect(
      await screen.findByRole("heading", { name: "Conan (1982).mkv" }),
    ).toBeInTheDocument();
    expect(await screen.findByText("Movies")).toBeInTheDocument();
    expect(screen.getByText("2h 10m")).toBeInTheDocument();
    expect(screen.getByText("88.7 Mb/s")).toBeInTheDocument();
    expect(
      screen.getByText(/Removing this one alone frees no space/),
    ).toBeInTheDocument();

    const audio = screen
      .getByRole("heading", { name: "Audio (2)" })
      .closest("section")!;
    expect(within(audio).getByText("TrueHD Atmos 7.1")).toBeInTheDocument();
    expect(
      within(audio).getByText("Commentary by the director"),
    ).toBeInTheDocument();
    const subs = screen
      .getByRole("heading", { name: "Subtitles (2)" })
      .closest("section")!;
    expect(within(subs).getByText("PGS")).toBeInTheDocument();
    expect(within(subs).getByText("French")).toBeInTheDocument();
  });

  it("says what the owning app tracks the file as, or that it does not", async () => {
    renderWith({
      file: {
        ...file,
        owner_state: "tracked",
        owner_title: "Conan the Barbarian",
        owner_year: 1982,
      },
      streams,
    });
    expect(
      await screen.findByText("Conan the Barbarian (1982)"),
    ).toBeInTheDocument();
  });

  it("says when no app tracks the file", async () => {
    renderWith({ file: { ...file, owner_state: "untracked" }, streams });
    expect(await screen.findByText("Not in Prism")).toBeInTheDocument();
  });

  it("says so when the file could not be read", async () => {
    renderWith({
      file: {
        ...file,
        probe_state: "failed",
        probe_error: "Invalid data found",
      },
      streams: [],
    });
    expect(await screen.findByText("Could not be read")).toBeInTheDocument();
    expect(screen.getByText("Invalid data found")).toBeInTheDocument();
    expect(screen.queryByText("Length")).not.toBeInTheDocument();
  });

  it("reports a file that does not exist", async () => {
    renderWith(null);
    expect(await screen.findByRole("alert")).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Back to Browse" }),
    ).toBeInTheDocument();
  });
});

describe("renaming from the file page", () => {
  const tracked = { file: { ...file, owner_state: "tracked" }, streams };
  const source = {
    id: "s1",
    name: "prism",
    kind: "movies",
    checked_at: "2026-12-22T10:00:00Z",
    files: 1,
  };
  const listed = {
    file_id: "f1",
    library_id: "l1",
    source_id: "s1",
    title_id: "m1",
    path: file.path,
    new_path:
      "/data/movies/Conan the Barbarian (1982)/Conan the Barbarian (1982).mkv",
    title: "Conan the Barbarian",
    year: 1982,
    extra_files: 0,
    left_behind: 0,
    folder_changes: true,
    name_taken: false,
    choices: [
      {
        scope: "both",
        new_path:
          "/data/movies/Conan the Barbarian (1982)/Conan the Barbarian (1982).mkv",
      },
      {
        scope: "folder",
        new_path: "/data/movies/Conan the Barbarian (1982)/Conan (1982).mkv",
      },
      {
        scope: "file",
        new_path: "/data/movies/Conan (1982)/Conan the Barbarian (1982).mkv",
      },
    ],
  };

  it("offers the rename its app would make, with the choice", async () => {
    names = {
      sources: [source],
      files: [listed],
      total: 1,
      untracked_videos: 0,
    };
    renderWith(tracked);
    const pick = await screen.findByLabelText("What to rename");
    await userEvent.selectOptions(pick, "file");
    expect(
      screen.getByText("Conan the Barbarian (1982).mkv"),
    ).toBeInTheDocument();
    await userEvent.click(
      screen.getByRole("button", { name: "Rename in Prism" }),
    );
    await userEvent.click(
      await screen.findByRole("button", { name: "Rename file" }),
    );
    await screen.findByRole("status");
    const post = calls.find((c) => c.init?.method === "POST");
    expect(post?.url).toContain("/files/f1/rename");
    expect(JSON.parse(String(post?.init?.body))).toEqual({ scope: "file" });
  });

  it("says so when the name is already right, and asks for nothing", async () => {
    names = { sources: [source], files: [], total: 0, untracked_videos: 0 };
    renderWith(tracked);
    expect(
      await screen.findByText(/already has the name Prism gives it/),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Rename in/ })).toBeNull();
  });

  it("offers a clean-up alone when the name is right but the folder has clutter", async () => {
    names = { sources: [source], files: [], total: 0, untracked_videos: 0 };
    junk = [
      {
        file_id: "j1",
        path: "/data/movies/Conan (1982)/RARBG.txt",
        name: "RARBG.txt",
        kind: "text",
        size_bytes: 31,
        linked: false,
      },
    ];
    renderWith(tracked);
    expect(
      await screen.findByText(/holds 1 file of\s+clutter/),
    ).toBeInTheDocument();
    await userEvent.click(
      screen.getByRole("button", { name: "Clean up folder" }),
    );
    expect(
      await screen.findByRole("table", { name: "Files to remove" }),
    ).toBeInTheDocument();
    expect(screen.queryByText("Before")).toBeNull();
    // With nothing ticked there is nothing to agree to.
    await userEvent.click(screen.getByRole("checkbox", { name: "RARBG.txt" }));
    expect(
      screen.getByRole("button", { name: "Remove 0 files" }),
    ).toBeDisabled();
    await userEvent.click(screen.getByRole("checkbox", { name: "RARBG.txt" }));
    await userEvent.click(
      screen.getByRole("button", { name: "Remove 1 file" }),
    );
    expect((await screen.findByRole("status")).textContent).toBe(
      "Prism moved 1 file to its recycle bin.",
    );
    const sent = calls.filter((c) => c.init?.method === "POST");
    expect(sent).toHaveLength(1);
    expect(sent[0].url).toContain("/files/f1/cleanup");
    expect(JSON.parse(String(sent[0].init?.body))).toEqual({
      file_ids: ["j1"],
    });
  });

  it("does not call the name right when the app could not be asked", async () => {
    names = {
      sources: [{ ...source, error: "connection refused" }],
      files: [],
      total: 0,
      untracked_videos: 0,
    };
    renderWith(tracked);
    await screen.findByText(/How to remove this file/);
    expect(screen.queryByText(/already has the name/)).toBeNull();
    expect(screen.queryByRole("button", { name: /Rename in/ })).toBeNull();
  });

  it("has no rename for a file no app tracks", async () => {
    renderWith({ file: { ...file, owner_state: "untracked" }, streams });
    expect(
      await screen.findByText(/Prism does not track this file/),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Rename in/ })).toBeNull();
  });
});
