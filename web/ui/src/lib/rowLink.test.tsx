import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Link, MemoryRouter, Route, Routes } from "react-router-dom";
import { useRowLink } from "./rowLink";

function Row() {
  const row = useRowLink("/browse/f1");
  return (
    <table>
      <tbody>
        <tr {...row}>
          <td>
            <Link to="/browse/f1">Heat.mkv</Link>
          </td>
          <td>1.4 GB</td>
          <td>
            <Link to="/elsewhere">Movies</Link>
          </td>
        </tr>
      </tbody>
    </table>
  );
}

function renderRow() {
  render(
    <MemoryRouter>
      <Routes>
        <Route path="/" element={<Row />} />
        <Route path="/browse/:id" element={<p>the file page</p>} />
        <Route path="/elsewhere" element={<p>another page</p>} />
      </Routes>
    </MemoryRouter>,
  );
}

describe("useRowLink", () => {
  it("opens the page from a click anywhere in the row", async () => {
    renderRow();
    await userEvent.click(screen.getByText("1.4 GB"));
    expect(screen.getByText("the file page")).toBeInTheDocument();
  });

  it("leaves a link inside the row to go where it points", async () => {
    renderRow();
    await userEvent.click(screen.getByText("Movies"));
    expect(screen.getByText("another page")).toBeInTheDocument();
  });
});
