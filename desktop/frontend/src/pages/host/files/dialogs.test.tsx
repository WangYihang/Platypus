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
        // Nothing to save yet.
        expect(d.apply).toBeDisabled();
        expect(screen.queryByText(/not known/)).toBeNull();
    });

    it("says that saving removes special bits", async () => {
        const d = open({ mode: 0o4755 });
        expect(screen.getByText(/Saving removes them \(now 4755\)/)).toBeInTheDocument();
        fireEvent.submit(d.input.closest("form")!);
        expect(d.onConfirm).not.toHaveBeenCalled();

        fireEvent.change(d.input, { target: { value: "755" } });
        expect(screen.getByText(/Saving removes them/)).toBeInTheDocument();
        fireEvent.click(d.apply);
        await waitFor(() => expect(d.onConfirm).toHaveBeenCalledWith(0o755));
    });

    it("refuses special bits, and takes a leading 0", () => {
        const d = open({ mode: 0o644 });
        expect(screen.queryByText(/cannot be set here/)).toBeNull();
        fireEvent.change(d.input, { target: { value: "4755" } });
        expect(screen.getByText(/cannot be set here/)).toBeInTheDocument();
        expect(d.apply).toBeDisabled();
        fireEvent.change(d.input, { target: { value: "0755" } });
        expect(d.apply).toBeEnabled();
        fireEvent.change(d.input, { target: { value: "0644" } });
        expect(d.apply).toBeDisabled();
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
