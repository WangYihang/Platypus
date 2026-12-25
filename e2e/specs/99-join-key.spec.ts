import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

import { type AgentHandle, launch } from "../fixtures/agent";
import { createProject, waitForHosts } from "../fixtures/api";
import { loginAsAdmin } from "../fixtures/auth";
import { expectAccessible } from "../fixtures/axe";
import { backendURL, baseURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

let agent: AgentHandle | undefined;
test.afterEach(() => agent?.kill());

// From the switch to a real agent that joins with nothing but the key, and back
// (#680). That it finds other hosts by itself: scripts/join_nettest.
test("a host joins with a key that was made here, until the key is revoked", async ({ page }) => {
    const slug = `join-${Date.now().toString(36)}`;
    const admin = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;
    const project = await createProject(backendURL, admin, "Join", slug);
    await loginAsAdmin(page);

    // Off by default; the page of the keys leads to the switch and back.
    await page.goto(`${baseURL}/projects/${slug}/hosts/enrollment/join-keys`);
    await expect(page.getByRole("button", { name: "New join key" })).toBeDisabled();
    await page.getByRole("link", { name: "Project settings" }).click();
    await page.getByRole("switch", { name: "Let hosts join with a key" }).click();
    await page.getByRole("link", { name: "Manage keys" }).click();

    await page.getByRole("button", { name: "New join key" }).click();
    const dialog = page.getByTestId("new-join-key");
    await dialog.getByLabel("Description").fill("Web image");
    await dialog.getByLabel("Hosts", { exact: true }).fill("2");
    await dialog.getByRole("checkbox", { name: "No end date" }).click();
    await dialog.getByRole("button", { name: "Networks and tags" }).click();
    await dialog.getByLabel("Tags").fill("role=web");
    await expect(page.locator("[data-sonner-toast]")).toHaveCount(0); // that of the switch
    await expectAccessible(page);
    await dialog.getByRole("button", { name: "Create key" }).click();

    const command = page.getByText(/^platypus-agent join pjoin_/);
    const [, ...args] = (await command.innerText()).trim().split(" ");
    await expectAccessible(page);
    await page.getByRole("button", { name: "I have saved this" }).click();
    await expect(command).toHaveCount(0);
    const row = page.getByRole("row").filter({ hasText: "Web image" });
    await expect(row).toContainText("0/2");
    await expect(row).toContainText("Never");
    await expect(page.getByText(args[1]!)).toHaveCount(0);

    const home = fs.mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-join-"));
    agent = launch([...args, "--data-dir", home], home, {}, "join");
    const [host] = await waitForHosts(backendURL, admin, project.id, 1, 15_000);
    await page.goto(`${baseURL}/projects/${slug}/hosts/${host!.id}/info`);
    await expect(page.getByText("role=web")).toBeVisible(); // approved at once: nobody was asked

    // Whoever removes it is told that its key is still good.
    await page.getByRole("button", { name: "More actions" }).click();
    await page.getByRole("menuitem", { name: "Remove host…" }).click();
    const removing = page.getByRole("alertdialog");
    await expect(removing.getByText(/can still be used: Web image/)).toBeVisible();
    await expectAccessible(page);
    await removing.getByRole("button", { name: "Cancel" }).click();

    await page.goto(`${baseURL}/projects/${slug}/hosts/enrollment/join-keys`);
    await expect(row).toContainText("1/2");
    await row.getByRole("button", { name: /^Revoke/ }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Revoke" }).click();
    await expect(page.getByText("No valid join keys")).toBeVisible();
    await expect(row).toHaveCount(0);
    await page.getByText("All", { exact: true }).click();
    await expect(row).toContainText("Revoked");
});
