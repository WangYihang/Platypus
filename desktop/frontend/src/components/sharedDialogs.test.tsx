import { useState } from "react";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import ConfirmDialog from "@/components/ConfirmDialog";
import SecretDialog from "@/components/SecretDialog";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";

function Confirm({ onConfirm }: { onConfirm: () => unknown }) {
    const [open, setOpen] = useState(false);
    return (
        <>
            <button onClick={() => setOpen(true)}>Remove host</button>
            <ConfirmDialog
                open={open}
                onOpenChange={setOpen}
                title="Remove web-01?"
                confirmLabel="Remove"
                destructive
                onConfirm={onConfirm}
            />
        </>
    );
}

describe("<DialogContent>", () => {
    it("gives focus back to what opened it, also when a field in it took the focus", async () => {
        const user = userEvent.setup();
        function Rename() {
            const [open, setOpen] = useState(false);
            return (
                <>
                    <button onClick={() => setOpen(true)}>Rename</button>
                    <Dialog open={open} onOpenChange={setOpen}>
                        <DialogContent aria-describedby={undefined}>
                            <DialogTitle>Rename</DialogTitle>
                            <input autoFocus />
                        </DialogContent>
                    </Dialog>
                </>
            );
        }
        render(<Rename />);
        await user.click(screen.getByRole("button", { name: "Rename" }));
        expect(await screen.findByRole("textbox")).toHaveFocus();
        await user.keyboard("{Escape}");
        await waitFor(() => expect(screen.getByRole("button", { name: "Rename" })).toHaveFocus());
    });
});

describe("<ConfirmDialog>", () => {
    it("closes when the action is done and gives focus back to the trigger", async () => {
        const user = userEvent.setup();
        const onConfirm = vi.fn().mockResolvedValue(undefined);
        render(<Confirm onConfirm={onConfirm} />);
        await user.click(screen.getByRole("button", { name: "Remove host" }));
        await user.click(screen.getByRole("button", { name: "Remove" }));
        await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
        expect(onConfirm).toHaveBeenCalledOnce();
        await waitFor(() => expect(screen.getByRole("button", { name: "Remove host" })).toHaveFocus());
    });

    it("stays open with the reason when the action fails", async () => {
        const user = userEvent.setup();
        render(<Confirm onConfirm={() => Promise.reject(new Error("host is busy"))} />);
        await user.click(screen.getByRole("button", { name: "Remove host" }));
        await user.click(screen.getByRole("button", { name: "Remove" }));
        expect(await screen.findByText("Host is busy")).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "Remove" })).toBeEnabled();
    });

    it("cannot be dismissed or repeated while the action runs", async () => {
        const user = userEvent.setup();
        const onConfirm = vi.fn(() => new Promise(() => {}));
        render(<Confirm onConfirm={onConfirm} />);
        await user.click(screen.getByRole("button", { name: "Remove host" }));
        const remove = screen.getByRole("button", { name: "Remove" });
        await user.click(remove);
        expect(remove).toBeDisabled();
        await user.keyboard("{Escape}");
        expect(screen.getByRole("alertdialog")).toBeInTheDocument();
        expect(onConfirm).toHaveBeenCalledOnce();
    });
});

describe("<SecretDialog>", () => {
    it("closes only through the explicit confirmation", async () => {
        const user = userEvent.setup();
        const onSaved = vi.fn();
        render(
            <SecretDialog open title="Token created" onSaved={onSaved}>
                plt_secret
            </SecretDialog>,
        );
        await user.keyboard("{Escape}");
        expect(onSaved).not.toHaveBeenCalled();
        expect(screen.queryByRole("button", { name: /close/i })).toBeNull();
        await user.click(screen.getByRole("button", { name: /I have saved this/i }));
        expect(onSaved).toHaveBeenCalledOnce();
    });
});
