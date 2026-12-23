import { randomBytes } from "node:crypto";
import { mkdtempSync, rmSync } from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

import { fillLogin, loginAsAdmin, openBaselineHost } from "../fixtures/auth";
import { BASELINE_HOST_ID, backendURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";
import { relayedTopology, topology } from "../fixtures/topology";

const URL = "/projects/default/hosts/topology";
const answer = /\/api\/v1\/projects\/[^/]+\/topology$/;
const traffic = /\/api\/v1\/projects\/[^/]+\/topology\/traffic$/;

test("this run's own agent is connected to the server, with the mesh off", async ({ page }) => {
    await loginAsAdmin(page);
    const snapshot = page.waitForResponse(answer);
    await page.goto(URL);
    const { machines, links } = await (await snapshot).json();
    const own = machines.find((m: { host_id: string }) => m.host_id === BASELINE_HOST_ID);
    expect(own).toMatchObject({ online: true, approval_status: "approved" });
    expect(links).toContainEqual(expect.objectContaining({ a: "server", up: true, rtt_ns: expect.any(Number) }));
    const graph = page.getByRole("group", { name: /^Topology of/ });
    const host = graph.locator(`a[href$="/hosts/${BASELINE_HOST_ID}/info"]`);
    await expect(host).toHaveAccessibleName(/, Online, (<1|\d+) ms$/);
    await expect(graph).not.toContainText(BASELINE_HOST_ID);
    // With the key it is a link like any other.
    const tab = page.context().waitForEvent("page");
    await host.click({ modifiers: ["ControlOrMeta"] });
    await expect(await tab).toHaveURL(new RegExp(`/hosts/${BASELINE_HOST_ID}/info$`));
    await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("a host, its links and the keyboard", async ({ page }) => {
    await loginAsAdmin(page);
    await page.route(answer, (r) => r.fulfill({ json: relayedTopology() }));
    await page.goto(URL);
    const graph = page.getByRole("group", { name: "Topology of 10 hosts with 9 connections" });
    const host = (name: string) => graph.getByRole("link", { name: new RegExp(`^${name},`) });
    await expect(host("plc-fra-01")).toHaveAccessibleName(/3 ms, connected through db-fra-01$/);
    await expect(host("mail-ams-01")).toHaveAccessibleName(/Offline, .* ago$/);
    await expect(host("laptop-anna")).toHaveAccessibleName(/Pending approval$/);
    // The library would name the lines by the ids of both ends.
    await expect(graph.getByRole("img", { name: /^Server – gw-fra-01 · Online · \d+ ms$/ })).toBeAttached();
    // A second way is in the picture only while one of its hosts is looked at.
    const second = graph.getByRole("img", { name: /^web-fra-01 – db-fra-02 · / });
    await expect(second).toHaveCount(0);
    await host("db-fra-02").focus();
    await expect(second).toBeAttached();
    await host("gw-fra-01").focus();
    await expect(second).toHaveCount(0);
    await expect(graph.locator("[aria-label*='host-'], [aria-label^='Edge']")).toHaveCount(0);

    // Behind means below and to the right.
    const [gw, db, plc] = await Promise.all(["gw-fra-01", "db-fra-01", "plc-fra-01"].map(async (n) => (await host(n).boundingBox())!));
    expect([db.x > gw.x, db.y > gw.y, plc.x > db.x, plc.y > db.y]).toEqual([true, true, true, true]);
    expect([db.width, db.height, plc.width, plc.height]).toEqual([gw.width, gw.height, gw.width, gw.height]);

    // The end of the line to a host opens the link.
    await page.mouse.click(gw.x - 5, gw.y + gw.height / 2);
    await expect(page.getByRole("dialog")).toContainText("Server ↔ gw-fra-01");
    await page.keyboard.press("Escape");
    await host("web-fra-01").click();
    await page.getByRole("dialog", { name: "web-fra-01" }).getByRole("button", { name: /^db-fra-02/ }).click();
    await expect(page.getByRole("dialog")).toContainText("web-fra-01 ↔ db-fra-02");
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toHaveCount(0);

    // Zoomed in, the keyboard brings the next host into sight.
    for (let i = 0; i < 2; i++) await page.getByRole("button", { name: "Zoom in" }).click();
    const box = (await graph.boundingBox())!;
    const last = host("web-fra-01");
    await last.focus();
    const inside = async () => {
        const at = (await last.boundingBox())!;
        return at.width > gw.width && at.x >= box.x && at.y >= box.y && at.x + at.width <= box.x + box.width && at.y + at.height <= box.y + box.height;
    };
    await expect.poll(inside).toBe(true);
    await page.getByRole("button", { name: "Show all" }).click();
    await expect.poll(async () => (await host("gw-fra-01").boundingBox())!).toEqual(gw);
});

test("a file on its way to a host shows on its card and line", async ({ page, context }) => {
    await loginAsAdmin(page);
    await page.goto(URL);
    const graph = page.getByRole("group", { name: /^Topology of/ });
    const host = graph.locator(`a[href$="/hosts/${BASELINE_HOST_ID}/info"]`);
    await expect(host).toHaveAccessibleName(/ ms$/);
    // The rates begin with the second answer.
    await page.waitForResponse(async (r) => traffic.test(r.url()) && (await r.json()).known);

    const dir = mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-traffic-"));
    try {
        const files = await context.newPage();
        await openBaselineHost(files);
        await files.getByRole("button", { name: "Edit path" }).click();
        await files.getByLabel("Go to path").fill(dir);
        await files.getByLabel("Go to path").press("Enter");
        await expect(files.getByTestId("files-breadcrumb-row")).toContainText(path.basename(dir));
        const chooser = files.waitForEvent("filechooser");
        await files.getByRole("button", { name: "Upload", exact: true }).click();
        await (await chooser).setFiles({ name: "traffic.bin", mimeType: "application/octet-stream", buffer: randomBytes(40 * 1024 ** 2) });
        await expect(host).toHaveAccessibleName(/ ms, [\d.]+ MiB\/s$/, { timeout: 20_000 });
        await expect(graph.getByRole("img", { name: / MiB\/s$/ })).toBeAttached();
        await expect(files.getByText("Uploaded traffic.bin")).toBeVisible({ timeout: 30_000 });
        // And it is quiet again.
        await expect(host).toHaveAccessibleName(/ ms$/, { timeout: 15_000 });
    } finally {
        rmSync(dir, { recursive: true, force: true });
    }
});

test.describe("as the server serves it", () => {
    // With its Content-Security-Policy.
    test.use({ baseURL: backendURL });

    test("a large topology shows the offline hosts and counts the rest", async ({ page }) => {
        const refused: string[] = [];
        page.on("console", (m) => /Content Security Policy/i.test(m.text()) && refused.push(m.text()));
        await page.goto("/login");
        await fillLogin(page, undefined, undefined, backendURL);
        await expect(page).toHaveURL(/\/projects/);
        await page.route(answer, (r) => r.fulfill({ json: topology(300) }));
        await page.goto(URL);
        const graph = page.getByRole("group", { name: "Topology of 300 hosts with 282 connections" });
        await expect(graph.getByRole("link", { name: /, Offline, / })).toHaveCount(18);
        await expect(graph.locator("path").first()).toBeAttached();
        await expect(graph.getByRole("img", { name: /^Server – \d+ more hosts$/ })).toBeAttached();
        await graph.getByRole("link", { name: /more hosts/ }).click();
        await expect(page).toHaveURL(/\/projects\/default\/hosts$/);
        expect(refused).toEqual([]);
    });
});
