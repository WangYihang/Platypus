import { expect, it } from "vitest";

import { pointerAt } from "./PointerMark";
import { DesktopRecording, type Range, inputOf } from "./recording";

it("reads the pointer and the keys, and leaves out a line that was cut off", () => {
    const { pointer, keys } = inputOf(
        [
            '[1,0,"move",1,2]', '[5,0,"buttons",3,4,1]', '[6,0,"move",5,6]', '[7,0,"buttons",5,6,0]', '[8,0,"down",120,"x"]', '[9,0,"up",120]',
            '[10,0,"paste","hi"]', '[11,0,"paste",{"bytes":70000,"sha256":"00"}]', '[12,0,"mo',
        ].join("\n"),
    );
    expect(pointer.map((p) => p.buttons)).toEqual([0, 1, 1, 0]);
    expect(keys.map((k) => (k.kind === "paste" ? k.text : k.kind))).toEqual(["down", "up", "hi", "70000 bytes"]);
    expect(pointerAt(pointer, 0)).toBeNull();
    expect(pointerAt(pointer, 6)).toEqual({ x: 5, y: 6, down: true, clicked: { x: 3, y: 4, ago: 1 } });
});

it("shows no click for the wheel", () => {
    expect(pointerAt([{ ms: 1, x: 0, y: 0, buttons: 8 }], 1)).toEqual({ x: 0, y: 0, down: false });
});

it("finds the blocks by the end of the file", async () => {
    // Two blocks with one stored message each, as the server writes them.
    const line = new TextEncoder().encode('{"version":1,"width":8,"height":4}\n');
    const u32 = (n: number) => [n & 255, (n >> 8) & 255, (n >> 16) & 255, n >>> 24];
    const plain = (ms: number, byte: number) => [...u32(ms), ...u32(1), byte];
    // zstd: magic, one segment with its size, one raw block that is the last.
    const packed = (p: number[]) => [0x28, 0xb5, 0x2f, 0xfd, 0x20, p.length, (p.length << 3) | 1, 0, 0, ...p];
    const blocks = [packed(plain(0, 7)), packed(plain(40, 8))];
    const head = (mark: number, i: number) => [mark, 1 - i, 0, 0, ...u32(i * 40), ...u32(i * 40), ...u32(blocks[i]!.length)];
    const file = new Uint8Array([
        ...line, ...head(66, 0), ...blocks[0]!, ...head(66, 1), ...blocks[1]!, ...head(88, 0), ...head(88, 1),
        ...new TextEncoder().encode("PDRX"), ...u32(line.length), ...u32(2),
    ]);
    const read = (range: Range) =>
        Promise.resolve({ bytes: "last" in range ? file.slice(-range.last) : file.slice(range.from, range.to), size: file.length });
    const recording = await DesktopRecording.open(read);
    expect([recording.width, recording.height, recording.blocks.map((b) => b.seek)]).toEqual([8, 4, [true, false]]);
    expect([(await recording.messages(0))[0]!.data[0], (await recording.messages(1))[0]!.data[0]]).toEqual([7, 8]);
    expect(recording.startFor(50)).toBe(0);
    expect(recording.stretches()).toEqual([]);
    // The second block: after a gap, and then only full pictures.
    file[file.length - 12 - 16 + 1] = 1 | 2 | 4;
    expect((await DesktopRecording.open(read)).stretches()).toEqual([
        { first: 0, last: 40, why: "gap" },
        { first: 40, last: 40, why: "thinned" },
    ]);
    await expect(DesktopRecording.open(() => Promise.resolve({ bytes: file.slice(0, 20), size: 20 }))).rejects.toThrow("damaged");
});
