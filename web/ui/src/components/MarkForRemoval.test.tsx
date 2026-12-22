import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { MediaFile } from "@/api/files";
import type { RemovalRequest } from "@/api/removal";
import MarkForRemoval from "./MarkForRemoval";

const file = { id: "f1", name: "Heat.720p.mkv" } as MediaFile;
const keeper = { id: "f2", name: "Heat.mkv" } as MediaFile;

function request(over: Partial<RemovalRequest>): RemovalRequest {
  return {
    file_id: "f1",
    source_id: "s1",
    app: "prism",
    status: "pending",
    requested_at: "2026-01-01T00:00:00Z",
    checked_at: "2026-01-01T00:00:00Z",
    ...over,
  };
}

/**
 * Stands in for Atlas's API. list gives the marked files; mark answers a
 * POST and returns [status, body].
 */
function serve(
  list: () => RemovalRequest[],
  mark?: (body: unknown) => [number, unknown],
) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === "POST" && mark) {
        const [status, body] = mark(JSON.parse(String(init.body)));
        return new Response(JSON.stringify(body), { status });
      }
      return new Response(JSON.stringify({ requests: list() }), {
        status: 200,
      });
    }),
  );
}

afterEach(() => vi.unstubAllGlobals());

function show(props: Partial<Parameters<typeof MarkForRemoval>[0]> = {}) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MarkForRemoval file={file} sourceName="prism" {...props} />
    </QueryClientProvider>,
  );
}

describe("MarkForRemoval", () => {
  it("asks the owning app, with the copy that is kept, and then says it waits there", async () => {
    const sent: unknown[] = [];
    let marked: RemovalRequest[] = [];
    serve(
      () => marked,
      (body) => {
        sent.push(body);
        marked = [request({})];
        return [200, marked[0]];
      },
    );
    show({ keep: keeper, reason: "duplicate_identical" });
    await userEvent.click(
      await screen.findByRole("button", { name: "Mark for removal in Prism" }),
    );
    expect(
      await screen.findByText(/It waits on the Review page of Prism/),
    ).toBeInTheDocument();
    expect(sent).toEqual([
      { keep_file_id: "f2", reason: "duplicate_identical" },
    ]);
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  it("says why the app refused, and leaves the button", async () => {
    serve(
      () => [],
      () => [
        422,
        { detail: "prism refused: the file has changed since it was marked" },
      ],
    );
    show();
    await userEvent.click(
      await screen.findByRole("button", { name: "Mark for removal in Prism" }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "the file has changed since it was marked",
    );
    expect(screen.getByRole("button")).toBeEnabled();
  });

  it("shows what the app decided", async () => {
    serve(() => [
      request({ detail: "the two files are not identical after all" }),
    ]);
    const first = show();
    expect(
      await screen.findByText(
        "Prism did not remove it: the two files are not identical after all",
      ),
    ).toBeInTheDocument();
    first.unmount();

    serve(() => [request({ status: "checking" })]);
    const moving = show();
    expect(
      await screen.findByText(/Approved in Prism, which is now moving it/),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    moving.unmount();

    serve(() => [request({ status: "removed" })]);
    const second = show();
    expect(
      await screen.findByText(/Removed in Prism\. It is in the recycle bin/),
    ).toBeInTheDocument();
    second.unmount();

    // Kept there: it can be marked again.
    serve(() => [request({ status: "dismissed" })]);
    show();
    expect(
      await screen.findByText("You kept this file when Prism asked."),
    ).toBeInTheDocument();
    expect(screen.getByRole("button")).toBeInTheDocument();
  });

  it("says what removing a file with several names does", async () => {
    serve(() => []);
    // Two names in the library and one more outside it.
    const both = show({
      file: { ...file, link_count: 3 },
      linkedPaths: ["/data/movies/Other/heat.mkv"],
    });
    expect(
      await screen.findByText(
        /one other name in the library\. It is removed with it/,
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/another name outside the library/),
    ).toBeInTheDocument();
    both.unmount();

    // Both names are in the library: nothing is left outside.
    const inside = show({
      file: { ...file, link_count: 2 },
      linkedPaths: ["/data/movies/Other/heat.mkv"],
    });
    await screen.findByRole("button");
    expect(
      screen.queryByText(/another name outside the library/),
    ).not.toBeInTheDocument();
    inside.unmount();

    // One name: no note at all.
    show({ file: { ...file, link_count: 1 } });
    await screen.findByRole("button");
    expect(screen.queryByText(/other name/)).not.toBeInTheDocument();
  });

  it("offers nothing for a file that is gone, a file its app does not track, or a library without an app", async () => {
    serve(() => []);
    const untracked = show({ file: { ...file, owner_state: "untracked" } });
    await waitFor(() => expect(untracked.container).toBeEmptyDOMElement());
    untracked.unmount();
    const gone = show({
      file: { ...file, missing_since: "2026-01-01T00:00:00Z" },
    });
    await waitFor(() => expect(gone.container).toBeEmptyDOMElement());
    gone.unmount();
    const { container } = show({ sourceName: undefined });
    expect(container).toBeEmptyDOMElement();
  });
});
