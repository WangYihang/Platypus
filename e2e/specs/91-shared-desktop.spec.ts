import { zstdCompressSync } from "node:zlib";

import type { Page } from "@playwright/test";

import { loginAsAdmin } from "../fixtures/auth";
import { expect, test } from "../fixtures/test";

// The page of a guest at a desktop (#619), with a server that is only a WebSocket:
// it needs no Windows.

type Protocol = "vnc" | "rdp";

/** An update with one red picture, raw, after its length. */
const RED = Buffer.alloc(4 + 16 + 800 * 600 * 4);
RED.writeUInt32LE(RED.length - 4);
RED.writeUInt16BE(1, 4 + 2);
RED.writeUInt16BE(800, 4 + 8);
RED.writeUInt16BE(600, 4 + 10);
for (let at = 20; at < RED.length; at += 4) RED[at] = 255;

/** Opens the page. It returns what the guest sent, as keys and buttons that went down and up. */
async function lookOn(page: Page, protocol: Protocol, you: "types" | "looks") {
    const sent: string[] = [];
    await page.routeWebSocket(/\/shared\/d1\/ws/, (ws) => {
        const tell = (message: object) => ws.send(JSON.stringify(message));
        ws.onMessage((message) => {
            if (typeof message === "string") sent.push((JSON.parse(message) as { type: string }).type);
            else sent.push(...(protocol === "vnc" ? vncInput : rdpInput)(message));
        });
        tell({ type: "about", owner: "ann", host_id: "h1", host: "pc", protocol, port: 1, clipboard: false, unicode: false, recorded: true, width: 800, height: 600 });
        tell({ type: "state", you });
        ws.send(zstdCompressSync(RED)); // before the page has a place for it
    });
    await loginAsAdmin(page);
    await page.goto("/projects/default/shared/d1");
    const canvas = page.locator("canvas");
    await expect(canvas).toHaveJSProperty("width", 800);
    const middle = () => canvas.evaluate((c: HTMLCanvasElement) => [...c.getContext("2d")!.getImageData(400, 300, 1, 1).data]);
    await expect.poll(middle).toEqual([255, 0, 0, 255]);
    if (you === "types") await expect(page.getByRole("textbox", { name: "Type text" })).toBeVisible();
    return { sent, canvas };
}

let buttons = 0;
function vncInput(m: Buffer): string[] {
    if (m[0] === 4) return [`${String.fromCharCode(m.readUInt32BE(4))} ${m[1] ? "down" : "up"}`];
    if (m[0] === 255) return [`${String.fromCharCode(m.readUInt32BE(4))} ${m.readUInt16BE(2) ? "down" : "up"}`];
    const before = buttons;
    buttons = m[1]! & 0x7f;
    return before === buttons ? [] : [buttons ? "button down" : "button up"];
}

/** Scancodes of 1 to 5. */
const DIGITS = ["1", "2", "3", "4", "5"];
function rdpInput(m: Buffer): string[] {
    const out: string[] = [];
    for (let at = 3, left = m[0]! >> 2; left > 0; left--) {
        const [kind, flags] = [m[at]! >> 5, m[at]! & 31];
        if (kind === 0) out.push(`${DIGITS[m[at + 1]! - 2]} ${flags & 1 ? "up" : "down"}`);
        const mouse = kind === 1 ? m.readUInt16LE(at + 1) : 0;
        if (mouse & 0x7000) out.push(mouse & 0x8000 ? "button down" : "button up");
        if (kind === 4) out.push(`${String.fromCharCode(m.readUInt16LE(at + 1))} ${flags & 1 ? "up" : "down"}`);
        at += { 0: 2, 1: 7, 2: 7, 3: 1, 4: 3 }[kind]!;
    }
    return out;
}

for (const protocol of ["vnc", "rdp"] as const) {
    test(`a guest who may operate clicks, types and drags: ${protocol}`, async ({ page }) => {
        const { sent, canvas } = await lookOn(page, protocol, "types");
        const box = (await canvas.boundingBox())!;
        const [x, y] = [box.x + box.width / 2, box.y + box.height / 2];
        const click = ["button down", "button up"];
        const want: string[] = [];
        for (const digit of DIGITS) {
            await page.mouse.click(x, y);
            await page.keyboard.press(digit);
            want.push(...click, `${digit} down`, `${digit} up`);
        }
        await page.mouse.dblclick(x, y);
        await page.keyboard.press("1");
        want.push(...click, ...click, "1 down", "1 up");
        // Ends beside the picture, over the bar of the page.
        await page.mouse.move(x, y);
        await page.mouse.down();
        await page.mouse.move(x, 20, { steps: 4 });
        await page.mouse.up();
        await page.keyboard.press("2");
        want.push(...click, "2 down", "2 up");
        await expect.poll(() => sent).toEqual(want);
        sent.length = 0;
        const long = "abcdefghij".repeat(6);
        const box2 = page.getByRole("textbox", { name: "Type text" });
        await box2.fill(long);
        await box2.press("Enter");
        await expect(page.getByRole("progressbar", { name: "Typing" })).toBeVisible();
        await expect(box2).toBeVisible();
        await page.keyboard.press("3");
        await expect.poll(() => sent).toEqual([...long, "3"].flatMap((c) => [`${c} down`, `${c} up`]));
        await page.getByRole("button", { name: "Give back control" }).click();
        await expect.poll(() => sent.at(-1)).toBe("stop");
    });

    test(`a guest who looks on clicks the picture and then a button: ${protocol}`, async ({ page }) => {
        const { sent, canvas } = await lookOn(page, protocol, "looks");
        const box = (await canvas.boundingBox())!;
        const [x, y] = [box.x + box.width / 2, box.y + box.height / 2];
        await page.mouse.click(x, y);
        await page.mouse.dblclick(x, y);
        await page.mouse.down();
        await page.mouse.move(x, 20);
        await page.mouse.up();
        await page.getByRole("button", { name: "Ask for control" }).click();
        await expect.poll(() => sent).toEqual(["ask"]);
        await expect(page.locator("#noVNC_mouse_capture_elem")).toHaveCount(0);
    });
}
