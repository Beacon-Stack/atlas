import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { ConfirmProvider } from "@beacon-shared/ConfirmDialog";
import NamesPage, { fileTitle, renameQuestion, sourceLine } from "./NamesPage";
import type { NameFile, NamesReport } from "@/api/names";

const heat: NameFile = {
  file_id: "f1",
  library_id: "l1",
  source_id: "prism",
  title_id: "m-heat",
  left_behind: 0,
  path: "/data/movies/Heat (1995)/heat.1995.mkv",
  new_path: "/data/movies/Heat (1995)/Heat (1995) Bluray-1080p.mkv",
  title: "Heat",
  year: 1995,
  extra_files: 0,
  folder_changes: false,
  name_taken: true,
};

const wire: NameFile = {
  file_id: "f2",
  library_id: "l2",
  source_id: "pilot",
  title_id: "s-wire",
  left_behind: 0,
  path: "/data/tv/The Wire/s01e02.mkv",
  new_path: "/data/tv/The Wire (2002)/Season 01/The Wire - S01E02.mkv",
  title: "The Wire",
  year: 2002,
  season: 1,
  episode: 2,
  extra_files: 2,
  folder_changes: true,
  name_taken: false,
};

const report: NamesReport = {
  sources: [
    { id: "pilot", name: "pilot", kind: "tv", checked_at: new Date().toISOString(), tracked: 328, files: 1 },
    { id: "prism", name: "prism", kind: "movies", tracked: 24, files: 0 },
  ],
  files: [heat, wire],
  total: 2,
  untracked_videos: 175,
};

/** What the server says to a rename request. */
let renameAnswer: { status: number; body: unknown } = {
  status: 200,
  body: { app: "pilot", files: [{ path: "a", new_path: "b" }] },
};

function renderWith(answer: NamesReport) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    if (init?.method === "POST") {
      return new Response(JSON.stringify(renameAnswer.body), {
        status: renameAnswer.status,
      });
    }
    const body = url.includes("/libraries")
      ? {
          libraries: [
            { id: "l1", name: "Movies", source_name: "prism", root_path: "/data/movies" },
            { id: "l2", name: "TV", source_name: "pilot", root_path: "/data/tv" },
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
      <ConfirmProvider>
        <MemoryRouter>
          <NamesPage />
        </MemoryRouter>
      </ConfirmProvider>
    </QueryClientProvider>,
  );
  return fetchMock;
}

afterEach(() => {
  vi.unstubAllGlobals();
  renameAnswer = {
    status: 200,
    body: { app: "pilot", files: [{ path: "a", new_path: "b" }] },
  };
});

describe("fileTitle and sourceLine", () => {
  it("name a movie by year and an episode by number", () => {
    expect(fileTitle(heat)).toBe("Heat (1995)");
    expect(fileTitle(wire)).toBe("The Wire · S01E02");
  });

  it("say how each app's list stands", () => {
    const at = new Date().toISOString();
    expect(
      sourceLine({ id: "p", name: "prism", kind: "movies", checked_at: at, tracked: 24, files: 3 }),
    ).toBe("Prism would rename 3 of its 24 files. Asked just now.");
    expect(
      sourceLine({ id: "p", name: "prism", kind: "movies", checked_at: at, tracked: 24, files: 0 }),
    ).toBe("Prism would rename none of its 24 files. Asked just now.");
    expect(sourceLine({ id: "p", name: "pilot", kind: "tv", tracked: 0, files: 0 })).toBe(
      "Pilot has not been asked yet. It is asked after each scan.",
    );
    // A round that failed leaves the older list, and says so.
    expect(
      sourceLine({
        id: "p",
        name: "prism",
        kind: "movies",
        checked_at: at,
        error: "it could not be asked what it would rename: timeout",
        tracked: 24,
        files: 3,
      }),
    ).toBe(
      "Prism would rename 3 of its 24 files. That is from just now; since then it could not be asked what it would rename: timeout.",
    );
  });
});

describe("NamesPage", () => {
  it("shows each rename, what stays, and what would stop it", async () => {
    renderWith(report);
    const heatRow = (await screen.findByText("Heat (1995)")).closest("tr")!;
    expect(within(heatRow).getByText("heat.1995.mkv")).toBeTruthy();
    expect(within(heatRow).getByText("Heat (1995) Bluray-1080p.mkv")).toBeTruthy();
    expect(within(heatRow).getByText("Name is taken")).toBeTruthy();
    expect(within(heatRow).queryByText("Moves to another folder")).toBeNull();

    const wireRow = screen.getByText("The Wire · S01E02").closest("tr")!;
    expect(within(wireRow).getByText("The Wire/s01e02.mkv")).toBeTruthy();
    expect(within(wireRow).getByText("Moves to another folder")).toBeTruthy();
    expect(within(wireRow).getByText("2 subtitle files move with it")).toBeTruthy();
    expect(within(wireRow).queryByText("Name is taken")).toBeNull();
  });

  it("says it is a preview and that untracked videos are not covered", async () => {
    renderWith(report);
    expect(await screen.findByText(/renames nothing itself/)).toBeTruthy();
    expect(screen.getByText(/Pilot would rename 1 of its 328 files/)).toBeTruthy();
    expect(screen.getByText(/Prism has not been asked yet/)).toBeTruthy();
    expect(screen.getByText(/175 videos are in no app/)).toBeTruthy();
    expect(
      screen.getByRole("link", { name: "See them in Browse" }).getAttribute("href"),
    ).toBe("/browse?owner=untracked");
  });

  it("does not say every name is right before an app was asked", async () => {
    renderWith({
      sources: [{ id: "prism", name: "prism", kind: "movies", tracked: 0, files: 0 }],
      files: [],
      total: 0,
      untracked_videos: 0,
    });
    await screen.findByText(/Prism has not been asked yet/);
    expect(screen.queryByText(/Every tracked file/)).toBeNull();
  });

  it("asks for one library, and for more when there are more", async () => {
    const fetchMock = renderWith({ ...report, total: 900 });
    await screen.findByText("Showing 2 of 900 files.");
    await userEvent.click(screen.getByRole("button", { name: "Show more" }));
    await screen.findByText("Showing 2 of 900 files.");
    expect(fetchMock.mock.calls.some(([u]) => String(u).includes("limit=5000"))).toBe(true);

    await userEvent.selectOptions(screen.getByLabelText("Library"), "l2");
    await screen.findByText("Showing 2 of 900 files.");
    expect(
      fetchMock.mock.calls.some(
        ([u]) => String(u).includes("library_id=l2") && String(u).includes("limit=500"),
      ),
    ).toBe(true);
  });
});

describe("renaming", () => {
  const posts = (m: ReturnType<typeof renderWith>) =>
    m.mock.calls.filter(([, init]) => init?.method === "POST");

  it("says what will happen before anything is asked", () => {
    const second = { ...wire, file_id: "f3", left_behind: 2, name_taken: true };
    const q = renameQuestion(wire, [heat, wire, second], "Pilot");
    expect(q.title).toBe("Rename in Pilot?");
    expect(q.confirmLabel).toBe("Rename 2 files");
    expect(q.message).toContain("Pilot will rename 2 files of The Wire (2002)");
    expect(q.message).toContain("a whole title at once");
    expect(q.message).toContain("2 subtitle files beside the videos may not be renamed with them. They are not deleted");
    expect(q.message).toContain("A file whose new name is taken is left as it is");
    expect(q.message).toContain("Atlas changes no file itself");

    const one = renameQuestion(heat, [{ ...heat, name_taken: false }, wire], "Prism");
    expect(one.confirmLabel).toBe("Rename 1 file");
    expect(one.message).toBe(
      "Prism will rename 1 file of Heat (1995) to the name shown. Atlas changes no file itself; Prism does.",
    );
  });

  it("asks nothing until the person confirms", async () => {
    const fetchMock = renderWith(report);
    await userEvent.click(await screen.findByRole("button", { name: "Rename in Pilot" }));
    await screen.findByText("Rename in Pilot?");
    expect(posts(fetchMock)).toHaveLength(0);
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(posts(fetchMock)).toHaveLength(0);

    await userEvent.click(screen.getByRole("button", { name: "Rename in Pilot" }));
    await userEvent.click(await screen.findByRole("button", { name: "Rename 1 file" }));
    expect((await screen.findByRole("status")).textContent).toBe(
      "Pilot renamed 1 file of The Wire (2002).",
    );
    const sent = posts(fetchMock);
    expect(sent).toHaveLength(1);
    expect(String(sent[0][0])).toContain("/files/f2/rename");
  });

  it("keeps the reason on the page when the app did not rename", async () => {
    renameAnswer = {
      status: 422,
      body: { title: "Unprocessable Entity", detail: "what prism would rename has changed since the list was made" },
    };
    renderWith(report);
    await userEvent.click(await screen.findByRole("button", { name: "Rename in Prism" }));
    await userEvent.click(await screen.findByRole("button", { name: "Rename 1 file" }));
    expect((await screen.findByRole("alert")).textContent).toContain("has changed since the list was made");
  });

  it("says a subtitle file keeps its name, not that it is lost", async () => {
    renderWith({ ...report, files: [{ ...heat, left_behind: 1 }], total: 1 });
    expect(await screen.findByText("1 subtitle file may not be renamed")).toBeTruthy();
    expect(screen.queryByText(/left behind/)).toBeNull();
  });

  it("offers no rename for a list made before titles were recorded", async () => {
    renderWith({ ...report, files: [{ ...heat, title_id: "" }], total: 1 });
    await screen.findByText("After the next scan");
    expect(screen.queryByRole("button", { name: /Rename in/ })).toBeNull();
  });
});
