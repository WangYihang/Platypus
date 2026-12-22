import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { ServerMessage } from "./transfer";
import { useTransfers } from "./useTransfers";

// A terminal of which only the keyboard matters.
function setup() {
    const send = vi.fn();
    let receive: (m: ServerMessage) => void = () => {};
    function Terminal() {
        const { panel, onMessage } = useTransfers(() => screen.getByLabelText("shell").focus());
        receive = (m) => onMessage(m, send);
        return (
            <div>
                <textarea aria-label="shell" />
                {panel}
            </div>
        );
    }
    render(<Terminal />);
    const shell = screen.getByLabelText("shell");
    shell.focus();
    return { send, shell, receive: (m: ServerMessage) => act(async () => receive(m)) };
}

const GiB = 1 << 30;

describe("useTransfers", () => {
    it("asks once, shows the progress and gives the keyboard back", async () => {
        const { send, shell, receive } = setup();
        await receive({ type: "offer", id: 7, name: "a.txt", size: 2048 });
        const dialog = await screen.findByRole("dialog", { name: "File transfer" });
        expect(dialog.textContent).toContain("Save a.txt (2.0 KiB)?");
        expect(dialog.textContent).not.toContain("in memory");
        // The panel has the keyboard, but no button: Enter accepts nothing.
        await waitFor(() => expect(document.activeElement).toBe(dialog));

        fireEvent.click(screen.getByRole("button", { name: "Save" }));
        expect(send).toHaveBeenCalledWith({ type: "accept", id: 7 });
        await receive({ type: "file", name: "a.txt", size: 2048 });
        expect(screen.getByRole("progressbar").getAttribute("aria-valuenow")).toBe("0");
        await receive({ type: "end" });
        expect(screen.queryByRole("dialog")).toBeNull();
        expect(document.activeElement).toBe(shell);
        expect(screen.getByRole("status").textContent).toBe("File transfer complete");
    });

    it.each([GiB, -1])("says that a file of %d bytes stays in memory", async (size) => {
        const { receive } = setup();
        await receive({ type: "offer", id: 7, name: "disk.img", size });
        expect((await screen.findByRole("dialog")).textContent).toContain("in memory until it is complete");
    });

    it.each([
        ["Escape", { key: "Escape" }],
        ["Ctrl+C", { key: "c", ctrlKey: true }],
    ])("%s cancels only in the panel", async (_, key) => {
        const { send, shell, receive } = setup();
        await receive({ type: "pick", id: 8 });
        const dialog = await screen.findByRole("dialog");
        fireEvent.keyDown(shell, key);
        expect(send).not.toHaveBeenCalled();
        fireEvent.keyDown(dialog, key);
        expect(send).toHaveBeenCalledWith({ type: "cancel", id: 8 });
    });
});
