import { toast } from "sonner";
import { expect, it, vi } from "vitest";

import { MAX_PASTE, cutText, pasteInto } from "./clipboard";

const clipboard = vi.hoisted(() => ({ readText: vi.fn<() => Promise<string>>() }));
vi.mock("@/lib/clipboard", () => clipboard);

it("does not send what the desktop cannot take, and says so", async () => {
    const error = vi.spyOn(toast, "error");
    const pasted: string[] = [];
    const paste = async (text: string, latinOnly: boolean) => {
        clipboard.readText.mockResolvedValue(text);
        await pasteInto({ paste: (got) => void pasted.push(got), latinOnly: () => latinOnly, focus: () => {} });
    };
    const most = "a".repeat(MAX_PASTE - 1); // and a zero
    await paste(most, false);
    await paste("é", true);
    await paste("你", false);
    expect(error).not.toHaveBeenCalled();
    for (const text of [most + "a", "é".repeat(MAX_PASTE / 2), "\n".repeat(MAX_PASTE / 2)]) await paste(text, false);
    await paste("你", true);
    expect(pasted).toEqual([most, "é", "你"]);
    expect(error.mock.calls.map(([text]) => (text as string).slice(0, 26))).toEqual([...Array(3).fill("This text is too long to p"), "The VNC server of this hos"]);
});

it("writes a text in the form that the desktop knows", async () => {
    expect([...(await cutText("aé", false))]).toEqual([6, 0, 0, 0, 0, 0, 0, 2, 0x61, 0xe9]);

    const all = await cutText("你\n", true);
    expect([...all.slice(0, 4), new DataView(all.buffer).getInt32(4), ...all.slice(8, 12)]).toEqual([6, 0, 0, 0, 8 - all.length, 0x10, 0, 0, 1]);
    const plain = await new Response(new Blob([all.slice(12)]).stream().pipeThrough(new DecompressionStream("deflate"))).arrayBuffer();
    expect([...new Uint8Array(plain)]).toEqual([0, 0, 0, 6, 0xe4, 0xbd, 0xa0, 13, 10, 0]);
});
