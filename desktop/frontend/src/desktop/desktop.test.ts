import { expect, it } from "vitest";

import { endText } from "./end";
import { typeText } from "./keysym";

it.each([
    ["turned_off", "The desktop ended: remote desktop was turned off, or this port is no longer allowed."],
    ["desktop_failed: this is not a VNC server", "The desktop cannot be shown: this is not a VNC server"],
    ["desktop_refused: locked", "This account is locked after too many wrong passwords. Try again later, or have it unlocked on the host."],
    ["desktop_refused: 0xc0000001", "The desktop did not let you in: 0xc0000001"],
    ["ended_by:zhao: min", "zhao: min ended this desktop."],
    // The browser says nothing when a connection breaks.
    ["", "The connection to the server was lost, or it did not open the desktop. A user may have 10 desktops open."],
    ["constructor", "The connection to the server was lost, or it did not open the desktop. A user may have 10 desktops open."],
])("says why a desktop ended: %s", (reason, text) => expect(endText(reason, false)).toBe(text));

it("says that an open desktop can be opened again", () =>
    expect(endText("", true)).toBe("The connection to the server was lost. What was open on the host is still there: connect again."));

it("types letters, others and new lines", () => {
    const keys: number[] = [];
    typeText("aé\r\n你😀", (keysym, down) => down && keys.push(keysym));
    expect(keys).toEqual([0x61, 0xe9, 0xff0d, 0x01004f60, 0x0101f600]);
});

it("holds Shift only for what needs it", () => {
    const sent: string[] = [];
    typeText("aB9!", (keysym, down) => sent.push((down ? "+" : "-") + (keysym === 0xffe1 ? "Shift" : String.fromCharCode(keysym))));
    expect(sent.join(" ")).toBe("+a -a +Shift +B -B -Shift +9 -9 +Shift +! -! -Shift");
});
