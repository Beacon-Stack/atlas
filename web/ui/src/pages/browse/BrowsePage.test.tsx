import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import BrowsePage, { audioLine, summary, videoLine } from "./BrowsePage";
import { filesPath, type FilesPage, type MediaFile } from "@/api/files";
import type { Library } from "@/api/libraries";

const library: Library = {
  id: "l1",
  source_id: "s1",
  source_name: "prism",
  kind: "movies",
  name: "Movies",
  root_path: "/data/movies",
  state: "ok",
  kept: false,
  needs_attention: false,
  file_count: 2,
  video_count: 1,
  total_bytes: 10,
  last_scan_at: "2026-01-01T00:00:00Z",
  scanning: false,
  scan_found: 0,
  probe_done: 0,
  probe_total: 0,
  tracked_count: 0,
  untracked_count: 0,
};

const file: MediaFile = {
  id: "f1",
  library_id: "l1",
  path: "/data/movies/Heat (1995)/Heat.mkv",
  rel_path: "Heat (1995)/Heat.mkv",
  dir: "/data/movies/Heat (1995)",
  name: "Heat.mkv",
  ext: ".mkv",
  class: "video",
  size_bytes: 5 * 1024 ** 3,
  modified_at: "2026-01-01T00:00:00Z",
  link_count: 1,
  first_seen_at: "2026-01-01T00:00:00Z",
  last_seen_at: "2026-01-01T00:00:00Z",
  probe_state: "ok",
  duration_ms: 170 * 60_000,
  video_codec: "hevc",
  resolution: "2160p",
  hdr: "dv",
  audio_codec: "truehd",
  audio_channels: 8,
  atmos: true,
  audio_languages: ["eng", "fre", "ger"],
  subtitle_languages: ["eng"],
  audio_count: 3,
  subtitle_count: 12,
  owner_state: "",
};

const facets = {
  resolutions: [
    { value: "1080p", files: 40 },
    { value: "2160p", files: 7 },
  ],
  video_codecs: [{ value: "hevc", files: 30 }],
  hdr: [{ value: "dv", files: 3 }],
};

function renderWith(
  pages: (url: string) => FilesPage,
  libraries: Library[] = [library],
  address = "/",
) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    const body = url.includes("/files/facets")
      ? facets
      : url.includes("/files")
        ? pages(url)
        : { libraries };
    return new Response(JSON.stringify(body), { status: 200 });
  });
  vi.stubGlobal("fetch", fetchMock);
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[address]}>
        <BrowsePage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return fetchMock;
}

function fileRequests(fetchMock: ReturnType<typeof renderWith>): string[] {
  return fetchMock.mock.calls
    .map(([input]) => String(input))
    .filter((u) => u.includes("/files") && !u.includes("/facets"));
}

afterEach(() => vi.unstubAllGlobals());

describe("summary", () => {
  it("counts files and their size", () => {
    expect(summary(0, 0)).toBe("No files");
    expect(summary(1, 1024)).toBe("1 file, 1 KB");
    expect(summary(1353, 2 * 1024 ** 4)).toBe("1,353 files, 2 TB");
  });
});

describe("filesPath", () => {
  it("sends only the filters that are set", () => {
    const base = {
      libraryId: "",
      fileClass: "",
      query: "  ",
      resolution: "",
      videoCodec: "",
      hdr: "",
      owner: "",
      sort: "path",
      order: "asc",
    } as const;
    expect(filesPath(base)).toBe("/files?sort=path&order=asc&limit=100");
    expect(
      filesPath(
        { ...base, libraryId: "l1", fileClass: "video", query: " heat " },
        "abc",
      ),
    ).toBe(
      "/files?library_id=l1&class=video&q=heat&sort=path&order=asc&limit=100&cursor=abc",
    );
    expect(
      filesPath({
        ...base,
        resolution: "2160p",
        videoCodec: "hevc",
        hdr: "any",
      }),
    ).toBe(
      "/files?resolution=2160p&video_codec=hevc&hdr=any&sort=path&order=asc&limit=100",
    );
  });
});

describe("videoLine and audioLine", () => {
  it("say what a video holds in a few words", () => {
    expect(videoLine(file)).toBe("2160p · HEVC · Dolby Vision");
    expect(audioLine(file)).toBe(
      "TrueHD 7.1 · Atmos · English, French +1 · 12 subtitles",
    );
    const plain: MediaFile = {
      ...file,
      hdr: "",
      atmos: false,
      audio_codec: "aac",
      audio_channels: 2,
      audio_languages: [],
      subtitle_count: 1,
    };
    expect(videoLine(plain)).toBe("2160p · HEVC");
    expect(audioLine(plain)).toBe("AAC Stereo · 1 subtitle");
  });
});

describe("BrowsePage", () => {
  it("lists files with details, length, size and library, and marks linked and missing ones", async () => {
    renderWith(() => ({
      files: [
        file,
        {
          ...file,
          id: "f2",
          name: "Old.mkv",
          rel_path: "Old.mkv",
          link_count: 2,
          missing_since: "2026-01-02T00:00:00Z",
        },
      ],
      total: 2,
      total_bytes: 10 * 1024 ** 3,
    }));
    expect(
      await screen.findByRole("link", { name: "Heat.mkv" }),
    ).toHaveAttribute("href", "/browse/f1");
    expect(screen.getByText("Heat (1995)")).toBeInTheDocument();
    expect(screen.getAllByText("5 GB")).toHaveLength(2);
    expect(screen.getAllByText("2160p · HEVC · Dolby Vision")).toHaveLength(2);
    expect(screen.getAllByText("2h 50m")).toHaveLength(2);
    expect(screen.getByText("2 files, 10 GB")).toBeInTheDocument();
    expect(screen.getAllByText("Movies").length).toBeGreaterThan(1);
    expect(screen.getByText("Linked copy")).toBeInTheDocument();
    expect(screen.getByText("Not found in the last scan")).toBeInTheDocument();
  });

  it("shows a video that could not be read, and one not read yet, without inventing details", async () => {
    renderWith(() => ({
      files: [
        {
          ...file,
          id: "f3",
          name: "Broken.mkv",
          probe_state: "failed",
          probe_error: "Invalid data",
        },
        { ...file, id: "f4", name: "New.mkv", probe_state: "" },
      ],
      total: 2,
      total_bytes: 10,
    }));
    expect(await screen.findByText("Could not be read")).toBeInTheDocument();
    expect(screen.getByTitle("Invalid data")).toBeInTheDocument();
    expect(screen.queryByText(/2160p ·/)).not.toBeInTheDocument();
  });

  it("offers the resolutions, codecs and HDR kinds that exist, and filters by them", async () => {
    const fetchMock = renderWith(() => ({
      files: [file],
      total: 1,
      total_bytes: 10,
    }));
    const res = await screen.findByLabelText("Resolution");
    expect(
      [...res.querySelectorAll("option")].map((o) => o.textContent),
    ).toEqual(["Any resolution", "2160p (7)", "1080p (40)"]);
    await userEvent.selectOptions(res, "2160p");
    await userEvent.selectOptions(screen.getByLabelText("HDR"), "any");
    await waitFor(() =>
      expect(
        fileRequests(fetchMock).some(
          (u) => u.includes("resolution=2160p") && u.includes("hdr=any"),
        ),
      ).toBe(true),
    );
  });

  it("asks the server again when a filter changes, and fetches the next page with its cursor", async () => {
    const fetchMock = renderWith((url) =>
      url.includes("cursor=next1")
        ? {
            files: [{ ...file, id: "f2", name: "Second.mkv" }],
            total: 2,
            total_bytes: 10,
          }
        : { files: [file], next_cursor: "next1", total: 2, total_bytes: 10 },
    );
    await userEvent.click(
      await screen.findByRole("button", { name: /Show more \(1 of 2\)/ }),
    );
    expect(await screen.findByText("Second.mkv")).toBeInTheDocument();
    expect(
      fileRequests(fetchMock).some((u) => u.includes("cursor=next1")),
    ).toBe(true);

    await userEvent.selectOptions(
      screen.getByLabelText("Kind of file"),
      "subtitle",
    );
    await waitFor(() =>
      expect(
        fileRequests(fetchMock).some((u) => u.includes("class=subtitle")),
      ).toBe(true),
    );
    await userEvent.selectOptions(
      screen.getByLabelText("Sort by"),
      "size:desc",
    );
    await waitFor(() =>
      expect(
        fileRequests(fetchMock).some(
          (u) => u.includes("sort=size") && u.includes("order=desc"),
        ),
      ).toBe(true),
    );
  });

  it("tags videos the app has no record of, and filters by it", async () => {
    const fetchMock = renderWith(() => ({
      files: [{ ...file, owner_state: "untracked" }],
      total: 1,
      total_bytes: 10,
    }));
    expect(await screen.findByText("Not in Prism")).toBeInTheDocument();
    await userEvent.selectOptions(
      screen.getByLabelText("In an app or not"),
      "untracked",
    );
    await waitFor(() =>
      expect(
        fileRequests(fetchMock).some((u) => u.includes("owner=untracked")),
      ).toBe(true),
    );
  });

  it("starts from the filters in the address, as a link from a report sets them", async () => {
    const fetchMock = renderWith(
      () => ({ files: [], total: 0, total_bytes: 0 }),
      [library],
      "/browse?library_id=l1&resolution=1080p&hdr=none&class=nonsense",
    );
    await waitFor(() => expect(fileRequests(fetchMock).length).toBe(1));
    const url = fileRequests(fetchMock)[0];
    expect(url).toContain("library_id=l1");
    expect(url).toContain("resolution=1080p");
    expect(url).toContain("hdr=none");
    expect(url).not.toContain("class=");
    await waitFor(() =>
      expect(screen.getByLabelText("Resolution")).toHaveValue("1080p"),
    );
  });

  it("says why the list is empty", async () => {
    renderWith(
      () => ({ files: [], total: 0, total_bytes: 0 }),
      [{ ...library, last_scan_at: undefined }],
    );
    expect(await screen.findByText("No files yet")).toBeInTheDocument();
    expect(screen.getByText(/have not been scanned yet/)).toBeInTheDocument();
  });
});
