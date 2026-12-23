import * as React from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { FileEntryDTO } from "@/platform/App.web";
import FileContextMenu from "./FileContextMenu";

// A component in <ContextMenuTrigger asChild> must forward its ref and spread its props, or
// a right-click does not reach the menu.

const Tile = React.forwardRef<HTMLButtonElement, React.ButtonHTMLAttributes<HTMLButtonElement>>(
    function Tile(props, ref) {
        return (
            <button ref={ref} data-testid="tile" {...props}>
                tile
            </button>
        );
    },
);

function entry(): FileEntryDTO {
    return {
        name: "doc.txt",
        size: 100,
        mode: 0o644,
        modTimeUnix: 0,
        isDir: false,
        isSymlink: false,
    };
}

describe("<FileContextMenu> asChild forwarding", () => {
    it("opens the row menu when right-clicking a forwardRef child", () => {
        const onDownload = vi.fn();
        render(
            <FileContextMenu
                variant={{ kind: "row", entries: [entry()] }}
                onDownload={onDownload}
                onRename={vi.fn()}
                onDelete={vi.fn()}
            >
                <Tile />
            </FileContextMenu>,
        );

        // Right-click on the wrapped Tile. If the inner trigger isn't
        // wired (the bug), Download wouldn't be in the document at
        // all — the row menu never opens.
        fireEvent.contextMenu(screen.getByTestId("tile"));
        expect(screen.getByText(/^download$/i)).toBeInTheDocument();
    });
});
