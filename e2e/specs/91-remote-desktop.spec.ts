import type { Page } from "@playwright/test";

import { loginAsAdmin } from "../fixtures/auth";
import { BASELINE_HOST_ID, backendURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";
import { LockedWindows } from "../fixtures/rdp";
import { FakeVNC } from "../fixtures/vnc";

// Remote desktop (#645), from the switches to a picture and keys, with a VNC
// server on the machine of the agent.

const vnc = new FakeVNC();
const windows = new LockedWindows();
let port: number;

async function serverSwitch(value: boolean, setting = "desktops.enabled") {
    const r = await fetch(`${backendURL}/api/v1/admin/settings/${setting}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json", Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN}` },
        body: JSON.stringify({ value }),
    });
    expect(r.ok).toBe(true);
}

test.beforeAll(async () => {
    port = await vnc.listen();
});
test.afterAll(async () => {
    await serverSwitch(false);
    await serverSwitch(true, "recordings.enabled");
    vnc.close();
    windows.close();
});

async function turnOn(page: Page) {
    await page.goto("/projects/default/settings/remote-desktop");
    await expect(page.getByText("Remote desktop is off on this server")).toBeVisible();
    await serverSwitch(true);
    await page.reload();
    await page.getByRole("switch", { name: "Allow remote desktop" }).click();
    await expect(page.getByRole("switch", { name: "Allow remote desktop" })).toBeChecked();
    await page.getByRole("textbox", { name: "Protocol and port" }).fill(`vnc:${port}`);
    await page.getByRole("button", { name: "Add", exact: true }).click();
    const list = page.getByRole("list", { name: "Desktops of the hosts" });
    await expect(list).toContainText(`vnc:${port}`);
    await page.getByRole("button", { name: "Remove vnc:5900" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Remove" }).click();
    await expect(list).not.toContainText("vnc:5900");
}

type WithDesktop = Window & { desktop?: WebSocket };

/** Keeps the connection of the open desktop in window.desktop. noVNC takes no class of our own. */
const keepSocket = () => {
    const send = WebSocket.prototype.send;
    WebSocket.prototype.send = function (data) {
        if (this.url.includes("/desktop/ws")) (window as WithDesktop).desktop = this;
        send.call(this, data);
    };
};

/** The color in the middle of the picture. */
const color = (page: Page) =>
    page.locator("canvas").evaluate((canvas: HTMLCanvasElement) =>
        [...canvas.getContext("2d")!.getImageData(canvas.width / 2, canvas.height / 2, 1, 1).data.slice(0, 3)],
    );

// The recording shows the picture, the pointer with its click, and the keys.
async function playsBack(page: Page) {
    await page.goto("/projects/default/activity/recordings?kind=desktop");
    await page.getByRole("button", { name: "Preview", exact: true }).first().click();
    const position = page.getByRole("slider", { name: "Position" });
    await expect.poll(() => color(page)).toEqual([255, 0, 0]);
    await position.press("End");
    const keys = page.getByTestId("key-strip");
    await expect(keys).toContainText("hi");
    await expect(page.getByTestId("pointer-mark")).toBeVisible();
    await page.getByRole("checkbox", { name: "Show keys" }).click();
    await expect(keys).toBeHidden();
    await position.press("Home");
    await page.getByRole("checkbox", { name: "Skip pauses" }).click();
    await page.getByRole("button", { name: "Play", exact: true }).click();
    await expect(page.getByTestId("click-ring")).toBeVisible();
    await expect(page.getByRole("button", { name: "Play", exact: true })).toBeVisible(); // it has ended
}

test("a desktop is shown, takes keys, and ends when it is turned off", async ({ page }) => {
    await page.addInitScript(keepSocket);
    await loginAsAdmin(page);
    await turnOn(page);

    await page.goto(`/projects/default/hosts/${BASELINE_HOST_ID}/desktop`);
    await expect(page.getByText("This is recorded")).toContainText("passwords too");
    const connect = page.getByRole("button", { name: "Connect", exact: true });
    await connect.click();
    await page.getByRole("button", { name: "Cancel", exact: true }).click();
    await expect(connect).toBeFocused();
    await connect.click();
    await page.getByLabel("Password").fill("anything");
    await page.getByRole("button", { name: "Sign in", exact: true }).click();
    const desktop = page.getByRole("application", { name: /^Desktop of / });
    await expect(desktop).toBeVisible();
    await expect.poll(() => color(page)).toEqual([255, 0, 0]);

    await page.keyboard.type("hi");
    await page.getByRole("textbox", { name: "Type text" }).fill("你A");
    await page.getByRole("textbox", { name: "Type text" }).press("Enter");
    await expect.poll(() => vnc.keys).toEqual([0x68, 0x69, 0x01004f60, 0xffe1, 0x41]);

    // A long text goes in portions, and then the desktop has the keyboard again.
    vnc.keys.length = 0;
    const long = "0123456789".repeat(6);
    await page.getByRole("textbox", { name: "Type text" }).fill(long);
    await page.getByRole("textbox", { name: "Type text" }).press("Enter");
    await expect(page.getByRole("progressbar", { name: "Typing" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Cancel", exact: true })).toBeFocused();
    await expect(page.getByRole("textbox", { name: "Type text" })).toBeVisible();
    await page.keyboard.press("Control+k");
    await expect.poll(() => vnc.keys).toEqual([...Array.from(long, (c) => c.charCodeAt(0)), 0xffe3, 0x6b]);
    await expect(page.getByRole("dialog")).toBeHidden();

    await desktop.click({ position: { x: 5, y: 5 } }); // beside the picture, which is not wide
    const box = (await desktop.locator("canvas").boundingBox())!;
    await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
    await page.getByRole("button", { name: "Disconnect" }).click();
    await expect(desktop).toBeHidden();
    await expect(connect).toBeFocused();
    await playsBack(page);

    await serverSwitch(false, "recordings.enabled");
    await page.goto(`/projects/default/hosts/${BASELINE_HOST_ID}/desktop`);
    await expect(page.getByText("This is not recorded")).toBeVisible();
    await page.getByRole("button", { name: "Connect", exact: true }).click();
    await page.getByLabel("Password").fill("anything");
    await page.getByRole("button", { name: "Sign in", exact: true }).click();
    await expect(desktop).toBeVisible();
    await expect(page.getByText("Not recorded", { exact: true })).toBeVisible();
    const share = page.getByRole("button", { name: "Share", exact: true });
    await expect(share).toBeVisible(); // the page has its second connection

    // In a tab it goes on while another page is open (#681).
    await page.getByTestId("host-switcher-trigger").click();
    await page.getByRole("button", { name: /^Keep .* in a tab$/ }).click();
    await page.getByRole("link", { name: "Activity" }).first().click();
    await expect(desktop).toBeHidden();
    await page.waitForTimeout(1000);
    await page.getByRole("navigation", { name: "Open hosts" }).getByRole("link").click();
    await expect(desktop).toBeVisible();
    expect(await page.evaluate(() => (window as WithDesktop).desktop!.readyState)).toBe(1); // open
    await expect.poll(() => color(page)).toEqual([255, 0, 0]);

    // As a lost connection, without a reason: it comes back by itself, but the password is not kept.
    await page.evaluate(() => (window as WithDesktop).desktop!.close());
    await expect(page.getByText("The connection was lost; what was open on the host is still there")).toBeVisible();
    await expect(page.getByLabel("Password")).toHaveValue("");
    await page.getByLabel("Password").fill("anything");
    await page.getByRole("button", { name: "Sign in", exact: true }).click();
    await expect(share).toBeVisible();
    await serverSwitch(false);
    await expect(page.getByText("The desktop ended: remote desktop was turned off")).toBeVisible();
    await expect(desktop).toBeHidden();
});

test("a Windows desktop shows its certificate first, and says why it lets nobody in", async ({ page }) => {
    const desktop = `rdp:${await windows.listen()}`;
    await serverSwitch(true);
    await loginAsAdmin(page);
    await page.goto("/projects/default/settings/remote-desktop");
    await page.getByRole("textbox", { name: "Protocol and port" }).fill(desktop);
    await page.getByRole("button", { name: "Add", exact: true }).click();
    await expect(page.getByRole("list", { name: "Desktops of the hosts" })).toContainText(desktop);

    await page.goto(`/projects/default/hosts/${BASELINE_HOST_ID}/desktop`);
    const signIn = async () => {
        await page.getByRole("combobox", { name: "Desktop" }).click();
        await page.getByRole("option", { name: /^RDP/ }).click();
        await page.getByRole("button", { name: "Connect", exact: true }).click();
        await page.getByLabel("Password").fill("anything");
        await expect(page.getByRole("button", { name: "Sign in", exact: true })).toBeDisabled();
        await page.getByLabel("User name").fill("CORP\\ann");
        await page.getByRole("button", { name: "Sign in", exact: true }).click();
    };
    const locked = page.getByText("This account is locked after too many wrong passwords");
    await signIn();
    await expect(page.getByText("Platypus does not know its certificate")).toBeVisible();
    await page.getByRole("button", { name: "It is the same, go on" }).click();
    await expect(locked).toBeVisible();
    // The certificate is known now.
    await signIn();
    await expect(locked).toBeVisible();
    await serverSwitch(false);
});
