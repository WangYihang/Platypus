// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";

import { useShowMore } from "@/lib/queries/showMore";
import LoadMoreButton from "./LoadMoreButton";

function List() {
    const { visible, remaining, more } = useShowMore(["a", "b", "c", "d", "e"], null, 2);
    return (
        <>
            <ul>{visible.map((name) => <li key={name} data-row={name} tabIndex={-1}>{name}</li>)}</ul>
            {remaining > 0 && <LoadMoreButton onClick={more} />}
        </>
    );
}

it("keeps the focus, and gives it to the first new row with the last page", async () => {
    render(<List />);
    const button = screen.getByRole("button");
    button.focus();
    await userEvent.keyboard("{Enter}");
    expect(button).toHaveFocus();
    await userEvent.keyboard("{Enter}");
    expect(button).not.toBeInTheDocument();
    expect(screen.getByText("e")).toHaveFocus();
});

// It loses the focus while it loads: after a click, taking it back must not
// scroll past the new rows.
it.each([
    ["a click", () => userEvent.click(screen.getByRole("button")), true],
    ["a key", () => userEvent.keyboard("{Enter}"), false],
])("takes the focus back after %s", async (_, press, preventScroll) => {
    const view = render(<LoadMoreButton onClick={() => {}} />);
    const button = screen.getByRole("button");
    button.focus();
    await press();
    button.blur(); // as a browser does with a disabled button
    view.rerender(<LoadMoreButton loading onClick={() => {}} />);
    const focus = vi.spyOn(button, "focus");
    view.rerender(<LoadMoreButton onClick={() => {}} />);
    expect(button).toHaveFocus();
    expect(focus).toHaveBeenCalledWith({ preventScroll });
});
