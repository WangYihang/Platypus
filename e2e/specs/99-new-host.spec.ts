import { type AgentHandle, spawnAgent } from "../fixtures/agent";
import { createProject } from "../fixtures/api";
import { loginAsAdmin } from "../fixtures/auth";
import { expectAccessible } from "../fixtures/axe";
import { backendURL, baseURL } from "../fixtures/env";
import { type Line, openLine } from "../fixtures/line";
import { expect, test } from "../fixtures/test";

let agent: AgentHandle | undefined;
let line: Line | undefined;
test.afterEach(async () => {
    await agent?.kill();
    line?.close();
});

// A real agent gets the plugins of the server over a slow line (#677), whose
// speed the test sets, so that nothing here depends on how fast the machine is.
test("a new host shows how far it is, and what waits for it goes on by itself", async ({ page }) => {
    test.slow();
    const slug = `prepared-${Date.now().toString(36)}`;
    const project = await createProject(backendURL, process.env.PLATYPUS_E2E_ADMIN_TOKEN!, "Prepared", slug);
    await loginAsAdmin(page);
    await page.goto(`${baseURL}/projects/${slug}/hosts?enroll=1`);
    await page.locator('[data-testid^="enroll-wizard-preset-pick-"]').first().click();
    await page.getByTestId("enroll-wizard-generate").click();
    await expect(page.getByTestId("enroll-wizard-run")).toBeVisible();
    await expectAccessible(page);

    line = await openLine();
    // The first plugin, 80 kB compressed, lets the terminal open: that takes longer than the steps until then.
    line.down(10_000);
    agent = await spawnAgent({ projectID: project.id, port: line.port });

    // The dialog stays, and goes on to the host.
    const arrived = page.getByTestId("enroll-wizard-arrived");
    await expect(arrived.getByRole("heading", { name: "Preparing the host" })).toBeVisible();
    await arrived.getByRole("button", { name: /Open a terminal/ }).click();
    await expect(page).toHaveURL(new RegExp(`/projects/${slug}/hosts/[^/]+`));
    const hostID = new URL(page.url()).pathname.split("/")[4]!;
    const dock = page.getByTestId("terminal-dock");
    await expect(dock.getByText("The terminal opens when the host can start one.")).toBeVisible();
    const bar = page.getByTestId("prepare-bar");
    const milestone = (name: string) => bar.getByRole("listitem").filter({ hasText: name });
    await expect(milestone("Connected")).toHaveAttribute("data-state", "done");
    await expect(milestone("Terminal")).toHaveAttribute("data-state", "running");
    await expectAccessible(page);

    line.down(1_000_000);
    await expect(milestone("Terminal")).toHaveAttribute("data-state", "done");
    await expect(page.getByTestId("terminal-started-shell")).toBeVisible();
    await expect(milestone("Security")).not.toHaveAttribute("data-state", "done");

    await bar.getByRole("button", { name: "View log" }).click();
    const log = dock.getByRole("log");
    await expect(log.getByText("Installed").first()).toBeVisible();
    await expectAccessible(page);
    // On the page of a host there is no other host to choose.
    await expect(dock.getByRole("combobox", { name: "Host" })).toHaveCount(0);

    line.down(Infinity);
    await expect(bar.getByRole("heading", { name: "The host is ready" })).toBeVisible();
    await expect(log.getByText("Ready", { exact: true })).toBeVisible();
    await expect(page.locator(".xterm")).toHaveCount(1);

    await page.goto(`${baseURL}/projects/${slug}/hosts/${hostID}/timeline`);
    await expect(page.getByText(/^The host is ready: \d+ plugins in /)).toBeVisible();
});
