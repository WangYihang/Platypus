// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it } from "vitest";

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
