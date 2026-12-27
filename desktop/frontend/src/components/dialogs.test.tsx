import { useState } from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { toast } from "sonner";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import ConfirmDialog from "./ConfirmDialog";
import FormDialog from "./FormDialog";
import { OFFER_AFTER_MS, type StillHere } from "./useAction";

vi.mock("sonner", () => ({ toast: { loading: vi.fn(() => "m1"), success: vi.fn(), error: vi.fn() } }));

const button = (name: string) => screen.getByRole("button", { name });
const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

/** One dialog for whatever item is chosen, as the lists have it. */
function List({ remove, stays }: { remove: (item: string) => Promise<void>; stays?: boolean }) {
    const [item, setItem] = useState<string | null>(null);
    return (
        <>
            {["a", "b"].map((i) => <button key={i} onClick={() => setItem(i)}>{i}</button>)}
            <ConfirmDialog
                open={item !== null} onOpenChange={(o) => !o && setItem(null)}
                title={`Remove ${item}?`} confirmLabel="Remove" onConfirm={() => remove(item!)} stays={stays}
            />
        </>
    );
}

beforeEach(() => {
    vi.useFakeTimers();
    vi.clearAllMocks();
});
afterEach(() => vi.useRealTimers());

describe("a dialog that waits", () => {
    it("offers after 2 seconds to go on without it, and tells the end", async () => {
        const { promise, resolve } = Promise.withResolvers<void>();
        const remove = vi.fn(() => promise);
        render(<List remove={remove} />);
        fireEvent.click(button("a"));
        fireEvent.click(button("Remove"));
        await wait(OFFER_AFTER_MS - 1);
        expect(button("Cancel")).toBeDisabled();
        await wait(1);
        fireEvent.click(button("Continue in the background"));
        expect(screen.queryByRole("alertdialog")).toBeNull();
        expect(toast.loading).toHaveBeenCalledWith("Remove a: still running");

        // The next one is not closed by the end of the first.
        fireEvent.click(button("b"));
        resolve();
        await wait(0);
        expect(toast.success).toHaveBeenCalledWith("Remove a: succeeded", { id: "m1" });
        expect(screen.getByRole("alertdialog", { name: "Remove b?" })).toBeInTheDocument();
        expect(button("Remove")).toBeEnabled();
        expect(remove).toHaveBeenCalledTimes(1);
    });

    it("tells why it failed after it was left, and in the dialog before", async () => {
        const { promise, reject } = Promise.withResolvers<void>();
        const remove = vi.fn(() => promise);
        render(<List remove={remove} />);
        fireEvent.click(button("a"));
        fireEvent.click(button("Remove"));
        await wait(OFFER_AFTER_MS);
        fireEvent.click(button("Continue in the background"));
        reject(new Error("disk full"));
        await wait(0);
        expect(toast.error).toHaveBeenCalledWith("Remove a: failed", expect.objectContaining({ id: "m1", description: "Disk full" }));

        fireEvent.click(button("b"));
        fireEvent.click(button("Remove"));
        await wait(0);
        expect(screen.getByRole("alertdialog")).toHaveTextContent("Disk full");
        expect(toast.error).toHaveBeenCalledTimes(1);
    });

    it("names in the message what its title does not", async () => {
        render(<ConfirmDialog open onOpenChange={() => {}} title="Delete this project?" about="Shop" confirmLabel="Delete" onConfirm={() => new Promise(() => {})} />);
        fireEvent.click(button("Delete"));
        await wait(OFFER_AFTER_MS);
        fireEvent.click(button("Continue in the background"));
        expect(toast.loading).toHaveBeenCalledWith("Delete this project (Shop): still running");
    });

    it("cannot be left where its answer is shown once", async () => {
        render(<List remove={() => new Promise(() => {})} stays />);
        fireEvent.click(button("a"));
        fireEvent.click(button("Remove"));
        await wait(OFFER_AFTER_MS * 5);
        expect(button("Cancel")).toBeDisabled();
    });

    it("tells a form whether the user is still there", async () => {
        const { promise, resolve } = Promise.withResolvers<void>();
        const saved = vi.fn();
        const close = vi.fn();
        const save = async (here: StillHere) => {
            await promise;
            saved(here());
        };
        render(<FormDialog open onOpenChange={close} title="Edit" onSubmit={save}>…</FormDialog>);
        fireEvent.click(button("Save"));
        await wait(OFFER_AFTER_MS);
        fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
        expect(close).toHaveBeenCalledWith(false);
        resolve();
        await wait(0);
        expect(saved).toHaveBeenCalledWith(false);
    });
});
