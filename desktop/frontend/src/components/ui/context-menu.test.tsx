import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import {
    ContextMenu,
    ContextMenuContent,
    ContextMenuItem,
    ContextMenuSeparator,
    ContextMenuTrigger,
} from "./context-menu";

describe("<ContextMenu>", () => {
    it("opens on a right-click and shows its items", () => {
        render(
            <ContextMenu>
                <ContextMenuTrigger>
                    <div data-testid="row">target</div>
                </ContextMenuTrigger>
                <ContextMenuContent>
                    <ContextMenuItem>Open</ContextMenuItem>
                    <ContextMenuSeparator />
                    <ContextMenuItem>Delete</ContextMenuItem>
                </ContextMenuContent>
            </ContextMenu>,
        );

        // Items aren't rendered until the menu opens.
        expect(screen.queryByText("Open")).toBeNull();

        fireEvent.contextMenu(screen.getByTestId("row"));

        expect(screen.getByText("Open")).toBeInTheDocument();
        expect(screen.getByText("Delete")).toBeInTheDocument();
    });

    it("invokes onSelect when an item is clicked", () => {
        let opened = false;
        render(
            <ContextMenu>
                <ContextMenuTrigger>
                    <div data-testid="row">target</div>
                </ContextMenuTrigger>
                <ContextMenuContent>
                    <ContextMenuItem onSelect={() => (opened = true)}>Open</ContextMenuItem>
                </ContextMenuContent>
            </ContextMenu>,
        );

        fireEvent.contextMenu(screen.getByTestId("row"));
        fireEvent.click(screen.getByText("Open"));

        expect(opened).toBe(true);
    });

    function renderFolder() {
        render(
            <>
                <ContextMenu>
                    <ContextMenuTrigger tabIndex={0}>folder</ContextMenuTrigger>
                    <ContextMenuContent>
                        <ContextMenuItem onSelect={() => screen.getByLabelText("shell").focus()}>Open</ContextMenuItem>
                    </ContextMenuContent>
                </ContextMenu>
                <textarea aria-label="shell" />
            </>,
        );
        act(() => screen.getByText("folder").focus());
        fireEvent.contextMenu(screen.getByText("folder"));
    }

    it("leaves the focus to what an item opened", async () => {
        renderFolder();
        fireEvent.click(screen.getByText("Open"));
        await waitFor(() => expect(screen.getByLabelText("shell")).toHaveFocus());
        expect(screen.queryByText("Open")).toBeNull();
    });

    it("gives the focus back on Escape", async () => {
        renderFolder();
        fireEvent.keyDown(screen.getByRole("menu"), { key: "Escape" });
        await waitFor(() => expect(screen.getByText("folder")).toHaveFocus());
    });

    it("gives the focus to the page if what it was opened from is gone", async () => {
        const page = (menu: boolean) => (
            <>
                <a href="/projects">earlier</a>
                <main id="main" tabIndex={-1}>
                    {menu && (
                        <ContextMenu>
                            <ContextMenuTrigger tabIndex={0}>folder</ContextMenuTrigger>
                            <ContextMenuContent>
                                <ContextMenuItem>Open</ContextMenuItem>
                            </ContextMenuContent>
                        </ContextMenu>
                    )}
                </main>
            </>
        );
        const { rerender } = render(page(true));
        act(() => screen.getByText("earlier").focus());
        act(() => screen.getByText("folder").focus());
        fireEvent.contextMenu(screen.getByText("folder"));
        rerender(page(false));
        await waitFor(() => expect(document.getElementById("main")).toHaveFocus());
    });
});
