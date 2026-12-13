import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import DuplicatesPage, { groupTitle, summaryText } from "./DuplicatesPage";
import type { DuplicateGroup, DuplicatesAnswer } from "@/api/duplicates";
import type { MediaFile } from "@/api/files";

const file: MediaFile = {
  id: "f1",
  library_id: "l1",
  path: "/data/movies/Glass (2019)/Glass.2019.1080p.WEB-DL.mkv",
  rel_path: "Glass (2019)/Glass.2019.1080p.WEB-DL.mkv",
  dir: "/data/movies/Glass (2019)",
  name: "Glass.2019.1080p.WEB-DL.mkv",
  ext: ".mkv",
  class: "video",
  size_bytes: 5 * 1024 ** 3,
  modified_at: "2026-01-01T00:00:00Z",
  link_count: 1,
  first_seen_at: "2026-01-01T00:00:00Z",
  last_seen_at: "2026-01-01T00:00:00Z",
  probe_state: "ok",
  video_codec: "h264",
  resolution: "1080p",
  atmos: false,
  audio_languages: ["eng"],
  subtitle_languages: [],
  audio_count: 1,
  subtitle_count: 0,
  owner_state: "untracked",
};

const glass: DuplicateGroup = {
  kind: "title",
  key: "m|glass|2019",
  title: "Glass",
  year: 2019,
  members: [
    { file, linked_paths: [], keeper: true, reason: "bitrate" },
    {
      file: {
        ...file,
        id: "f2",
        name: "Glass.2019.1080p.BluRay.mp4",
        rel_path: "Glass YTS/Glass.2019.1080p.BluRay.mp4",
        size_bytes: 2 * 1024 ** 3,
      },
      linked_paths: ["/data/movies/Other/glass.mp4"],
      keeper: false,
    },
  ],
  reclaimable_bytes: 2 * 1024 ** 3,
  ignored: false,
};

function renderWith(answer: (url: string) => DuplicatesAnswer) {
  const fetchMock = vi.fn(
    async (input: RequestInfo | URL, init?: RequestInit) => {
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
      if (init?.method === "POST" || init?.method === "DELETE")
        return new Response(null, { status: 204 });
      return new Response(JSON.stringify(answer(url)), { status: 200 });
    },
  );
  vi.stubGlobal("fetch", fetchMock);
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <DuplicatesPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return fetchMock;
}

afterEach(() => vi.unstubAllGlobals());

describe("groupTitle and summaryText", () => {
  it("name a group and sum up the page", () => {
    expect(groupTitle(glass)).toBe("Glass (2019)");
    expect(
      groupTitle({
        ...glass,
        title: "Andor",
        year: 2022,
        season: 1,
        episode: 2,
      }),
    ).toBe("Andor (2022) · S01E02");
    expect(
      groupTitle({
        ...glass,
        title: "Brazil",
        year: 1985,
        edition: "Director's Cut",
        part: 2,
      }),
    ).toBe("Brazil (1985) · Director's Cut · part 2");
    expect(
      summaryText("title", [glass, { ...glass, key: "x" }], 3 * 1024 ** 3),
    ).toBe(
      "2 titles have more than one copy. Removing the extra copies would free 3 GB.",
    );
    expect(summaryText("identical", [glass], 0)).toBe(
      "1 file exists more than once.",
    );
    expect(summaryText("title", [{ ...glass, ignored: true }], 0)).toBe("");
  });
});

describe("DuplicatesPage", () => {
  it("lists each group with its copies, the suggested keeper and why", async () => {
    renderWith(() => ({
      groups: [glass],
      reclaimable_bytes: glass.reclaimable_bytes,
    }));
    const heading = await screen.findByRole("heading", {
      name: "Glass (2019)",
    });
    const group = heading.closest("section")!;
    expect(
      within(group).getByText(/2 copies · 2 GB in extra copies/),
    ).toBeInTheDocument();
    expect(within(group).getByText("Keep")).toBeInTheDocument();
    expect(
      within(group).getByText("Suggested keeper: highest bitrate."),
    ).toBeInTheDocument();
    expect(within(group).getAllByText("Not in Prism")).toHaveLength(2);
    expect(within(group).getByText("2 names, one file")).toBeInTheDocument();
    expect(
      within(group).getByRole("link", { name: "Glass.2019.1080p.BluRay.mp4" }),
    ).toHaveAttribute("href", "/browse/f2");
    expect(
      screen.getByText(
        /1 title has more than one copy\. Removing the extra copies would free 2 GB\./,
      ),
    ).toBeInTheDocument();
  });

  it("ignores a group, and asks for the other kind and for ignored groups", async () => {
    const fetchMock = renderWith(() => ({
      groups: [glass],
      reclaimable_bytes: 0,
    }));
    await userEvent.click(
      await screen.findByRole("button", { name: "Ignore" }),
    );
    await waitFor(() => {
      const post = fetchMock.mock.calls.find(
        ([, init]) => init?.method === "POST",
      );
      expect(post).toBeDefined();
      expect(JSON.parse(String(post![1]!.body))).toEqual({
        kind: "title",
        key: "m|glass|2019",
      });
    });
    const urls = () => fetchMock.mock.calls.map(([u]) => String(u));
    await userEvent.click(
      screen.getByRole("button", { name: "Identical files" }),
    );
    await waitFor(() =>
      expect(urls().some((u) => u.includes("kind=identical"))).toBe(true),
    );
    await userEvent.click(screen.getByLabelText("Show ignored"));
    await waitFor(() =>
      expect(urls().some((u) => u.includes("include_ignored=true"))).toBe(true),
    );
  });

  it("offers to show an ignored group again", async () => {
    const fetchMock = renderWith(() => ({
      groups: [{ ...glass, ignored: true }],
      reclaimable_bytes: 0,
    }));
    await userEvent.click(
      await screen.findByRole("button", { name: "Show again" }),
    );
    await waitFor(() =>
      expect(
        fetchMock.mock.calls.some(
          ([u, init]) =>
            init?.method === "DELETE" &&
            String(u).includes("key=m%7Cglass%7C2019"),
        ),
      ).toBe(true),
    );
  });

  it("says so when there are none", async () => {
    renderWith(() => ({ groups: [], reclaimable_bytes: 0 }));
    expect(await screen.findByText("No duplicates found")).toBeInTheDocument();
  });
});
