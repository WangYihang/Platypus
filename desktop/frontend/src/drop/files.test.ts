import { describe, expect, it } from "vitest";

import { droppedFiles, MAX_FILES } from "./files";

type Tree = { [name: string]: Tree | string };

function entry(name: string, what: Tree | string): FileSystemEntry {
    if (typeof what === "string") {
        return { name, isDirectory: false, file: (yes: (f: File) => void) => yes(new File([what], name)) } as unknown as FileSystemEntry;
    }
    const all = Object.entries(what).map(([n, w]) => entry(n, w));
    // As Chromium: at most 100 at a time, then none.
    return { name, isDirectory: true, createReader: () => ({ readEntries: (yes: (e: FileSystemEntry[]) => void) => yes(all.splice(0, 100)) }) } as unknown as FileSystemEntry;
}

const drop = (tree: Tree) =>
    ({ items: Object.entries(tree).map(([name, what]) => ({ kind: "file", webkitGetAsEntry: () => entry(name, what) })), files: [] }) as unknown as DataTransfer;

const many = (n: number) => Object.fromEntries(Array.from({ length: n }, (_, i) => [`f${i}`, ""]));

describe("droppedFiles", () => {
    it("finds all files in folders, hidden ones too", async () => {
        const { files: found, empty } = await droppedFiles(drop({ "a.txt": "a", photos: { ".hidden": "h", trip: { "cat.jpg": "c" }, empty: {} } }));
        expect(found.map((f) => f.name)).toEqual(["a.txt", "photos/.hidden", "photos/trip/cat.jpg"]);
        expect(empty).toBe(1);
        expect(await found[2]!.file.text()).toBe("c");
    });

    it("keeps what another program hands over, which has no entry", async () => {
        const mail = { kind: "file", webkitGetAsEntry: () => null, getAsFile: () => new File(["m"], "mail.pdf") };
        const text = { kind: "string", webkitGetAsEntry: () => null, getAsFile: () => null };
        const data = { items: [mail, text, { kind: "file", webkitGetAsEntry: () => entry("a", "a") }], files: [] } as unknown as DataTransfer;
        expect((await droppedFiles(data)).files.map((f) => f.name)).toEqual(["mail.pdf", "a"]);
    });

    it("takes up to the limit, from several lists", async () => {
        expect((await droppedFiles(drop({ many: many(MAX_FILES) }))).files).toHaveLength(MAX_FILES);
        await expect(droppedFiles(drop({ many: many(MAX_FILES), one: "" }))).rejects.toThrow("At most 1000");
        await expect(droppedFiles(drop({ empty: {} }))).rejects.toThrow("no file");
    });
});
