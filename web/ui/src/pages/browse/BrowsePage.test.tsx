import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import BrowsePage, { summary } from "./BrowsePage";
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
};

function renderWith(
  pages: (url: string) => FilesPage,
  libraries: Library[] = [library],
) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    const body = url.includes("/files") ? pages(url) : { libraries };
    return new Response(JSON.stringify(body), { status: 200 });
  });
  vi.stubGlobal("fetch", fetchMock);
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <BrowsePage />
    </QueryClientProvider>,
  );
  return fetchMock;
}

function fileRequests(fetchMock: ReturnType<typeof renderWith>): string[] {
  return fetchMock.mock.calls
    .map(([input]) => String(input))
    .filter((u) => u.includes("/files"));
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
  });
});

describe("BrowsePage", () => {
  it("lists files with folder, size and library, and marks linked and missing ones", async () => {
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
    expect(await screen.findByText("Heat.mkv")).toBeInTheDocument();
    expect(screen.getByText("Heat (1995)")).toBeInTheDocument();
    expect(screen.getAllByText("5 GB")).toHaveLength(2);
    expect(screen.getByText("2 files, 10 GB")).toBeInTheDocument();
    expect(screen.getAllByText("Movies").length).toBeGreaterThan(1);
    expect(screen.getByText("Linked copy")).toBeInTheDocument();
    expect(screen.getByText("Not found in the last scan")).toBeInTheDocument();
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

  it("says why the list is empty", async () => {
    renderWith(
      () => ({ files: [], total: 0, total_bytes: 0 }),
      [{ ...library, last_scan_at: undefined }],
    );
    expect(await screen.findByText("No files yet")).toBeInTheDocument();
    expect(screen.getByText(/have not been scanned yet/)).toBeInTheDocument();
  });
});
