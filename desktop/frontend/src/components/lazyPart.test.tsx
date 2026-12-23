import { act, fireEvent, render, screen } from "@testing-library/react";
import { Suspense } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import * as staleCode from "@/lib/staleCode";
import { whileUploading } from "@/lib/upload-senders";
import { useTerminals } from "@/terminal/terminals";

import { asDialog, lazyPart } from "./lazyPart";

const gone = () => Promise.reject(new TypeError("Failed to fetch dynamically imported module: /assets/a.js"));
const there = () => Promise.resolve({ default: () => <p>the part</p> });
const reload = vi.spyOn(staleCode, "reloadForCode");
const answers = vi.fn();

const show = async (load: () => Promise<{ default: () => React.ReactNode }>) => {
    const Part = lazyPart(load);
    render(
        <Suspense fallback="loading">
            <Part />
        </Suspense>,
    );
    await settle();
};
const settle = () => act(() => vi.advanceTimersByTimeAsync(2_000));

beforeEach(() => {
    vi.useFakeTimers();
    sessionStorage.clear();
    reload.mockReset();
    answers.mockReset().mockResolvedValue(new Response());
    vi.stubGlobal("fetch", answers);
    useTerminals.setState({ shells: [] });
});
afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
});

describe("lazyPart", () => {
    it("tries once more, so a short failure is not seen", async () => {
        await show(vi.fn(there).mockImplementationOnce(gone));
        expect(screen.getByText("the part")).toBeTruthy();
        expect(reload).not.toHaveBeenCalled();
    });

    it("loads the page again where nothing is lost", async () => {
        await show(gone);
        expect(reload).toHaveBeenCalledTimes(1);
    });

    it("stays while the server does not answer, and can try again", async () => {
        answers.mockRejectedValue(new TypeError("Failed to fetch"));
        const load = vi.fn(there).mockImplementationOnce(gone).mockImplementationOnce(gone);
        await show(load);
        expect(reload).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole("button", { name: "Try again" }));
        await settle();
        expect(screen.getByText("the part")).toBeTruthy();
    });

    it("stays while terminals are open, and says that they close", async () => {
        useTerminals.setState({ shells: [{ id: "1" }, { id: "2" }] as never });
        await show(gone);
        expect(reload).not.toHaveBeenCalled();
        expect(screen.getByRole("alert").textContent).toContain("Reloading the page closes the 2 open terminals.");
        expect(screen.getByRole("button", { name: "Reload page" })).toBeTruthy();
    });

    it.each([
        ["an upload", whileUploading],
        ["a download", staleCode.whileDownloading],
    ])("stays while %s runs", async (_, during) => {
        let end = () => {};
        const done = during(() => new Promise<void>((r) => (end = r)));
        await show(gone);
        expect(reload).not.toHaveBeenCalled();
        expect(screen.getByRole("alert").textContent).toContain("stops the transfers of this page");
        end();
        await done;
    });

    it("stays while something is not saved", async () => {
        const ask = (e: Event) => e.preventDefault();
        window.addEventListener("beforeunload", ask);
        await show(gone);
        window.removeEventListener("beforeunload", ask);
        expect(reload).not.toHaveBeenCalled();
        expect(screen.getByRole("alert").textContent).toContain("loses what is not saved");
    });

    it("says so in a dialog for a part that is one, and tries again when it is next opened", async () => {
        useTerminals.setState({ shells: [{ id: "1" }] as never });
        const load = vi.fn(there).mockImplementationOnce(gone).mockImplementationOnce(gone);
        const Part = lazyPart<{ open: boolean; onOpenChange: (open: boolean) => void }>(load, asDialog);
        const onOpenChange = vi.fn();
        render(
            <Suspense fallback="loading">
                <Part open onOpenChange={onOpenChange} />
            </Suspense>,
        );
        await settle();
        expect(screen.getByRole("alertdialog").textContent).toContain("Reloading the page closes the open terminal.");
        fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
        expect(onOpenChange).toHaveBeenCalledWith(false);
        await settle();
        expect(screen.getByText("the part")).toBeTruthy();
    });
});
