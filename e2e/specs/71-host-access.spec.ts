import { expect, test } from "../fixtures/test";
import { loginAsAdmin, loginAsMember, openBaselineHost } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// The SSH view (#444), the Logins view (#445), the Autostart view (#443)
// and the Containers view (#446).
const H = "/projects/default/hosts";

test("SSH shows findings, settings, host keys and who can log in", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/host-web/ssh`);
    const view = page.getByTestId("host-view-body-ssh");

    await expect(view.getByText("Not everything was read")).toBeVisible();
    await expect(view.getByText("Accounts not covered in full: postgres")).toBeVisible();
    await view.getByRole("button", { name: /Root can log in with a password/ }).click();
    await expect(view.getByText("/etc/ssh/sshd_config.d/50-cloud.conf:3")).toBeVisible();
    await expect(view.getByText(/Set PermitRootLogin/)).toBeVisible();

    const settings = view.getByRole("region", { name: "Effective settings" });
    await expect(settings).toContainText("OpenSSH_9.6p1 · As sshd reports it");
    await expect(settings.getByRole("row", { name: /^maxauthtries/ })).toHaveText("maxauthtries63sshd");
    await expect(view.getByRole("region", { name: "Host keys" }).getByRole("row")).toHaveCount(3);

    const keys = view.getByTestId("ssh-authorized-keys-table").locator("tbody tr");
    await expect(keys).toHaveCount(3);
    await expect(keys.nth(0)).toContainText("14 minutes ago");
    await expect(keys.nth(1)).toContainText("3 days ago, on another host");
    await expect(keys.nth(1)).toContainText("from=198.51.100.0/24");
    await expect(keys.nth(2)).toContainText("Not seen");

    await view.getByRole("button", { name: "Collect now" }).click();
    await expect(page.getByText("SSH audit done: 2 findings, 3 authorized keys")).toBeVisible();
    expect(fleet.calls).toEqual(["POST /hosts/host-web/ssh-audit/refresh"]);
});

test("Logins shows the summary, what is missing, and a timeline to filter", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/host-web/logins`);
    const view = page.getByTestId("host-view-body-logins");
    await expect(view.getByRole("region", { name: "Summary" })).toContainText("Failed attempts2951");

    const coverage = view.getByRole("region", { name: "Coverage" });
    await expect(coverage).toContainText("/var/log/btmp: permission denied");
    await expect(coverage).toContainText("1 gap in the timeline");
    await expect(coverage).toContainText("The next collection goes on there.");

    const rows = view.getByTestId("login-timeline-table").locator("tbody tr");
    await expect(rows).toHaveCount(9);
    await expect(rows.nth(3)).toContainText("5 times");
    await expect(rows.nth(4)).toContainText("logged out after 1h");
    await view.getByRole("button", { name: "Filter", exact: true }).click();
    await page.getByRole("menuitemcheckbox", { name: "Failure" }).click();
    await page.keyboard.press("Escape");
    await expect(rows).toHaveCount(2);
    await expect(page).toHaveURL(/\?details=failure$/);
    await view.getByRole("button", { name: "User", exact: true }).click();
    await page.getByPlaceholder("User name").fill("nobody");
    await page.getByPlaceholder("User name").press("Enter");
    await page.keyboard.press("Escape");
    await expect(view.getByText("No events match")).toBeVisible();
    await view.getByRole("button", { name: "Clear filters" }).click();
    await expect(rows).toHaveCount(9);
});

test("Autostart shows findings, what starts, and what was not read", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/host-web/autostart`);
    const view = page.getByTestId("host-view-body-autostart");
    const rows = view.getByTestId("autostart-table").locator("tbody tr");

    await expect(view.getByText("the home of postgres could not be read")).toBeVisible();
    await expect(rows).toHaveCount(7);
    await expect(rows.nth(0)).toContainText("Downloads and runs");
    await expect(rows.nth(4)).toContainText("Off");
    await expect(view.getByRole("region", { name: "Coverage" })).toContainText("41 systemd units from packages that nothing starts");
    await view.getByRole("button", { name: /2 files and lines could not be read/ }).click();
    await expect(view.getByText("/etc/cron.d/backup:9:")).toBeVisible();

    // From a finding to its entries, and the script text stays out.
    await view.getByRole("button", { name: /sudo allows everything/ }).click();
    await view.getByRole("button", { name: "Show the entries" }).click();
    await expect(rows).toHaveCount(1);
    await expect(page).toHaveURL(/flags=sudo_all_without_password/);
    await view.getByRole("button", { name: "Clear" }).click();
    await expect(rows).toHaveCount(7);
    await view.getByPlaceholder("Search name, file, user or command").fill(".bashrc");
    await expect(rows).toHaveCount(1);
    await rows.first().click();
    await expect(view.getByText("The text stays on the host")).toBeVisible();
    await expect(view.getByText("Lines 112, 118 and 3 more")).toBeVisible();

    await view.getByRole("button", { name: "Collect now" }).click();
    await expect(page.getByText("Collected 7 entries, 2 findings")).toBeVisible();
    expect(fleet.calls).toEqual(["POST /hosts/host-web/autostart/refresh"]);

    await view.getByRole("link", { name: "/home/ada/.bashrc" }).click();
    await expect(page).toHaveURL(/\/files\?file=/);
});

test("Containers shows runtimes, containers and images, each list with its own search", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/host-web/containers`);
    const view = page.getByTestId("host-view-body-containers");
    const rows = view.getByTestId("containers-table").locator("tbody tr");
    const images = view.getByTestId("container-images-table").locator("tbody tr");

    // A runtime that tells only a part is not taken for the whole.
    await expect(view.getByRole("alert")).toContainText("the containers and images of podman");
    await expect(view.getByText("Not here")).toBeVisible();
    await expect(rows).toHaveCount(4);
    await expect(rows.nth(1)).toContainText("Runtime socket");
    await expect(images).toHaveCount(3);
    await expect(images.nth(2)).toContainText("No tag");

    await view.getByRole("button", { name: /can control the container runtime/ }).click();
    await view.getByRole("button", { name: "Show the containers" }).click();
    await expect(rows).toHaveCount(1);
    await expect(page).toHaveURL(/flags=runtime_socket/);
    await rows.first().click();
    await expect(view.getByText("/var/run/docker.sock → /var/run/docker.sock (read-only)")).toBeVisible();
    await view.getByRole("button", { name: "Clear" }).click();
    await expect(images).toHaveCount(3);

    await view.getByPlaceholder("Search tag or ID").fill("traefik");
    await expect(images).toHaveCount(1);
    await expect(page).toHaveURL(/image=traefik/);
    await view.getByPlaceholder("Search name, image, ID or command").fill("api");
    await expect(page).toHaveURL(/q=api/);
    await expect(page).toHaveURL(/image=traefik/);
    await expect(images).toHaveCount(1);

    await view.getByRole("button", { name: "Collect now" }).click();
    await expect(page.getByText("Collected 4 containers, 3 images, 3 findings")).toBeVisible();
    // The first when the page was opened: the last collection was 2 hours ago.
    expect(fleet.calls).toEqual(["POST /hosts/host-web/containers/refresh", "POST /hosts/host-web/containers/refresh"]);
});

test("A container shows its log, and starts and stops", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/host-web/containers`);

    await page.getByRole("button", { name: "Logs of migrate" }).click();
    const sheet = page.getByRole("dialog");
    await expect(sheet.getByRole("log")).toContainText("cannot read tls.key");
    await sheet.getByRole("switch", { name: "Live" }).click();
    await expect(sheet.getByRole("log")).toContainText("GET /cart 200");
    await sheet.getByRole("button", { name: "Start", exact: true }).click();
    await expect(page.getByText("Start migrate: succeeded")).toBeVisible();
    await page.keyboard.press("Escape");

    // Made with --rm: the server refuses, and the page asks once more.
    await page.getByRole("button", { name: "Actions for traefik" }).click();
    await page.getByRole("menuitem", { name: "Stop" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Stop", exact: true }).click();
    await page.getByRole("button", { name: "Stop and delete" }).click();
    await expect(page.getByText("Stop traefik: succeeded")).toBeVisible();
    const [migrate, traefik] = ["d", "b"].map((c) => `/hosts/host-web/containers/${c.repeat(64)}`);
    expect(fleet.calls).toEqual(["POST /hosts/host-web/containers/refresh", `POST ${migrate}/start`, `POST ${traefik}/stop`, `POST ${traefik}/stop`]);
});

test("A container has a terminal, and says why when it has no shell", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    const opened = new Set<string>();
    await page.routeWebSocket(/\/terminal\/ws/, (ws) => {
        const container = new URL(ws.url()).searchParams.get("container") ?? "";
        opened.add(container);
        // The server answers once it knows the size.
        let size = false;
        ws.onMessage(() => {
            if (size) return;
            size = true;
            if (container === "b".repeat(64)) return void ws.close({ code: 4001, reason: "shell_failed: the container has no shell" });
            ws.send(Buffer.from("4/bin/bash"));
            ws.send(Buffer.from("0root@api:/app# "));
        });
    });
    await page.goto(`${H}/host-web/containers`);
    await expect(page.getByRole("button", { name: "Terminal in migrate" })).toBeDisabled();

    await page.getByRole("button", { name: "Terminal in api" }).click();
    const dock = page.getByTestId("terminal-dock");
    await expect(dock.getByRole("tablist", { name: "Terminals" }).getByRole("tab", { name: "api · web-fra-01" })).toBeVisible();
    await expect(page.locator(".xterm-rows")).toContainText("root@api:/app#");

    await page.getByRole("button", { name: "Terminal in traefik" }).click();
    await expect(page.getByText("No terminal in traefik")).toBeVisible();
    await expect(page.getByText(/neither bash nor sh/)).toBeVisible();
    await expect(dock.getByRole("tablist", { name: "Terminals" }).getByRole("tab")).toHaveCount(1);
    expect([...opened]).toEqual(["a".repeat(64), "b".repeat(64)]);
});

test("Autostart and the live lists lead to each other", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/host-web/services`);
    await page.getByRole("link", { name: "What of this starts by itself" }).click();
    await expect(page).toHaveURL(`${H}/host-web/autostart?kind=systemd`);
    const rows = page.getByTestId("autostart-table").locator("tbody tr");
    await expect(rows).toHaveCount(2);
    await rows.first().click();
    await page.getByRole("link", { name: "Open in Services" }).click();
    await expect(page).toHaveURL(`${H}/host-web/services?q=nginx.service`);
});

test("what a viewer may not see is called hidden, or refused", async ({ page }) => {
    await fakeFleet(page, { role: "viewer" });
    await loginAsMember(page, "viewer");
    // The refusals are answers here, but the browser logs them.
    await page.goto(`${H}/host-web/ssh`);
    const view = page.getByTestId("host-view-body-ssh");
    await expect(view.getByText(/Commands and key options are hidden: your project role lacks inventory:secrets/)).toBeVisible();
    await expect(view.getByRole("row", { name: /^subsystem/ })).toContainText("Hidden");
    await expect(view.getByTestId("ssh-authorized-keys-table").locator("tbody tr").nth(1)).toContainText("from=Hidden");
    await expect(view.getByTestId("ssh-authorized-keys-table").locator("tbody tr").first()).toContainText("Hidden");
    await expect(view).not.toContainText("[redacted]");
    await expect(view.getByRole("button", { name: "Collect now" })).toBeDisabled();

    await page.getByTestId("host-view-autostart").click();
    const autostart = page.getByTestId("host-view-body-autostart");
    await expect(autostart.getByText(/Commands are hidden, and the search does not look into them/)).toBeVisible();
    await expect(autostart.getByTestId("autostart-table").locator("tbody tr").first()).toContainText("Hidden");
    await expect(autostart).not.toContainText("[redacted]");

    await page.getByTestId("host-view-containers").click();
    const containers = page.getByTestId("host-view-body-containers");
    await containers.getByTestId("containers-table").locator("tbody tr").first().click();
    await expect(containers.getByText("Hidden", { exact: true })).toBeVisible();

    await page.getByTestId("host-view-logins").click();
    await expect(page.getByText("You cannot see the logins")).toBeVisible();
    await expect(page.getByText(/inventory:history/)).toBeVisible();
});

test("a host without the collectors says what to install", async ({ page }) => {
    await fakeFleet(page, { noCollectors: true });
    await loginAsAdmin(page);
    for (const [view, plugin] of [["ssh", "com.platypus.sys-ssh-audit-linux"], ["logins", "com.platypus.sys-logins-linux"], ["autostart", "com.platypus.sys-autostart-linux"], ["containers", "com.platypus.sys-containers-linux"], ["credential-files", "com.platypus.sys-credential-files-linux"], ["network-security", "com.platypus.sys-net-security-linux"], ["package-audit", "com.platypus.sys-pkg-audit-linux"], ["developer-tools", "com.platypus.sys-devtools-linux"], ["repositories", "com.platypus.sys-git-repos-linux"]]) {
        await page.goto(`${H}/host-web/${view}`);
        await expect(page.getByTestId(`host-view-${view}`)).toContainText("Needs plugin");
        await expect(page.getByTestId(`host-view-body-${view}`)).toContainText(plugin);
    }
    await page.getByRole("link", { name: "Open Plugins" }).click();
    await expect(page).toHaveURL(`${H}/host-web/plugins`);
    await expect(page.getByTestId("host-view-body-plugins")).toContainText("com.platypus.sys-info");
});

test("a host never collected from says so", async ({ page }) => {
    await fakeFleet(page, { empty: true });
    await loginAsAdmin(page);
    await page.goto(`${H}/host-web/ssh`);
    await expect(page.getByText("The SSH setup was not collected yet")).toBeVisible();
    await page.goto(`${H}/host-web/logins`);
    await expect(page.getByText("No logins were collected yet")).toBeVisible();
    await page.goto(`${H}/host-web/autostart`);
    await expect(page.getByText("What starts by itself was not collected yet")).toBeVisible();
    await page.goto(`${H}/host-web/containers`);
    await expect(page.getByText("The containers were not collected yet")).toBeVisible();
    await page.goto(`${H}/host-web/credential-files`);
    await expect(page.getByText("The credential files were not collected yet")).toBeVisible();
    await page.goto(`${H}/host-web/network-security`);
    await expect(page.getByText("The network security was not collected yet")).toBeVisible();
    await page.goto(`${H}/host-web/package-audit`);
    await expect(page.getByText("The updates were not collected yet")).toBeVisible();
    await page.goto(`${H}/host-web/developer-tools`);
    await expect(page.getByText("The developer tools were not collected yet")).toBeVisible();
    await page.goto(`${H}/host-web/repositories`);
    await expect(page.getByText("The Git repositories were not collected yet")).toBeVisible();
});

test("the real agent answers both, whatever this machine has", async ({ page }) => {
    await loginAsAdmin(page);
    await openBaselineHost(page);
    await page.getByTestId("host-view-ssh").click();
    const ssh = page.getByTestId("host-view-body-ssh");
    await ssh.getByRole("button", { name: "Collect now" }).click();
    await expect(page.getByText(/SSH audit done/)).toBeVisible({ timeout: 30_000 });
    await expect(ssh.getByLabel("Collection status")).toContainText("Last collected");
    // sshd may or may not be installed where this runs.
    await expect(ssh.getByText(/No SSH server on this host|Effective settings/).first()).toBeVisible();

    await page.getByTestId("host-view-logins").click();
    const logins = page.getByTestId("host-view-body-logins");
    await logins.getByRole("button", { name: "Collect now" }).click();
    await expect(page.getByText(/Collected \d+ new events/)).toBeVisible({ timeout: 30_000 });
    await expect(logins.getByRole("region", { name: "Coverage" })).toContainText(/complete|since/);
});
