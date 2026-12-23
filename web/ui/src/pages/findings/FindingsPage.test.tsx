import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import FindingsPage from "./FindingsPage";
import type { FindingsReport } from "@/api/findings";

const report: FindingsReport = {
  total: 4,
  unsure: [],
  groups: [
    {
      kind: "unreadable",
      total: 1,
      items: [
        {
          library_id: "l1",
          file_id: "f1",
          path: "/data/movies/Backrooms (2026)/Backrooms (2026).mkv",
          detail: "ffprobe could not read the file: Invalid data",
          files: 1,
          bytes: 1048576,
        },
      ],
    },
    {
      kind: "record_without_file",
      total: 1,
      items: [
        {
          library_id: "l1",
          path: "/data/movies/Ronin (1998)/ronin.mkv",
          detail: "Ronin (1998)",
          files: 1,
          bytes: 0,
        },
      ],
    },
    {
      kind: "leftovers",
      total: 2,
      items: [
        {
          library_id: "l1",
          file_id: "f2",
          path: "Heat.1995",
          files: 3,
          bytes: 2097152,
        },
        { library_id: "l1", path: "Loose.2001", files: 1, bytes: 10 },
      ],
    },
  ],
};

function renderWith(answer: FindingsReport) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    const body = url.includes("/libraries")
      ? {
          libraries: [
            {
              id: "l1",
              name: "Movies",
              source_name: "prism",
              root_path: "/data/movies",
            },
          ],
        }
      : answer;
    return new Response(JSON.stringify(body), { status: 200 });
  });
  vi.stubGlobal("fetch", fetchMock);
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <MemoryRouter>
        <FindingsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return fetchMock;
}

afterEach(() => vi.unstubAllGlobals());

describe("FindingsPage", () => {
  it("lists each kind with what it means and a way to the file", async () => {
    renderWith(report);
    const unreadable = await screen.findByRole("region", {
      name: "Videos that could not be read",
    });
    expect(
      within(unreadable).getByText("Videos that could not be read (1)"),
    ).toBeInTheDocument();
    // The path is shown below its library, and leads to the file.
    expect(
      within(unreadable)
        .getByRole("link", { name: "Backrooms (2026)/Backrooms (2026).mkv" })
        .getAttribute("href"),
    ).toBe("/browse/f1");
    expect(within(unreadable).getByText(/Invalid data/)).toBeInTheDocument();
    expect(within(unreadable).getByText("1 MB")).toBeInTheDocument();

    // A record without a file has no file to open.
    const lost = screen.getByRole("region", {
      name: "Tracked, but not on disk",
    });
    expect(
      within(lost).getByText("Ronin (1998)/ronin.mkv"),
    ).toBeInTheDocument();
    expect(within(lost).queryByRole("link")).toBeNull();

    const leftovers = screen.getByRole("region", {
      name: "Folders with leftovers",
    });
    expect(
      within(leftovers)
        .getByRole("link", { name: "Heat.1995" })
        .getAttribute("href"),
    ).toBe("/browse/f2");
    expect(within(leftovers).getByText("3 files")).toBeInTheDocument();
    expect(within(leftovers).getByText("2 MB")).toBeInTheDocument();
    expect(
      within(leftovers).queryByRole("link", { name: "Loose.2001" }),
    ).toBeNull();
    expect(
      within(leftovers).getByText(/none can be asked/),
    ).toBeInTheDocument();

    expect(screen.getByText(/^4 findings/)).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Empty videos" })).toBeNull();
  });

  it("says so when nothing needs a look", async () => {
    renderWith({ total: 0, groups: [], unsure: [] });
    expect(
      await screen.findByText("Nothing needs a look."),
    ).toBeInTheDocument();
    expect(screen.queryByRole("region")).toBeNull();
  });

  it("names the apps that could not be checked for lost titles", async () => {
    renderWith({ total: 0, groups: [], unsure: ["pilot"] });
    expect((await screen.findByRole("note")).textContent).toContain(
      "Not checked for titles that are tracked but not on disk: Pilot.",
    );
  });

  it("asks again for the chosen library", async () => {
    const fetchMock = renderWith(report);
    await screen.findByText(/^4 findings/);
    await userEvent.selectOptions(screen.getByLabelText("Library"), "l1");
    await screen.findByText(/^4 findings/);
    expect(
      fetchMock.mock.calls.some(([u]) =>
        String(u).endsWith("/findings?library_id=l1"),
      ),
    ).toBe(true);
  });
});
