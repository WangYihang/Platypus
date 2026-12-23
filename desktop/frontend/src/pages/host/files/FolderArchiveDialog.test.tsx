import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

import FolderArchiveDialog from "./FolderArchiveDialog";

// The format of a folder's download: tar.gz by default, or tar. The dialog names what is
// packed and gives the choice to onConfirm.

describe("<FolderArchiveDialog>", () => {
    it("renders nothing when closed", () => {
        const { container } = render(
            <FolderArchiveDialog
                open={false}
                onOpenChange={vi.fn()}
                names={["nginx"]}
                onConfirm={vi.fn()}
            />,
        );
        expect(container.querySelector("[role=dialog]")).toBeNull();
    });

    it("lists every name being archived", () => {
        render(
            <FolderArchiveDialog
                open
                onOpenChange={vi.fn()}
                names={["nginx", "app-data"]}
                onConfirm={vi.fn()}
            />,
        );
        expect(screen.getByText(/nginx/)).toBeInTheDocument();
        expect(screen.getByText(/app-data/)).toBeInTheDocument();
    });

    it("offers tar.gz and tar as format choices", () => {
        render(
            <FolderArchiveDialog
                open
                onOpenChange={vi.fn()}
                names={["nginx"]}
                onConfirm={vi.fn()}
            />,
        );
        // aria-label is the bare format key — exact match avoids
        // collisions with the visible labels (e.g. "gzip-compressed").
        expect(screen.getByRole("radio", { name: "tar.gz" })).toBeInTheDocument();
        expect(screen.getByRole("radio", { name: "tar" })).toBeInTheDocument();
    });

    it("defaults to tar.gz", () => {
        render(
            <FolderArchiveDialog
                open
                onOpenChange={vi.fn()}
                names={["nginx"]}
                onConfirm={vi.fn()}
            />,
        );
        expect(screen.getByRole("radio", { name: "tar.gz" })).toBeChecked();
    });

    it("calls onConfirm with the chosen format when Download is clicked", async () => {
        const onConfirm = vi.fn();
        render(
            <FolderArchiveDialog
                open
                onOpenChange={vi.fn()}
                names={["nginx"]}
                onConfirm={onConfirm}
            />,
        );
        fireEvent.click(screen.getByRole("radio", { name: "tar" }));
        fireEvent.click(screen.getByRole("button", { name: /download/i }));
        await waitFor(() => {
            expect(onConfirm).toHaveBeenCalledWith("tar");
        });
    });
});
