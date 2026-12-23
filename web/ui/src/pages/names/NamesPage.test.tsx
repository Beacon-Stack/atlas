import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { ConfirmProvider } from "@beacon-shared/ConfirmDialog";
import NamesPage, {
  fileTitle,
  renamedText,
  renameQuestion,
  sourceLine,
} from "./NamesPage";
import type { NameFile, NamesReport } from "@/api/names";

const heat: NameFile = {
  file_id: "f1",
  library_id: "l1",
  source_id: "prism",
  title_id: "m-heat",
  left_behind: 0,
  choices: [],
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
  choices: [],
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
    {
      id: "pilot",
      name: "pilot",
      kind: "tv",
      checked_at: new Date().toISOString(),
      tracked: 328,
      files: 1,
    },
    { id: "prism", name: "prism", kind: "movies", tracked: 24, files: 0 },
  ],
  files: [heat, wire],
  total: 2,
  untracked_videos: 175,
};

/** What the server says to a rename request. */
let renameAnswer: { status: number; body: unknown } = {
  status: 200,
  body: { app: "pilot", files: [{ path: "/a", new_path: "/b" }], folders: [] },
};

/** The clutter beside a file, and what the server says to removing it. */
let junk: unknown[] = [];
let cleanupAnswer: { status: number; body: unknown } = {
  status: 200,
  body: { app: "prism", files: 2, bytes: 0, failed: [] },
};

function renderWith(answer: NamesReport) {
  const fetchMock = vi.fn(
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.includes("/cleanup")) {
        return init?.method === "POST"
          ? new Response(JSON.stringify(cleanupAnswer.body), {
              status: cleanupAnswer.status,
            })
          : new Response(
              JSON.stringify({ app: "prism", folder: "x", files: junk }),
              { status: 200 },
            );
      }
      if (init?.method === "POST") {
        return new Response(JSON.stringify(renameAnswer.body), {
          status: renameAnswer.status,
        });
      }
      const body = url.includes("/libraries")
        ? {
            libraries: [
              {
                id: "l1",
                name: "Movies",
                source_name: "prism",
                root_path: "/data/movies",
              },
              {
                id: "l2",
                name: "TV",
                source_name: "pilot",
                root_path: "/data/tv",
              },
            ],
          }
        : answer;
      return new Response(JSON.stringify(body), { status: 200 });
    },
  );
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
  junk = [];
  cleanupAnswer = {
    status: 200,
    body: { app: "prism", files: 2, bytes: 0, failed: [] },
  };
  vi.unstubAllGlobals();
  renameAnswer = {
    status: 200,
    body: {
      app: "pilot",
      files: [{ path: "/a", new_path: "/b" }],
      folders: [],
    },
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
      sourceLine({
        id: "p",
        name: "prism",
        kind: "movies",
        checked_at: at,
        tracked: 24,
        files: 3,
      }),
    ).toBe("Prism would rename 3 of its 24 files. Asked just now.");
    expect(
      sourceLine({
        id: "p",
        name: "prism",
        kind: "movies",
        checked_at: at,
        tracked: 24,
        files: 0,
      }),
    ).toBe("Prism would rename none of its 24 files. Asked just now.");
    expect(
      sourceLine({ id: "p", name: "pilot", kind: "tv", tracked: 0, files: 0 }),
    ).toBe("Pilot has not been asked yet. It is asked after each scan.");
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
    expect(
      within(heatRow).getByText("Heat (1995) Bluray-1080p.mkv"),
    ).toBeTruthy();
    expect(within(heatRow).getByText("Name is taken")).toBeTruthy();
    expect(within(heatRow).queryByText("Moves to another folder")).toBeNull();

    const wireRow = screen.getByText("The Wire · S01E02").closest("tr")!;
    expect(within(wireRow).getByText("The Wire/s01e02.mkv")).toBeTruthy();
    expect(within(wireRow).getByText("Moves to another folder")).toBeTruthy();
    expect(
      within(wireRow).getByText("2 subtitle files move with it"),
    ).toBeTruthy();
    expect(within(wireRow).queryByText("Name is taken")).toBeNull();
  });

  it("says it is a preview and that untracked videos are not covered", async () => {
    renderWith(report);
    expect(await screen.findByText(/renames nothing itself/)).toBeTruthy();
    expect(
      screen.getByText(/Pilot would rename 1 of its 328 files/),
    ).toBeTruthy();
    expect(screen.getByText(/Prism has not been asked yet/)).toBeTruthy();
    expect(screen.getByText(/175 videos are in no app/)).toBeTruthy();
    expect(
      screen
        .getByRole("link", { name: "See them in Browse" })
        .getAttribute("href"),
    ).toBe("/browse?owner=untracked");
  });

  it("does not say every name is right before an app was asked", async () => {
    renderWith({
      sources: [
        { id: "prism", name: "prism", kind: "movies", tracked: 0, files: 0 },
      ],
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
    expect(
      fetchMock.mock.calls.some(([u]) => String(u).includes("limit=5000")),
    ).toBe(true);

    await userEvent.selectOptions(screen.getByLabelText("Library"), "l2");
    await screen.findByText("Showing 2 of 900 files.");
    expect(
      fetchMock.mock.calls.some(
        ([u]) =>
          String(u).includes("library_id=l2") &&
          String(u).includes("limit=500"),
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
    expect(q.message).toContain(
      "2 subtitle files beside the videos may not be renamed with them. They are not deleted",
    );
    expect(q.message).toContain(
      "A file whose new name is taken is left as it is",
    );
    expect(q.message).toContain("Atlas changes no file itself");

    const one = renameQuestion(
      heat,
      [{ ...heat, name_taken: false }, wire],
      "Prism",
    );
    expect(one.confirmLabel).toBe("Rename 1 file");
    expect(one.message).toBe(
      "Prism will rename 1 file of Heat (1995) to the name shown. Atlas changes no file itself; Prism does.",
    );
  });

  it("asks nothing until the person confirms", async () => {
    const fetchMock = renderWith(report);
    await userEvent.click(
      await screen.findByRole("button", { name: "Rename in Pilot" }),
    );
    await screen.findByText("Rename in Pilot?");
    expect(posts(fetchMock)).toHaveLength(0);
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(posts(fetchMock)).toHaveLength(0);

    await userEvent.click(
      screen.getByRole("button", { name: "Rename in Pilot" }),
    );
    await userEvent.click(
      await screen.findByRole("button", { name: "Rename 1 file" }),
    );
    expect((await screen.findByRole("status")).textContent).toBe(
      "Pilot renamed 1 file of The Wire (2002).",
    );
    const sent = posts(fetchMock);
    expect(sent).toHaveLength(1);
    expect(String(sent[0][0])).toContain("/files/f2/rename");
  });

  it("flags a second copy as a duplicate, with no rename", async () => {
    const copy: NameFile = {
      ...heat,
      duplicate_of: { file_id: "f7", path: heat.new_path },
    };
    renderWith({ ...report, files: [copy], total: 1 });
    const row = (await screen.findByText("Duplicate")).closest("tr")!;
    expect(within(row).queryByText("Name is taken")).toBeNull();
    expect(within(row).queryByRole("button", { name: /Rename in/ })).toBeNull();
    expect(
      within(row)
        .getByRole("link", { name: "See the other copy" })
        .getAttribute("href"),
    ).toBe("/browse/f7");
    expect(
      within(row)
        .getByRole("link", { name: "Remove this copy" })
        .getAttribute("href"),
    ).toBe(`/browse/${heat.file_id}`);
  });

  it("keeps the reason on the page when the app did not rename", async () => {
    renameAnswer = {
      status: 422,
      body: {
        title: "Unprocessable Entity",
        detail: "what prism would rename has changed since the list was made",
      },
    };
    renderWith(report);
    await userEvent.click(
      await screen.findByRole("button", { name: "Rename in Prism" }),
    );
    await userEvent.click(
      await screen.findByRole("button", { name: "Rename 1 file" }),
    );
    expect((await screen.findByRole("alert")).textContent).toContain(
      "has changed since the list was made",
    );
  });

  it("says a subtitle file keeps its name, not that it is lost", async () => {
    renderWith({ ...report, files: [{ ...heat, left_behind: 1 }], total: 1 });
    expect(
      await screen.findByText("1 subtitle file may not be renamed"),
    ).toBeTruthy();
    expect(screen.queryByText(/left behind/)).toBeNull();
  });

  it("offers no rename for a list made before titles were recorded", async () => {
    renderWith({ ...report, files: [{ ...heat, title_id: "" }], total: 1 });
    await screen.findByText("After the next scan");
    expect(screen.queryByRole("button", { name: /Rename in/ })).toBeNull();
  });
});

describe("choosing the file, the folder or both", () => {
  // As Prism lists a movie still under its release name.
  const dynamite: NameFile = {
    ...heat,
    file_id: "f9",
    title: "A House of Dynamite",
    title_id: "m-dyn",
    year: 2025,
    name_taken: false,
    left_behind: 1,
    path: "/data/movies/A.House.Of.Dynamite.2025.1080p/a.house.of.dynamite.mp4",
    new_path:
      "/data/movies/A House of Dynamite (2025)/A House of Dynamite (2025).mp4",
    folder_changes: true,
    choices: [
      {
        scope: "both",
        new_path:
          "/data/movies/A House of Dynamite (2025)/A House of Dynamite (2025).mp4",
      },
      {
        scope: "folder",
        new_path:
          "/data/movies/A House of Dynamite (2025)/a.house.of.dynamite.mp4",
      },
      {
        scope: "file",
        new_path:
          "/data/movies/A.House.Of.Dynamite.2025.1080p/A House of Dynamite (2025).mp4",
      },
    ],
  };
  const posts = (m: ReturnType<typeof renderWith>) =>
    m.mock.calls.filter(([, init]) => init?.method === "POST");

  it("shows where the chosen way leads, and asks for that one", async () => {
    renameAnswer = {
      status: 200,
      body: {
        app: "prism",
        files: [{ path: "/x/Old/a.mp4", new_path: "/x/New/a.mp4" }],
        folders: [{ path: "/x/Old", new_path: "/x/New" }],
      },
    };
    const fetchMock = renderWith({ ...report, files: [dynamite], total: 1 });
    const pick = await screen.findByLabelText(
      "What to rename for A House of Dynamite (2025)",
    );
    const row = pick.closest("tr")!;
    // File and folder first.
    expect((pick as HTMLSelectElement).value).toBe("both");
    expect(
      within(row).getByText(
        "A House of Dynamite (2025)/A House of Dynamite (2025).mp4",
      ),
    ).toBeTruthy();
    expect(
      within(row).getByText("1 subtitle file may not be renamed"),
    ).toBeTruthy();

    // File only: it stays in its folder.
    await userEvent.selectOptions(pick, "file");
    expect(
      within(row).getByText("A House of Dynamite (2025).mp4"),
    ).toBeTruthy();
    expect(within(row).queryByText("Moves to another folder")).toBeNull();

    // Folder only: the file's name stays, so its subtitle still matches.
    await userEvent.selectOptions(pick, "folder");
    expect(
      within(row).getByText(
        "A House of Dynamite (2025)/a.house.of.dynamite.mp4",
      ),
    ).toBeTruthy();
    expect(
      within(row).queryByText("1 subtitle file may not be renamed"),
    ).toBeNull();

    await userEvent.click(
      within(row).getByRole("button", { name: "Rename in Prism" }),
    );
    // The dialog sets the folder's name before and after side by side,
    // and lists no file: with this choice the file keeps its name.
    const confirmButton = await screen.findByRole("button", {
      name: "Rename folder",
    });
    const before = screen.getByRole("table", { name: "What is renamed" });
    expect(
      within(before).getByText("A.House.Of.Dynamite.2025.1080p"),
    ).toBeTruthy();
    expect(within(before).getByText("A House of Dynamite (2025)")).toBeTruthy();
    expect(screen.getAllByText("Before")).toHaveLength(1);
    await userEvent.click(confirmButton);
    expect((await screen.findByRole("status")).textContent).toBe(
      "Prism renamed the folder of A House of Dynamite (2025). The files in it kept their names.",
    );
    const sent = posts(fetchMock);
    expect(sent).toHaveLength(1);
    expect(String(sent[0][0])).toContain("/files/f9/rename");
    expect(JSON.parse(String(sent[0][1]?.body))).toEqual({ scope: "folder" });
  });

  it("offers no choice where there is one way only, and sends no scope", async () => {
    const fetchMock = renderWith(report);
    await screen.findByRole("button", { name: "Rename in Pilot" });
    expect(screen.queryByLabelText(/What to rename/)).toBeNull();
    await userEvent.click(
      screen.getByRole("button", { name: "Rename in Pilot" }),
    );
    await userEvent.click(
      await screen.findByRole("button", { name: "Rename 1 file" }),
    );
    await screen.findByRole("status");
    expect(JSON.parse(String(posts(fetchMock)[0][1]?.body))).toEqual({});
  });

  it("names the one way when only the folder is left to rename", async () => {
    const folderOnly: NameFile = {
      ...dynamite,
      left_behind: 0,
      path: "/data/movies/A.House.Of.Dynamite.2025.1080p/A House of Dynamite (2025).mp4",
      choices: [dynamite.choices[0]].map((c) => ({
        ...c,
        scope: "folder" as const,
      })),
    };
    const fetchMock = renderWith({ ...report, files: [folderOnly], total: 1 });
    await userEvent.click(
      await screen.findByRole("button", { name: "Rename in Prism" }),
    );
    expect(screen.queryByLabelText(/What to rename/)).toBeNull();
    expect(
      await screen.findByText(
        /will rename the folder of A House of Dynamite \(2025\)/,
      ),
    ).toBeTruthy();
    await userEvent.click(
      screen.getByRole("button", { name: "Rename folder" }),
    );
    await screen.findByRole("status");
    expect(JSON.parse(String(posts(fetchMock)[0][1]?.body))).toEqual({
      scope: "folder",
    });
  });

  const clutter = [
    {
      file_id: "j1",
      path: "/x/RARBG.txt",
      name: "RARBG.txt",
      kind: "text",
      size_bytes: 31,
      linked: false,
    },
    {
      file_id: "j2",
      path: "/x/Sample/s.mkv",
      name: "Sample/s.mkv",
      kind: "sample",
      size_bytes: 1048576,
      linked: false,
    },
    {
      file_id: "j3",
      path: "/x/a.rar",
      name: "a.rar",
      kind: "archive",
      size_bytes: 2097152,
      linked: true,
    },
  ];

  it("lists the clutter ticked, removes what stays ticked, then renames", async () => {
    junk = clutter;
    renameAnswer = {
      status: 200,
      body: {
        app: "prism",
        files: [{ path: "/x/a.mp4", new_path: "/x/b.mp4" }],
        folders: [],
      },
    };
    const fetchMock = renderWith({ ...report, files: [dynamite], total: 1 });
    await userEvent.click(
      await screen.findByRole("button", { name: "Rename in Prism" }),
    );
    // Every file is listed and ticked; the linked one frees nothing.
    await screen.findByRole("button", {
      name: "Rename file and folder and remove 3 files",
    });
    const removals = screen.getByRole("table", { name: "Files to remove" });
    expect(within(removals).getAllByRole("row")).toHaveLength(4);
    expect(
      screen.getByText(
        /3 of 3 ticked\. Prism moves them to its recycle bin, which frees 1 MB/,
      ),
    ).toBeTruthy();
    expect(screen.getByText(/has another name elsewhere/)).toBeTruthy();

    await userEvent.click(screen.getByRole("checkbox", { name: "a.rar" }));
    await userEvent.click(
      screen.getByRole("button", {
        name: "Rename file and folder and remove 2 files",
      }),
    );
    expect((await screen.findByRole("status")).textContent).toBe(
      "Prism moved 2 files to its recycle bin. Prism renamed 1 file of A House of Dynamite (2025).",
    );
    // Removal first, by the paths the files have now; then the rename.
    const sent = posts(fetchMock);
    expect(sent.map(([u]) => String(u).replace(/.*\/files\//, ""))).toEqual([
      "f9/cleanup",
      "f9/rename",
    ]);
    expect(JSON.parse(String(sent[0][1]?.body))).toEqual({
      file_ids: ["j1", "j2"],
    });
  });

  it("removes nothing when nothing is ticked", async () => {
    junk = clutter;
    const fetchMock = renderWith({ ...report, files: [dynamite], total: 1 });
    await userEvent.click(
      await screen.findByRole("button", { name: "Rename in Prism" }),
    );
    await userEvent.click(
      await screen.findByRole("checkbox", { name: "All files" }),
    );
    expect(
      screen.getByText("No file is ticked, so none is removed."),
    ).toBeTruthy();
    await userEvent.click(
      screen.getByRole("button", { name: "Rename file and folder" }),
    );
    await screen.findByRole("status");
    expect(posts(fetchMock).map(([u]) => String(u))).toEqual([
      expect.stringContaining("/files/f9/rename"),
    ]);
  });

  it("says so, and renames nothing, when the app could move no file", async () => {
    junk = clutter;
    cleanupAnswer = {
      status: 200,
      body: {
        app: "prism",
        files: 0,
        bytes: 0,
        failed: [
          {
            path: "/x/RARBG.txt",
            reason: "mkdir /data/recycle-bin: permission denied",
          },
          {
            path: "/x/a.rar",
            reason: "mkdir /data/recycle-bin: permission denied",
          },
        ],
      },
    };
    const fetchMock = renderWith({ ...report, files: [dynamite], total: 1 });
    await userEvent.click(
      await screen.findByRole("button", { name: "Rename in Prism" }),
    );
    await userEvent.click(
      await screen.findByRole("button", {
        name: "Rename file and folder and remove 3 files",
      }),
    );
    expect((await screen.findByRole("alert")).textContent).toBe(
      "Prism removed nothing. 2 files could not be moved: mkdir /data/recycle-bin: permission denied. Nothing was renamed.",
    );
    expect(posts(fetchMock)).toHaveLength(1);
  });

  it("renames nothing when the removal is refused", async () => {
    junk = clutter;
    cleanupAnswer = {
      status: 422,
      body: { detail: "Prism removed nothing: no recycle bin folder is set." },
    };
    const fetchMock = renderWith({ ...report, files: [dynamite], total: 1 });
    await userEvent.click(
      await screen.findByRole("button", { name: "Rename in Prism" }),
    );
    await userEvent.click(
      await screen.findByRole("button", {
        name: "Rename file and folder and remove 3 files",
      }),
    );
    expect((await screen.findByRole("alert")).textContent).toBe(
      "Prism removed nothing: no recycle bin folder is set. Nothing was renamed.",
    );
    expect(posts(fetchMock)).toHaveLength(1);
  });

  it("says what each choice does before asking", () => {
    const both = renameQuestion(
      dynamite,
      [dynamite],
      "Prism",
      "both",
      "/data/movies",
    );
    expect(both.changes).toEqual([
      {
        what: "folder",
        from: "A.House.Of.Dynamite.2025.1080p",
        to: "A House of Dynamite (2025)",
      },
      {
        what: "file",
        from: "a.house.of.dynamite.mp4",
        to: "A House of Dynamite (2025).mp4",
      },
    ]);
    expect(
      renameQuestion(dynamite, [dynamite], "Prism", "file", "/data/movies")
        .changes,
    ).toEqual([both.changes[1]]);
    expect(both.confirmLabel).toBe("Rename file and folder");
    expect(both.message).toContain(
      "will rename the file and the folder of A House of Dynamite (2025)",
    );
    expect(both.message).toContain("Everything in the folder moves with it");
    expect(both.message).toContain(
      "1 subtitle file beside the video may not be renamed",
    );

    const folder = renameQuestion(dynamite, [dynamite], "Prism", "folder");
    expect(folder.confirmLabel).toBe("Rename folder");
    expect(folder.message).toContain("The file keeps its name.");
    expect(folder.message).not.toContain("subtitle");

    const file = renameQuestion(dynamite, [dynamite], "Prism", "file");
    expect(file.confirmLabel).toBe("Rename file");
    expect(file.message).toContain("It stays in the folder it is in.");
    expect(file.message).not.toContain("Everything in the folder");
  });

  it("says what was renamed", () => {
    const f = { path: "/x/Old/a.mp4", new_path: "/x/New/b.mp4" };
    const d = { path: "/x/Old", new_path: "/x/New" };
    expect(
      renamedText({ files: [f], folders: [d] }, "Prism", "Heat (1995)"),
    ).toBe("Prism renamed the folder and 1 file of Heat (1995).");
    expect(
      renamedText({ files: [f], folders: [] }, "Prism", "Heat (1995)"),
    ).toBe("Prism renamed 1 file of Heat (1995).");
    expect(
      renamedText({ files: [], folders: [] }, "Prism", "Heat (1995)"),
    ).toBe("Prism renamed nothing.");
  });
});
