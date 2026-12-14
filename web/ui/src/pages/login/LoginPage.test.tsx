import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import LoginPage from "./LoginPage";

type Status = {
  authenticated: boolean;
  method: string;
  required: string;
  credentials_configured: boolean;
};

const needsLogin: Status = {
  authenticated: false,
  method: "none",
  required: "enabled",
  credentials_configured: true,
};

let assign: ReturnType<typeof vi.fn>;
let replace: ReturnType<typeof vi.fn>;
let logins: { username: string; password: string }[];

// The server: its sign-in status, and what it answers to a login.
function mockApi(status: Status | number, loginAnswer?: Response) {
  logins = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      if (url === "/api/v1/auth/login") {
        logins.push(JSON.parse(init!.body as string));
        return loginAnswer ?? new Response(null, { status: 204 });
      }
      if (typeof status === "number") return new Response(null, { status });
      return new Response(JSON.stringify(status), { status: 200 });
    }),
  );
}

function at(search: string) {
  assign = vi.fn();
  replace = vi.fn();
  vi.stubGlobal("location", {
    ...window.location,
    origin: "http://localhost:3000",
    pathname: "/login",
    search,
    assign,
    replace,
  });
}

beforeEach(() => at(""));
afterEach(() => vi.unstubAllGlobals());

async function signIn(username: string, password: string) {
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText("Username"), username);
  await user.type(screen.getByLabelText("Password"), password);
  await user.click(screen.getByRole("button", { name: "Sign in" }));
}

describe("LoginPage", () => {
  it("signs in and goes to the page the person came from", async () => {
    at("?next=%2Fbrowse%3Fclass%3Dvideo");
    mockApi(needsLogin);
    render(<LoginPage />);
    await signIn("  me ", "correct horse");
    await waitFor(() =>
      expect(assign).toHaveBeenCalledWith("/browse?class=video"),
    );
    expect(logins).toEqual([{ username: "me", password: "correct horse" }]);
  });

  it("never sends the person to another site after signing in", async () => {
    at("?next=%2F%2Fevil.example%2Fsteal");
    mockApi(needsLogin);
    render(<LoginPage />);
    await signIn("me", "correct horse");
    await waitFor(() => expect(assign).toHaveBeenCalledWith("/"));
  });

  it("says why a login failed and lets the person try again", async () => {
    mockApi(
      needsLogin,
      new Response(JSON.stringify({ detail: "Too many attempts. Wait." }), {
        status: 401,
      }),
    );
    render(<LoginPage />);
    await signIn("me", "wrong");
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Too many attempts. Wait.",
    );
    expect(assign).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Sign in" })).toBeEnabled();
  });

  it("does not offer to sign in until both fields are filled", async () => {
    mockApi(needsLogin);
    render(<LoginPage />);
    const button = await screen.findByRole("button", { name: "Sign in" });
    expect(button).toBeDisabled();
    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Username"), "   ");
    await user.type(screen.getByLabelText("Password"), "pw");
    expect(button).toBeDisabled();
    await user.type(screen.getByLabelText("Username"), "me");
    expect(button).toBeEnabled();
  });

  it("skips the form for a browser that is already let in", async () => {
    at("?next=%2Freports");
    mockApi({ ...needsLogin, authenticated: true, method: "local" });
    render(<LoginPage />);
    await waitFor(() => expect(replace).toHaveBeenCalledWith("/reports"));
    expect(screen.queryByLabelText("Username")).not.toBeInTheDocument();
  });

  it("explains that no login exists yet and shows no form", async () => {
    mockApi({ ...needsLogin, credentials_configured: false });
    render(<LoginPage />);
    expect(
      await screen.findByText(/only accepts connections from your local network/),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText("Username")).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Sign in" }),
    ).not.toBeInTheDocument();
  });

  it("says so when the server cannot be asked", async () => {
    mockApi(503);
    render(<LoginPage />);
    expect(await screen.findByRole("alert")).toHaveTextContent("HTTP 503");
    expect(screen.queryByLabelText("Username")).not.toBeInTheDocument();
  });
});
