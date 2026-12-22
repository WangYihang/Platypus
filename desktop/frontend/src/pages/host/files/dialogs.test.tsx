import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { FileEntryDTO } from "../../../platform/App.web";
import { ChmodDialog } from "./dialogs";

function open(over: Partial<FileEntryDTO>) {
    const onConfirm = vi.fn(async () => undefined);
    const entry: FileEntryDTO = { name: "f", size: 0, mode: 0o644, modTimeUnix: 0, isDir: false, isSymlink: false, ...over };
    const dialog = (isOpen: boolean) => (
        <ChmodDialog open={isOpen} onOpenChange={() => {}} entry={entry} onConfirm={onConfirm} />
    );
    // The dialog fills itself in when it opens.
    render(dialog(false)).rerender(dialog(true));
    return {
        onConfirm,
        input: screen.getByLabelText("Octal mode"),
        apply: screen.getByRole("button", { name: "Apply" }),
    };
}

describe("ChmodDialog (#566)", () => {
    it.each([
        [0o644, "644"],
        [0o4755, "4755"],
        [0, "000"],
    ])("starts from the real permissions %o", (mode, text) => {
        const d = open({ mode });
        expect(d.input).toHaveValue(text);
        expect(d.apply).toBeEnabled();
        expect(screen.queryByText(/not known/)).toBeNull();
    });

    it.each([
        ["unknown permissions", { mode: null }],
        ["a link, whose mode is not its target's", { mode: 0o777, isSymlink: true }],
    ])("starts empty and unsaveable for %s", async (_, over) => {
        const d = open(over);
        expect(d.input).toHaveValue("");
        expect(d.apply).toBeDisabled();
        expect(screen.getByText(/not known/)).toBeInTheDocument();
        fireEvent.submit(d.input.closest("form")!);
        expect(d.onConfirm).not.toHaveBeenCalled();

        fireEvent.change(d.input, { target: { value: "600" } });
        fireEvent.click(d.apply);
        await waitFor(() => expect(d.onConfirm).toHaveBeenCalledWith(0o600));
    });
});
