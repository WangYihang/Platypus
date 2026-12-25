import { toast } from "sonner";
import { expect, it, vi } from "vitest";

import { MAX_PASTE, pasteInto } from "./DesktopKeys";
import { wholeMessages } from "./picture";

const clipboard = vi.hoisted(() => ({ readText: vi.fn<() => Promise<string>>() }));
vi.mock("@/lib/clipboard", () => clipboard);

it("refuses a text that would end the desktop, and says so", async () => {
    const error = vi.spyOn(toast, "error");
    const pasted: number[] = [];
    const viewer = { paste: (text: string) => void pasted.push(text.length), focus: () => {} };
    const most = MAX_PASTE - 1; // and a zero
    for (const text of ["a".repeat(most), "a".repeat(most + 1), "é".repeat(most / 2 + 1), "\n".repeat(most / 2 + 1)]) {
        clipboard.readText.mockResolvedValue(text);
        await pasteInto(viewer);
    }
    expect(pasted).toEqual([most]);
    expect(error.mock.calls).toEqual(Array(3).fill(["This text is too long to paste: at most 1 MiB at once."]));
});

it("sends a text that comes in pieces as one message", () => {
    const sent: number[][] = [];
    const send = wholeMessages((message) => sent.push([...message]));
    const key = [4, 1, 0, 0, 0, 0, 0, 97];
    // The second piece looks like a key; the last text is of the extended form.
    for (const piece of [key, [6, 0, 0, 0, 0, 0, 0, 4, 1], [4, 1], [2], key, [6, 0, 0, 0, 255, 255, 255, 254], [9, 9], key]) {
        send(new Uint8Array(piece));
    }
    expect(sent).toEqual([key, [6, 0, 0, 0, 0, 0, 0, 4, 1, 4, 1, 2], key, [6, 0, 0, 0, 255, 255, 255, 254, 9, 9], key]);
});
