// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";

const saved = vi.hoisted(() => [] as { blob: Blob; name: string }[]);
vi.mock("@/lib/saveBlob", () => ({ saveBlob: (blob: Blob, name: string) => saved.push({ blob, name }) }));
const errors = vi.hoisted(() => [] as string[]);
vi.mock("sonner", () => ({ toast: { error: (m: string) => errors.push(m) } }));

import { type SendTransfer, Transfer, type TransferView } from "./transfer";
import { nth } from "@/lib/list";

function setup() {
    const sent: Parameters<SendTransfer>[0][] = [];
    const views: (TransferView | null)[] = [];
    const transfer = new Transfer((m) => sent.push(m), (v) => views.push(v));
    return { transfer, sent, views };
}

// jsdom has a Uint8Array of its own.
const bytes = (text: string) => Uint8Array.from(new TextEncoder().encode(text));
const read = (blob: Blob) =>
    new Promise((resolve) => {
        const r = new FileReader();
        r.onload = () => resolve(r.result);
        r.readAsText(blob);
    });

beforeEach(() => {
    saved.length = 0;
    errors.length = 0;
});

describe("Transfer", () => {
    it("saves every file of a run after one question", async () => {
        const { transfer, sent, views } = setup();
        transfer.receive({ type: "offer", id: 7, name: "a.txt", size: 5 });
        expect(views.at(-1)).toEqual({ step: "offer", id: 7, name: "a.txt", size: 5 });
        transfer.accept(7);
        expect(sent).toEqual([{ type: "accept", id: 7 }]);

        transfer.receive({ type: "file", name: "a.txt", size: 5 });
        transfer.receive(bytes("he"));
        expect(views.at(-1)).toEqual({ step: "running", upload: false, name: "a.txt", done: 2, size: 5 });
        transfer.receive(bytes("llo"));
        transfer.receive({ type: "saved" });
        // The server leaves out a size of 0.
        transfer.receive({ type: "file", name: "empty" });
        transfer.receive({ type: "saved" });
        transfer.receive({ type: "end" });

        expect(saved.map((s) => s.name)).toEqual(["a.txt", "empty"]);
        expect(await read(nth(saved, 0).blob)).toBe("hello");
        expect(saved[1]?.blob.size).toBe(0);
        expect(views.at(-1)).toBeNull();
    });

    it("saves nothing of a file that did not complete", () => {
        const { transfer, sent, views } = setup();
        transfer.receive({ type: "file", name: "a.txt", size: -1 });
        transfer.receive(bytes("he"));
        expect(views.at(-1)).toMatchObject({ done: 2, size: null });
        transfer.cancel();
        expect(sent).toEqual([{ type: "cancel", id: 0 }]);
        transfer.receive({ type: "end", error: "file transfer canceled" });
        expect(saved).toEqual([]);
        expect(views.at(-1)).toBeNull();
    });

    it("sends the parts the server asks for, in order", async () => {
        const { transfer, sent, views } = setup();
        transfer.receive({ type: "pick", id: 8 });
        expect(views.at(-1)).toEqual({ step: "pick", id: 8 });
        transfer.choose(8, [new File(["hello"], "a.txt"), new File(["xyz"], "b.txt")]);
        expect(sent.shift()).toEqual({ type: "files", id: 8, files: [{ name: "a.txt", size: 5 }, { name: "b.txt", size: 3 }] });

        transfer.receive({ type: "read", size: 3 });
        transfer.receive({ type: "read", offset: 3, size: 2 });
        transfer.receive({ type: "read", file: 1, size: 3 });
        await vi.waitFor(() => expect(sent).toHaveLength(3));
        expect(sent.map((m) => new TextDecoder().decode(m as Uint8Array))).toEqual(["hel", "lo", "xyz"]);
        await vi.waitFor(() =>
            expect(views.at(-1)).toEqual({ step: "running", upload: true, name: "b.txt", done: 3, size: 3 }),
        );
    });

    it("cancels when a file cannot be read", async () => {
        const { transfer, sent } = setup();
        const file = new File(["hello"], "gone.txt");
        file.slice = () => {
            throw new Error("NotReadableError");
        };
        transfer.choose(8, [file]);
        transfer.receive({ type: "read", size: 5 });
        await vi.waitFor(() => expect(sent.at(-1)).toEqual({ type: "cancel", id: 0 }));
        expect(errors).toEqual(["gone.txt cannot be read"]);
    });

    it("refuses more files than the server takes", () => {
        const { transfer, sent } = setup();
        transfer.choose(8, Array.from({ length: 1001 }, () => new File([], "f")));
        expect(sent).toEqual([]);
        expect(errors).toEqual(["Choose at most 1000 files"]);
    });
});
