import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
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

function renderWith(detail: FileDetail | null) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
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
      <MemoryRouter initialEntries={["/browse/f1"]}>
        <Routes>
          <Route path="/browse/:id" element={<FileDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

afterEach(() => vi.unstubAllGlobals());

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
