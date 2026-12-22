import { loginAsAdmin } from "../fixtures/auth";
import { BASELINE_HOST_ID } from "../fixtures/env";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/test";

// What a host used over time (#553).

test("a real agent's usage reaches the page and the host list", async ({ page }) => {
    // A record a minute, and the first one takes that long.
    test.setTimeout(240_000);
    await loginAsAdmin(page);
    await page.goto(`/projects/default/hosts/${BASELINE_HOST_ID}/usage`);
    await page.getByRole("tab", { name: "1 hour" }).click();
    for (const chart of [/^CPU: CPU last \d+(\.\d)?%/, /^Memory: Memory last \d+(\.\d)?%/, /^Load, 1 minute: Load last \d/, /^Disks: \/.* last \d+/]) {
        await expect(page.getByRole("figure", { name: chart })).toBeVisible({ timeout: 150_000 });
    }
    await expect(page.getByText("newer agent")).toHaveCount(0);

    await page.goto("/projects/default/hosts");
    await page.getByRole("button", { name: "Columns" }).click();
    await page.getByRole("menuitemcheckbox", { name: "CPU used" }).click();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("progressbar", { name: "CPU used" }).first()).toBeVisible();
});

test("the charts have gaps, ranges and a reading under the pointer", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts/host-web/info");
    await page.getByRole("link", { name: "Usage" }).click();
    const cpu = page.getByRole("figure", { name: /^CPU/ });
    // The line starts anew after the two hours without the agent.
    const line = cpu.locator("path.recharts-line-curve");
    await expect.poll(async () => (await line.getAttribute("d"))?.match(/M/g)?.length).toBe(2);
    await expect(page.getByText(/^Less full: \/home 13%/)).toBeVisible();

    await cpu.locator("svg").first().hover();
    await expect(cpu.getByText(/^CPU, at most \d+%/)).toBeVisible();

    await page.getByRole("tab", { name: "30 days" }).click();
    await expect(cpu.getByText(/^\d+ [A-Z][a-z]{2}$/).first()).toBeVisible();
});

test("an agent that is too old says so", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts/host-ad/usage");
    await expect(page.getByText("Recording usage needs a newer agent")).toBeVisible();
    await expect(page.getByText("No usage recorded")).toBeVisible();
});
