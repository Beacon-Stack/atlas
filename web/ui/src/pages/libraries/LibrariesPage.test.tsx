import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ConfirmProvider } from "@beacon-shared/ConfirmDialog";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import LibrariesPage, {
  contentsText,
  emptyReason,
  libraryStateSummary,
  ownerProblemText,
  sourceSummary,
} from "./LibrariesPage";
import type { Library, SourcesAnswer } from "@/api/libraries";

const prism = {
  id: "s1",
  name: "prism",
  kind: "movies",
  api_url: "http://prism:8282",
  status: "online",
} as const;

const movies: Library = {
  id: "l1",
  source_id: "s1",
  source_name: "prism",
  kind: "movies",
  name: "Movies",
  root_path: "/data/movies",
  state: "ok",
  kept: false,
  needs_attention: false,
  file_count: 0,
  video_count: 0,
  total_bytes: 0,
  scanning: false,
  scan_found: 0,
  probe_done: 0,
  probe_total: 0,
  tracked_count: 0,
  untracked_count: 0,
  unreadable_folders: [],
};

function renderWith(sources: SourcesAnswer, libraries: Library[]) {
  const fetchMock = vi.fn(
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (init?.method === "POST" || init?.method === "DELETE")
        return new Response(null, { status: 204 });
      const body = url.includes("/libraries") ? { libraries } : sources;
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
        <LibrariesPage />
      </ConfirmProvider>
    </QueryClientProvider>,
  );
  return fetchMock;
}

/** The method and path of every request that changes something. */
function writes(fetchMock: ReturnType<typeof renderWith>): string[] {
  return fetchMock.mock.calls
    .filter(([, init]) => init?.method === "POST" || init?.method === "DELETE")
    .map(([input, init]) => `${init?.method} ${String(input)}`);
}

afterEach(() => vi.unstubAllGlobals());

describe("libraryStateSummary", () => {
  it("only calls a folder Atlas can list ready", () => {
    expect(libraryStateSummary("ok")).toEqual({ tone: "ok", label: "Ready" });
    expect(libraryStateSummary("unreachable").tone).toBe("bad");
    // An unmounted share looks empty, so empty is a warning, not ready.
    expect(libraryStateSummary("empty").tone).toBe("warn");
    expect(libraryStateSummary("excluded").label).toBe("Excluded");
  });
});

describe("sourceSummary", () => {
  it("puts a failed read ahead of what Pulse says", () => {
    expect(sourceSummary({ ...prism }).label).toBe("Online");
    expect(sourceSummary({ ...prism, sync_error: "refused" }).label).toBe(
      "Did not answer",
    );
    expect(sourceSummary({ ...prism, status: "unregistered" }).label).toBe(
      "No longer in Pulse",
    );
  });
});

describe("emptyReason", () => {
  it("names what to fix", () => {
    expect(emptyReason({ sources: [], pulse_enabled: false })).toContain(
      "ATLAS_PULSE_URL",
    );
    expect(
      emptyReason({
        sources: [],
        pulse_enabled: true,
        last_sync_error: "refused",
      }),
    ).toContain("refused");
    expect(emptyReason({ sources: [], pulse_enabled: true })).toContain(
      "asking Pulse",
    );
    expect(
      emptyReason({
        sources: [],
        pulse_enabled: true,
        last_sync_at: "2026-01-01T00:00:00Z",
      }),
    ).toContain("Pilot or Prism");
    expect(
      emptyReason({ sources: [{ ...prism }], pulse_enabled: true }),
    ).toBeNull();
  });
});

describe("LibrariesPage", () => {
  it("shows each library with its state and the reason it cannot be reached", async () => {
    renderWith(
      {
        sources: [{ ...prism }],
        pulse_enabled: true,
        last_sync_at: "2026-01-01T00:00:00Z",
      },
      [
        {
          ...movies,
          state: "unreachable",
          state_detail: "Atlas cannot find this folder.",
        },
      ],
    );
    expect(await screen.findByText("Movies")).toBeInTheDocument();
    expect(screen.getByText("Cannot be reached")).toBeInTheDocument();
    expect(screen.getByText("/data/movies")).toBeInTheDocument();
    expect(
      screen.getByText("Atlas cannot find this folder."),
    ).toBeInTheDocument();
    expect(screen.getByText("Online")).toBeInTheDocument();
  });

  it("lists the folders a scan could not read in a section of their own", async () => {
    renderWith(
      {
        sources: [{ ...prism }],
        pulse_enabled: true,
        last_sync_at: "2026-01-01T00:00:00Z",
      },
      [
        {
          ...movies,
          unreadable_folders: [
            {
              path: "/data/movies/Heat (1995)",
              detail: "permission denied",
              since: "2026-01-01T00:00:00Z",
            },
          ],
        },
      ],
    );
    const heading = await screen.findByText("1 folder could not be read");
    expect(heading).toHaveAttribute("role", "alert");
    expect(screen.getByText("/data/movies/Heat (1995)")).toBeInTheDocument();
    expect(screen.getByText(/permission denied/)).toBeInTheDocument();
  });

  it("shows no such section when every folder could be read", async () => {
    renderWith(
      {
        sources: [{ ...prism }],
        pulse_enabled: true,
        last_sync_at: "2026-01-01T00:00:00Z",
      },
      [{ ...movies }],
    );
    expect(await screen.findByText("Movies")).toBeInTheDocument();
    expect(screen.queryByText(/could not be read/)).not.toBeInTheDocument();
  });

  it("explains an empty page", async () => {
    renderWith({ sources: [], pulse_enabled: false }, []);
    expect(await screen.findByText("No libraries yet")).toBeInTheDocument();
    expect(screen.getByText(/ATLAS_PULSE_URL/)).toBeInTheDocument();
  });

  it("asks what to do with a library that lost its owner, and keeps it when told to", async () => {
    const orphan: Library = {
      ...movies,
      owner_problem: "unlisted",
      owner_missing_since: "2026-12-01T00:00:00Z",
      needs_attention: true,
    };
    const fetchMock = renderWith(
      { sources: [{ ...prism }], pulse_enabled: true },
      [orphan],
    );
    expect(await screen.findByText("Needs attention")).toBeInTheDocument();
    expect(
      screen.getByText(/Prism no longer lists this library/),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/1 library no longer has an owner/),
    ).toBeInTheDocument();

    await userEvent.click(
      screen.getByRole("button", { name: "Keep in Atlas" }),
    );
    await waitFor(() =>
      expect(writes(fetchMock)).toEqual(["POST /api/v1/libraries/l1/keep"]),
    );
  });

  it("removes a library from Atlas only after a confirmation", async () => {
    const orphan: Library = {
      ...movies,
      owner_problem: "source_gone",
      needs_attention: true,
    };
    const fetchMock = renderWith(
      { sources: [{ ...prism, status: "unregistered" }], pulse_enabled: true },
      [orphan],
    );
    await userEvent.click(
      await screen.findByRole("button", { name: "Remove from Atlas" }),
    );
    // The dialog is open; nothing has been sent yet.
    expect(
      await screen.findByText(/The files themselves are not touched/),
    ).toBeInTheDocument();
    expect(writes(fetchMock)).toEqual([]);

    const confirmButtons = screen.getAllByRole("button", {
      name: "Remove from Atlas",
    });
    await userEvent.click(confirmButtons[confirmButtons.length - 1]);
    await waitFor(() =>
      expect(writes(fetchMock)).toEqual(["DELETE /api/v1/libraries/l1"]),
    );
  });

  it("offers no keep or remove for a library that has an owner", async () => {
    renderWith({ sources: [{ ...prism }], pulse_enabled: true }, [movies]);
    expect(await screen.findByText("Movies")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Keep in Atlas" })).toBeNull();
    expect(
      screen.queryByRole("button", { name: "Remove from Atlas" }),
    ).toBeNull();
  });

  it("stops asking once a library is kept, but can still remove it", async () => {
    renderWith({ sources: [{ ...prism }], pulse_enabled: true }, [
      { ...movies, owner_problem: "unlisted", kept: true },
    ]);
    expect(
      await screen.findByText("Kept without an owner"),
    ).toBeInTheDocument();
    expect(screen.queryByText("Needs attention")).toBeNull();
    expect(screen.queryByRole("button", { name: "Keep in Atlas" })).toBeNull();
    expect(
      screen.getByRole("button", { name: "Remove from Atlas" }),
    ).toBeInTheDocument();
  });
});

describe("ownerProblemText", () => {
  it("says which way the owner was lost", () => {
    expect(ownerProblemText(movies)).toBeNull();
    expect(
      ownerProblemText({ ...movies, owner_problem: "unlisted" }),
    ).toContain("no longer lists");
    expect(
      ownerProblemText({ ...movies, owner_problem: "source_gone" }),
    ).toContain("no longer registered with Pulse");
  });
});

describe("contentsText", () => {
  it("says what a library holds, or why it cannot yet", () => {
    expect(contentsText(movies)).toBe("Not scanned yet");
    expect(contentsText({ ...movies, state: "unreachable" })).toBe(
      "Not scanned",
    );
    expect(contentsText({ ...movies, scanning: true })).toBe("Scanning…");
    expect(contentsText({ ...movies, scanning: true, scan_found: 1200 })).toBe(
      "Scanning… 1,200 files so far",
    );
    expect(
      contentsText({
        ...movies,
        scanning: true,
        scan_stage: "details",
        probe_done: 40,
        probe_total: 1257,
      }),
    ).toBe("Reading track details… 40 of 1,257 videos");
    const scanned = contentsText({
      ...movies,
      file_count: 1353,
      video_count: 257,
      total_bytes: 2 * 1024 ** 4,
      last_scan_at: new Date().toISOString(),
    });
    expect(scanned).toBe("257 videos · 1,353 files · 2 TB · scanned just now");
  });
});
