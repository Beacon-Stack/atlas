import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import ReportsPage, { browseLink, shareLabel } from "./ReportsPage";
import type { SpaceReport } from "@/api/reports";

const GB = 1024 ** 3;

const report: SpaceReport = {
  files: 12,
  bytes: 100 * GB,
  other_names: 2,
  libraries: [
    { value: "l1", files: 8, bytes: 75 * GB },
    { value: "l2", files: 4, bytes: 25 * GB },
  ],
  classes: [
    { value: "video", files: 10, bytes: 99 * GB },
    { value: "subtitle", files: 2, bytes: 1 * GB },
  ],
  owners: [
    { value: "tracked", files: 9, bytes: 90 * GB },
    { value: "untracked", files: 1, bytes: 9 * GB },
  ],
  // Largest first, as the server sends it: not known is the largest here.
  resolutions: [
    { value: "", files: 1, bytes: 50 * GB },
    { value: "1080p", files: 6, bytes: 30 * GB },
    { value: "2160p", files: 3, bytes: 19 * GB },
  ],
  video_codecs: [{ value: "hevc", files: 9, bytes: 49 * GB }],
  hdr: [
    { value: "sdr", files: 7, bytes: 40 * GB },
    { value: "dv", files: 2, bytes: 9 * GB },
  ],
  containers: [{ value: "mkv", files: 9, bytes: 49 * GB }],
  audio: [
    { codec: "truehd", atmos: true, files: 3, bytes: 30 * GB },
    { codec: "dts", profile: "DTS-HD MA", atmos: false, files: 6, bytes: 19 * GB },
  ],
  folders: [{ library_id: "l1", name: "Heat (1995)", files: 3, bytes: 60 * GB }],
};

function renderWith(answer: SpaceReport) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    const body = url.includes("/libraries")
      ? {
          libraries: [
            { id: "l1", name: "Movies", source_name: "prism" },
            { id: "l2", name: "TV", source_name: "pilot" },
          ],
        }
      : answer;
    return new Response(JSON.stringify(body), { status: 200 });
  });
  vi.stubGlobal("fetch", fetchMock);
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <ReportsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return fetchMock;
}

afterEach(() => vi.unstubAllGlobals());

describe("shareLabel and browseLink", () => {
  it("say a share in a few digits", () => {
    expect(shareLabel(46, 100)).toBe("46%");
    expect(shareLabel(1.26, 100)).toBe("1.3%");
    expect(shareLabel(1, 100000)).toBe("<0.1%");
    expect(shareLabel(0, 100)).toBe("0%");
    expect(shareLabel(5, 0)).toBe("0%");
  });

  it("link to Browse, keeping the chosen library, and not at all without a value", () => {
    expect(browseLink({ resolution: "1080p" }, "")).toBe(
      "/browse?resolution=1080p",
    );
    expect(browseLink({ hdr: "none" }, "l1")).toBe(
      "/browse?library_id=l1&hdr=none",
    );
    expect(browseLink({ owner: "" }, "l1")).toBeUndefined();
  });
});

describe("ReportsPage", () => {
  it("shows the totals and says what is not counted", async () => {
    renderWith(report);
    expect(await screen.findByText("100 GB")).toBeInTheDocument();
    expect(screen.getByText("12")).toBeInTheDocument();
    expect(screen.getByText(/2 other names are not counted/)).toBeInTheDocument();
  });

  it("names each library and gives its size, share and files", async () => {
    renderWith(report);
    const section = await screen.findByRole("region", { name: "By library" });
    const rows = within(section).getAllByRole("listitem");
    expect(rows[0]).toHaveTextContent("Movies");
    expect(rows[0]).toHaveTextContent("75 GB · 75% · 8 files");
    expect(within(rows[1]).getByRole("link", { name: "TV" })).toHaveAttribute(
      "href",
      "/browse?library_id=l2",
    );
  });

  it("keeps resolutions in their order, with what is not known last and without a link", async () => {
    renderWith(report);
    const section = await screen.findByRole("region", {
      name: "Video by resolution",
    });
    const rows = within(section).getAllByRole("listitem");
    expect(rows[0]).toHaveTextContent("2160p");
    expect(rows[1]).toHaveTextContent("1080p");
    expect(within(rows[1]).getByRole("link")).toHaveAttribute(
      "href",
      "/browse?resolution=1080p",
    );
    expect(rows[2]).toHaveTextContent("Not known");
    expect(within(rows[2]).queryByRole("link")).toBeNull();
  });

  it("puts codecs, HDR kinds and audio formats in words", async () => {
    renderWith(report);
    expect(await screen.findByText("HEVC")).toBeInTheDocument();
    expect(screen.getByText("Dolby Vision")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "No HDR" })).toHaveAttribute(
      "href",
      "/browse?hdr=none",
    );
    expect(screen.getByText("TrueHD Atmos")).toBeInTheDocument();
    expect(screen.getByText("DTS-HD MA")).toBeInTheDocument();
    const folders = screen.getByRole("region", { name: "Largest folders" });
    expect(folders).toHaveTextContent("Heat (1995)");
    expect(folders).toHaveTextContent("Movies");
    // A folder's share is of all the space, not of the folders listed.
    expect(folders).toHaveTextContent("60 GB · 60% · 3 files");
  });

  it("asks for one library when it is chosen, and drops the comparison of libraries", async () => {
    const fetchMock = renderWith(report);
    await screen.findByRole("region", { name: "By library" });
    await userEvent.selectOptions(screen.getByLabelText("Library"), "l2");
    await waitFor(() =>
      expect(
        fetchMock.mock.calls.some(([u]) =>
          String(u).includes("/reports/space?library_id=l2"),
        ),
      ).toBe(true),
    );
    await waitFor(() =>
      expect(screen.queryByRole("region", { name: "By library" })).toBeNull(),
    );
    expect(screen.getByRole("link", { name: "HEVC" })).toHaveAttribute(
      "href",
      "/browse?library_id=l2&video_codec=hevc",
    );
  });

  it("says so when there are no files yet", async () => {
    renderWith({
      ...report,
      files: 0,
      bytes: 0,
      other_names: 0,
      libraries: [],
      classes: [],
    });
    expect(await screen.findByText("No files yet")).toBeInTheDocument();
  });
});
