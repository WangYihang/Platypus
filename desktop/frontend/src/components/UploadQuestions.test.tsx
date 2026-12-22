import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { toast } from "sonner";
import { expect, it, vi } from "vitest";

import { asSender, whileUploading } from "@/lib/upload-senders";
import { askReplace } from "@/lib/uploadQuestions";
import UploadQuestions from "./UploadQuestions";

it("asks one question after another", async () => {
    render(<UploadQuestions />);
    const first = askReplace({ path: "/d/a.bin", target: { size: 2048, modified_at: "2026-12-01T00:00:00Z" }, changed: false });
    const second = askReplace({ path: "/d/b.bin", changed: true });
    expect(await screen.findByRole("alertdialog", { name: "Replace a.bin?" })).toHaveTextContent("2.0 KiB");
    await userEvent.click(screen.getByRole("button", { name: "Replace" }));
    expect(await first).toBe(true);

    await screen.findByRole("alertdialog", { name: "b.bin changed during the upload. Replace it?" });
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(await second).toBe(false);
    expect(screen.queryByRole("alertdialog")).toBeNull();
});

it("asks before the page is left while an upload runs, and only then", async () => {
    const leave = () => {
        const e = new Event("beforeunload", { cancelable: true });
        window.dispatchEvent(e);
        return e.defaultPrevented;
    };
    render(<UploadQuestions />);
    expect(leave()).toBe(false);
    let end = () => {};
    let done = Promise.resolve();
    act(() => void (done = whileUploading(() => new Promise<void>((r) => (end = r)))));
    expect(leave()).toBe(true);
    await act(async () => {
        end();
        await done;
    });
    expect(leave()).toBe(false);
});

it("says once on a phone that a locked one stops the upload", async () => {
    const info = vi.spyOn(toast, "info");
    const real = window.matchMedia;
    vi.spyOn(window, "matchMedia").mockImplementation((q) => Object.assign(real(q), { matches: q === "(pointer: coarse)" }));
    render(<UploadQuestions />);
    for (let i = 0; i < 2; i++) await act(() => asSender("t", async () => {
        await new Promise((r) => setTimeout(r, 5));
    }));
    expect(info).toHaveBeenCalledTimes(1);
    vi.restoreAllMocks();
    localStorage.clear();
});
