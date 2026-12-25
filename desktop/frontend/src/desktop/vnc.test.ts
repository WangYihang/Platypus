import { expect, it, vi } from "vitest";

import { openVNC } from "./vnc";

const { sent, rfb } = vi.hoisted(() => ({ sent: [] as string[], rfb: { capsLock: null as boolean | null } }));
vi.mock("@novnc/novnc", () => ({
    default: class {
        _remoteCapsLock = rfb.capsLock;
        addEventListener() {}
        sendKey(keysym: number, _: string | null, down?: boolean) {
            sent.push((down === undefined ? "" : down ? "+" : "-") + keysym.toString(16));
        }
    },
}));
vi.mock("./viewer", async (actual) => ({ ...(await actual<typeof import("./viewer")>()), socketFor: () => new EventTarget() }));

it.each([
    ["on", true, "ffe5 +61 -61 +62 -62"],
    ["off", false, "+61 -61 +62 -62"],
    ["not known", null, "+61 -61 +62 -62"],
])("turns Caps Lock off once before a text: it is %s", async (_, capsLock, keys) => {
    rfb.capsLock = capsLock;
    sent.length = 0;
    const desktop = { projectID: "p", agentID: "a", protocol: "vnc", port: "5900", recorded: true };
    const viewer = await openVNC({} as HTMLElement, desktop, "balanced", {} as Parameters<typeof openVNC>[3]);
    viewer.type("a");
    viewer.type("b");
    expect(sent.join(" ")).toBe(keys);
});
