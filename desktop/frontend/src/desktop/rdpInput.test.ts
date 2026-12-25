import { expect, it } from "vitest";

import { button, key, locks, messages, move, typed, wheel } from "./rdpInput";

it("knows the places of keys", () => {
    const places = { Escape: [0, 1], KeyA: [0, 0x1e], Backslash: [0, 0x2b], NumLock: [0, 0x45], NumpadDecimal: [0, 0x53], F12: [0, 0x58] };
    for (const [code, event] of Object.entries(places)) expect(key(code, true), code).toEqual(event);
    expect(key("AltRight", true)).toEqual([2, 0x38]);
    expect(key("Delete", false)).toEqual([3, 0x53]);
    expect(key("ContextMenu", true)).toEqual([2, 0x5d]);
    expect(key("BrowserBack", true)).toBeUndefined();
});

it("tells of the mouse", () => {
    expect(move(258, 3)).toEqual([0x20, 0, 8, 2, 1, 3, 0]);
    expect(button(0, true, 1, 2)).toEqual([0x20, 0, 0x90, 1, 0, 2, 0]);
    expect(button(2, false, 1, 2)).toEqual([0x20, 0, 0x20, 1, 0, 2, 0]);
    expect(button(4, true, 1, 2)).toEqual([0x40, 2, 0x80, 1, 0, 2, 0]);
    expect(wheel(false, 1, 0, 0)).toEqual([0x20, 0x78, 2, 0, 0, 0, 0]);
    expect(wheel(false, -1, 0, 0)).toEqual([0x20, 0x88, 3, 0, 0, 0, 0]);
});

it("types any text", () => {
    expect(typed("你\r\n")).toEqual([[0x80, 0x60, 0x4f], [0x81, 0x60, 0x4f], [0, 0x1c], [1, 0x1c]]);
    expect(typed("😀")).toEqual([[0x80, 0x3d, 0xd8], [0x80, 0x00, 0xde], [0x81, 0x3d, 0xd8], [0x81, 0x00, 0xde]]);
});

it("puts at most 15 events in a message", () => {
    const [first, second] = messages(Array.from({ length: 16 }, () => locks(true, false, false)));
    expect([...first!]).toEqual([15 << 2, 0x80, 18, ...Array(15).fill(0x64)]);
    expect([...second!]).toEqual([1 << 2, 0x80, 4, 0x64]);
});
