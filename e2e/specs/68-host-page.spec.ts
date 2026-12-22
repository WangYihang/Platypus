import { expect, test } from "../fixtures/test";
import { loginAsAdmin, loginAsMember, openBaselineHost } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// The page of one host (#529): heading, sidebar, and the host that is away
// or waits for approval.
const H = "/projects/default/hosts";

test("the sidebar lists the views in groups that fold, with their marks", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/host-web`);
    await expect(page).toHaveURL(`${H}/host-web/info`);

    const nav = page.getByRole("navigation", { name: "Host views" });
    await expect(nav.getByRole("button")).toHaveText([
        "Overview",
        "Files & processes",
        "System",
        "Security & network",
        "Logs & plugins",
    ]);
    await expect(nav.getByRole("link")).toHaveCount(32);
    await expect(nav.getByRole("link", { name: /^Findings/ }).getByRole("img", { name: "3 open findings" })).toBeVisible();
    await expect(nav.getByRole("link", { name: /^Sessions/ }).getByRole("img", { name: "2 live sessions" })).toBeVisible();
    await expect(nav.getByRole("link", { name: /^Config audit/ })).toHaveText("Config auditNeeds plugin");

    const system = nav.getByRole("button", { name: "System" });
    await system.focus();
    await page.keyboard.press("Enter");
    await expect(system).toHaveAttribute("aria-expanded", "false");
    await expect(nav.getByRole("link", { name: "Packages" })).toBeHidden();
    await page.keyboard.press("Enter");
    await expect(nav.getByRole("link", { name: "Packages" })).toBeVisible();

    await nav.getByRole("link", { name: "SSH" }).focus();
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(`${H}/host-web/ssh`);
    await expect(nav.locator("[aria-current=page]")).toHaveText("SSH");
});

test("a host of another OS has only the views that apply", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/host-ad/info`);
    const nav = page.getByRole("navigation", { name: "Host views" });
    await expect(nav.getByRole("link", { name: /^Services/ })).toBeVisible();
    for (const name of [/^Environment/, /^Command history/]) {
        await expect(nav.getByRole("link", { name })).toBeVisible();
    }
    for (const name of ["SSH", "Logins", "File capabilities"]) {
        await expect(nav.getByRole("link", { name })).toHaveCount(0);
    }
    await page.goto(`${H}/host-ad/ssh`);
    await expect(page.getByText("SSH is not available on this host")).toBeVisible();
});

test("old view addresses work, and an unknown one says so", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/host-web/plugin:com.platypus.sys-systemd-linux?x=1`);
    await expect(page).toHaveURL(`${H}/host-web/services?x=1`);
    await page.goto(`${H}/host-web/nonsense`);
    await expect(page.getByText("No such view")).toBeVisible();
    await page.getByRole("link", { name: "Go to Info" }).click();
    await expect(page).toHaveURL(`${H}/host-web/info`);
});

test("Info has the figures, the interfaces and, folded away, the agent's details", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/host-web/info`);
    await expect(page.getByTestId("host-metrics")).toContainText("/var is the fullest mount");
    await expect(page.getByRole("region", { name: "Network interfaces" }).getByRole("cell", { name: "docker0" })).toBeVisible();
    await expect(page.getByText("Protocol version")).toHaveCount(0);
    await page.getByRole("button", { name: /Agent details/ }).click();
    await expect(page.getByText("Protocol version")).toBeVisible();
    await expect(page.getByText("4be19d2")).toBeVisible();
    await expect(page.getByTestId("control-proof-token")).toHaveText("pp-3f8a-61cd-e072");
});

test("switching the host keeps the view", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/host-web/logins`);
    await page.getByTestId("host-switcher-trigger").click();
    await page.getByPlaceholder("Find a host…").fill("cache");
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(`${H}/host-cache/logins`);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("cache-fra-01");
});

test("an offline host keeps its stored data and offers nothing live", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/host-cache/info`);
    await expect(page.getByText(/Offline, last seen 2h.* ago\. Showing data from .*\d\d:\d\d/)).toBeVisible();
    await expect(page.getByText("6.12.13-0-virt")).toBeVisible();
    await expect(page.getByRole("button", { name: "Open terminal", exact: true })).toBeDisabled();
    await expect(page.getByRole("button", { name: /Terminal Unavailable while the host is offline/ })).toBeDisabled();

    await page.getByTestId("host-view-ssh").click();
    await expect(page.getByText("Root can log in with a password")).toBeVisible();
    await expect(page.getByRole("button", { name: "Collect now" })).toBeDisabled();
    await page.getByTestId("host-view-files").click();
    await expect(page.getByText("“Files” needs the host online")).toBeVisible();
});

test("a pending host is approved or rejected on its page", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/host-pending/info`);
    await expect(page.getByText("This host is waiting for approval.")).toBeVisible();
    await expect(page.getByRole("navigation", { name: "Host views" }).getByRole("link")).toHaveText(["Info"]);
    await expect(page.getByTestId("terminal-dock")).toHaveCount(0);

    await page.getByRole("button", { name: "Reject" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Cancel" }).click();
    expect(fleet.calls).toEqual([]);
    await page.getByRole("button", { name: "Approve" }).click();
    await expect(page.getByText("This host is waiting for approval.")).toHaveCount(0);
    expect(fleet.calls).toEqual(["POST /hosts/host-pending/approve"]);
    // The agent connects; without its event the page notices by asking.
    await expect(page.getByRole("button", { name: "Open terminal", exact: true })).toBeEnabled({ timeout: 20_000 });
});

test("a viewer looks and changes nothing", async ({ page }) => {
    await fakeFleet(page, { role: "viewer" });
    await loginAsMember(page, "viewer");
    await page.goto(`${H}/host-web/info`);
    await expect(page.getByText("Your role lets you look but not change anything.")).toBeVisible();
    await expect(page.getByRole("button", { name: /Open terminal|More actions|Add tag|Edit note/ })).toHaveCount(0);
    await expect(page.getByTestId("terminal-dock")).toHaveCount(0);

    // Reading files starts at operator (#570).
    await expect(page.getByTestId("host-view-processes")).toBeVisible();
    await expect(page.getByTestId("host-view-files")).toHaveCount(0);
    await expect(page.getByTestId("transfers-button")).toHaveCount(0);
    await page.goto(`${H}/host-web/files`);
    await expect(page.getByText("You need permission to read files on managed hosts")).toBeVisible();
});

test.describe("on a phone", () => {
    test.use({ viewport: { width: 390, height: 844 } });

    test("the views are behind one row, which closes once one is chosen", async ({ page }) => {
        await fakeFleet(page);
        await loginAsAdmin(page);
        await page.goto(`${H}/host-web/info`);
        const row = page.getByRole("button", { name: /All host views/ });
        await expect(row).toHaveText(/^Info/);
        await row.click();
        await page.getByRole("link", { name: "Logins" }).click();
        await expect(row).toHaveText(/^Logins/);
        await expect(row).toHaveAttribute("aria-expanded", "false");
        await expect(page.getByRole("link", { name: "Packages" })).toHaveCount(0);
    });
});

test("a view keeps its place while another is open", async ({ page }) => {
    await loginAsAdmin(page);
    await openBaselineHost(page);
    await page.getByText("etc", { exact: true }).dblclick({ timeout: 15_000 });
    await expect(page.getByText("hostname", { exact: true })).toBeVisible({ timeout: 15_000 });
    await page.getByTestId("host-view-info").click();
    await expect(page.getByTestId("host-metrics")).toBeVisible();
    await page.getByTestId("host-view-files").click();
    await expect(page.getByText("hostname", { exact: true })).toBeVisible();
});
