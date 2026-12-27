import { execFileSync } from "node:child_process";
import { mkdirSync, readdirSync, readFileSync } from "node:fs";
import * as path from "node:path";

import { expect, test } from "../fixtures/test";
import { loginAsAdmin } from "../fixtures/auth";
import { postJSON } from "../fixtures/api";
import { BASELINE_AGENT_ID, BASELINE_HOST_ID, REPO_ROOT, backendURL } from "../fixtures/env";

// A secret of the project in the settings of a plugin (#602), with the real
// server and agent and a plugin that shows the settings it has.
const PLUGIN = "com.example.mailer";
const PASSWORD = "correct-horse-battery";

test("a plugin gets a secret by its name, and only the plugin shows its value", async ({ page }, info) => {
    const dir = info.outputPath("plugin");
    mkdirSync(dir, { recursive: true });
    const keyID = execFileSync("go", ["run", "./e2e/scripts/settings_plugin", dir], { cwd: REPO_ROOT, encoding: "utf8" });
    const token = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;
    const trusted = await fetch(`${backendURL}/api/v1/plugins/publishers/${keyID}`, {
        method: "PUT",
        headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json" },
        body: JSON.stringify({ pubkey: readFileSync(path.join(dir, "mailer.pub"), "utf8"), name: "Example" }),
    });
    expect(trusted.status).toBeLessThan(300);

    const answers: string[] = [];
    page.on("response", (r) => {
        if (r.url().includes("/api/v1/")) void r.text().then((text) => answers.push(text), () => undefined);
    });
    await loginAsAdmin(page);
    await page.goto(`/projects/default/hosts/${BASELINE_HOST_ID}/plugins`);
    await page.getByRole("button", { name: "Install from files" }).click();
    await page.locator('input[type="file"]').setInputFiles(readdirSync(dir).map((f) => path.join(dir, f)));
    await page.getByRole("button", { name: "Review capabilities" }).click();
    const review = page.getByRole("dialog", { name: /Mail Reports/ });
    await expect(review).toContainText("This plugin can be given secrets of the project");
    await review.getByRole("checkbox", { name: "HTTP requests" }).click();
    await review.getByRole("button", { name: "Install", exact: true }).click();
    // It goes on as a task, whose page opens.
    await expect(page.getByRole("cell", { name: "Succeeded" })).toBeVisible();
    await page.goto(`/projects/default/hosts/${BASELINE_HOST_ID}/plugins`);

    const row = page.getByRole("listitem").filter({ hasText: PLUGIN });
    const open = async () => {
        await row.getByRole("button", { name: "More actions" }).click();
        await page.getByRole("menuitem", { name: "Settings…" }).click();
        return page.getByRole("dialog", { name: "Settings of Mail Reports" });
    };
    let dialog = await open();
    await expect(dialog).toContainText("mail.example.com");
    await dialog.getByLabel("Port").fill("587");
    await dialog.getByRole("button", { name: "New secret" }).click();
    await dialog.getByLabel("Name").fill("smtp-password");
    await dialog.getByLabel("Value").fill(PASSWORD);
    await dialog.getByRole("button", { name: "Create secret" }).click();
    await expect(dialog.getByLabel("Password")).toHaveText("smtp-password");

    // The server checks against the schema: the mail server is missing.
    await dialog.getByRole("button", { name: "Save" }).click();
    await expect(dialog.getByRole("alert")).toContainText("server");
    await dialog.getByLabel("Mail server").fill("mail.example.com");
    await dialog.getByRole("button", { name: "Save" }).click();
    await expect(page.getByText("Settings of Mail Reports saved")).toBeVisible();

    dialog = await open();
    await expect(dialog.getByLabel("Password")).toHaveText("smtp-password");
    await expect(dialog.getByLabel("Mail server")).toHaveValue("mail.example.com");
    await dialog.getByRole("button", { name: "Cancel" }).click();
    expect(answers.filter((text) => text.includes(PASSWORD))).toEqual([]);

    // The plugin has the value.
    const project = (JSON.parse(process.env.PLATYPUS_E2E_PROJECTS!) as { slug: string; id: string }[]).find((p) => p.slug === "default")!;
    const shown = await postJSON<{ results: { payload?: string }[] }>(
        `${backendURL}/api/v1/projects/${project.id}/agents/bulk/plugin_call`,
        { agent_ids: [BASELINE_AGENT_ID], plugin_id: PLUGIN, method: "show" },
        token,
    );
    const settings: unknown = JSON.parse(Buffer.from(shown.results[0].payload ?? "", "base64").toString());
    expect(settings).toEqual({ server: "mail.example.com", port: 587, password: PASSWORD });
});
