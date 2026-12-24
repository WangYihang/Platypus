import type { Page } from "@playwright/test";

import { loginAsAdmin } from "../fixtures/auth";
import { BASELINE_HOST_ID, backendURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";
import { FakeVNC } from "../fixtures/vnc";

// Remote desktop (#645), from the switches to a picture and keys, with a VNC
// server on the machine of the agent.

const vnc = new FakeVNC();
let port: number;

async function serverSwitch(value: boolean) {
    const r = await fetch(`${backendURL}/api/v1/admin/settings/desktops.enabled`, {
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
    vnc.close();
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

/** The color in the middle of the picture. */
const color = (page: Page) =>
    page.getByRole("application").locator("canvas").evaluate((canvas: HTMLCanvasElement) =>
        [...canvas.getContext("2d")!.getImageData(canvas.width / 2, canvas.height / 2, 1, 1).data.slice(0, 3)],
    );

test("a desktop is shown, takes keys, and ends when it is turned off", async ({ page }) => {
    await loginAsAdmin(page);
    await turnOn(page);

    await page.goto(`/projects/default/hosts/${BASELINE_HOST_ID}/desktop`);
    await page.getByRole("button", { name: "Connect", exact: true }).click();
    await page.getByLabel("Password").fill("anything");
    await page.getByRole("button", { name: "Sign in", exact: true }).click();
    const desktop = page.getByRole("application", { name: /^Desktop of / });
    await expect(desktop).toBeVisible();
    await expect.poll(() => color(page)).toEqual([255, 0, 0]);

    await page.keyboard.type("hi");
    await page.getByRole("textbox", { name: "Type text" }).fill("你");
    await page.getByRole("textbox", { name: "Type text" }).press("Enter");
    await expect.poll(() => vnc.keys).toEqual([0x68, 0x69, 0x01004f60]);

    await serverSwitch(false);
    await expect(page.getByText("The desktop ended: remote desktop was turned off")).toBeVisible();
    await expect(desktop).toBeHidden();
});
