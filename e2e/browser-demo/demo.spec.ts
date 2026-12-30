import { readFile } from "node:fs/promises";
import type { Page } from "@playwright/test";

import { loaded } from "../fixtures/loaded";
import { SITE, command, expect, test } from "./site";

const FULL = "hosts/host-files-01";
const BACKUP = "share-before-migration-2025-03.tar.gz";

/** The backup of the night, at 02:30, ends an alert for a while: a test that counts them has its own time of the day. */
const atNoon = (page: Page) => page.clock.install({ time: new Date().setUTCHours(12, 0, 0, 0) });

test("finds the old backup in the terminal, and the page shows the space at once", async ({ page, demo }) => {
    await atNoon(page);
    await demo.open(`${FULL}/disks`);
    const disk = page.getByRole("row", { name: /\/srv/ });
    await expect(disk).toContainText("99%");
    await page.getByRole("button", { name: "Open terminal", exact: true }).click();
    const screen = page.locator(".xterm-rows");
    await expect(screen).toContainText("root@files-01:~#");
    await command(page, "du -h -d 1 /srv/backup");
    await expect(screen).toContainText("149G /srv/backup/old");
    await command(page, `rm /srv/backup/old/${BACKUP}`);
    await expect(disk).toContainText("69%");
    // The alert about the disk is over, the others stay.
    await expect(page.getByRole("link", { name: /^Alerts/ })).toContainText("5");
});

test("finds it by the page Disk space, and deletes it in the file browser", async ({ page, demo }) => {
    await demo.open(`${FULL}/disk-space`);
    await page.getByRole("button", { name: "Search what uses the space" }).click();
    await expect(page.getByText(`/srv/backup/old/${BACKUP}`).first()).toBeVisible();

    await demo.open(`${FULL}/files`);
    const files = page.getByTestId("host-view-body-files");
    for (const dir of ["srv", "backup", "old"]) await files.getByText(dir, { exact: true }).dblclick();
    await files.getByText(BACKUP).click({ button: "right" });
    await page.getByRole("menuitem", { name: "Delete" }).click();
    await page.getByRole("dialog").or(page.getByRole("alertdialog")).getByRole("button", { name: /Delete/ }).click();
    await expect(files.getByText(BACKUP)).toHaveCount(0);
    await page.getByRole("link", { name: "Disks", exact: true }).click();
    await expect(page.getByRole("row", { name: /\/srv/ })).toContainText("69%");
});

test("shows a file that was uploaded in the terminal", async ({ page, demo }) => {
    await demo.open("hosts/host-web-01/files");
    const files = page.getByTestId("host-view-body-files");
    await files.getByText("home", { exact: true }).dblclick();
    await expect(files.getByText("deploy")).toBeVisible();
    const dropped = await page.evaluateHandle(() => {
        const data = new DataTransfer();
        data.items.add(new File(["from my own disk\n"], "hello.txt", { type: "text/plain" }));
        return data;
    });
    for (const event of ["dragenter", "dragover", "drop"]) await files.getByText("Modified").dispatchEvent(event, { dataTransfer: dropped });
    await expect(files.getByRole("table").getByText("hello.txt")).toBeVisible();
    const upload = page.getByRole("dialog", { name: "Upload files" });
    await expect(upload.getByText("Uploaded to /home")).toBeVisible();
    await upload.getByRole("button", { name: "Close" }).click();
    await page.getByRole("button", { name: "Open terminal", exact: true }).click();
    await expect(page.locator(".xterm-rows")).toContainText("root@web-01:~#");
    await command(page, "cat /home/hello.txt");
    await expect(page.locator(".xterm-rows")).toContainText("from my own disk");
});

test("records a terminal, and plays it", async ({ page, demo }) => {
    await demo.open("hosts/host-web-02/info");
    await page.getByRole("button", { name: "Open terminal", exact: true }).click();
    await expect(page.locator(".xterm-rows")).toContainText("root@web-02:~#");
    await command(page, "hostname && exit");
    await page.getByRole("link", { name: "Activity", exact: true }).click();
    await page.getByRole("link", { name: "Recordings", exact: true }).click();
    const mine = page.getByRole("row", { name: /web-02/ });
    await expect(mine).toContainText("completed");
    await mine.getByRole("button", { name: "Preview" }).click();
    await expect(page.locator(".ap-player, .asciinema-player, .ap-terminal").first()).toBeVisible();
});

test("closes the findings about mail-01 when sshd takes no passwords", async ({ page, demo }) => {
    await demo.open("hosts/host-mail-01/ssh");
    await expect(page.getByText("sshd accepts passwords")).toBeVisible();
    await page.getByRole("button", { name: "Open terminal", exact: true }).click();
    await expect(page.locator(".xterm-rows")).toContainText("root@mail-01:~#");
    await command(page, "sed -i 's/PasswordAuthentication yes/PasswordAuthentication no/' /etc/ssh/sshd_config && systemctl reload sshd");
    await expect(page.getByText("sshd accepts passwords")).toBeHidden();
    await page.getByRole("link", { name: "File integrity", exact: true }).click();
    await expect(page.locator("#main")).toContainText("No change to review");
});

test("stops a container, whose log says so, and the terminal agrees", async ({ page, demo }) => {
    await demo.open("hosts/host-web-02/containers");
    await page.getByRole("button", { name: "Logs of shop", exact: true }).click();
    const log = page.getByRole("dialog");
    await log.getByRole("button", { name: "Stop", exact: true }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Stop" }).click();
    await expect(log.getByRole("log")).toContainText("SIGTERM");
    await log.getByRole("button", { name: "Close" }).click();
    await page.getByRole("button", { name: "Open terminal", exact: true }).click();
    await expect(page.locator(".xterm-rows")).toContainText("root@web-02:~#");
    await command(page, "docker ps -a");
    await expect(page.locator(".xterm-rows")).toContainText("Exited (0) a few seconds ago");
});

test("says that a terminal in a container is not part of it", async ({ page, demo }) => {
    await demo.open("hosts/host-web-02/containers");
    await page.getByRole("button", { name: "Terminal in shop", exact: true }).click();
    await expect(page.getByText("This is not part of the demo.")).toBeVisible();
});

test("runs a script, which shows that web-02 is behind", async ({ page, demo }) => {
    await demo.open("activity/scripts/script-2");
    await page.getByRole("button", { name: "Run now" }).click();
    await page.getByRole("dialog").getByRole("textbox").fill("2");
    await page.getByRole("dialog").getByRole("button", { name: "Run on 2 hosts" }).click();
    await expect(page.getByRole("row", { name: /web-01/ })).toContainText("web:2.14.0");
    await expect(page.getByRole("row", { name: /web-02/ })).toContainText("web:2.13.2");
});

test("installs security updates, which repairs what was known to be wrong", async ({ page, demo }) => {
    await demo.open("hosts");
    for (const host of ["db-02", "win-office"]) await page.getByRole("row", { name: new RegExp(host) }).getByRole("checkbox").click();
    await page.getByRole("button", { name: "Install updates…", exact: true }).click();
    const dialog = page.getByRole("dialog");
    const typed = dialog.getByRole("textbox", { name: /to confirm/ });
    if (await typed.isVisible()) await typed.fill("2");
    await dialog.getByRole("button", { name: /Check/ }).click();
    await expect(page.getByRole("row", { name: /win-office/ })).toContainText("Linux");
    await page.getByRole("button", { name: /Install/ }).click();
    await dialog.getByRole("button", { name: /Install/ }).click();
    // Not "1 succeeded", which the page of the check before it says too.
    await expect(page.locator("#main")).toContainText("packages updated", { timeout: 15_000 });
    // Not a new page, which would start again.
    await page.evaluate(() => (location.hash = "/projects/office/hosts/host-db-02/vulnerabilities"));
    await expect(page.locator("#main")).toContainText("No known vulnerability");
});

test("sees a mistake in the configuration of nginx, in the terminal and in the report", async ({ page, demo }) => {
    await demo.open("hosts/host-web-01/info");
    await page.getByRole("link", { name: /^Web servers/ }).click();
    const servers = page.getByRole("row", { name: /1\.24\.0/ });
    await expect(servers).toContainText("Valid");
    await page.getByRole("button", { name: "Open terminal", exact: true }).click();
    await expect(page.locator(".xterm-rows")).toContainText("root@web-01:~#");
    await command(page, "sed -i 's/listen/lisen/' /etc/nginx/conf.d/shop.conf; nginx -t");
    await expect(page.locator(".xterm-rows")).toContainText('unknown directive "lisen"');
    await page.getByRole("button", { name: "Look again" }).click();
    await expect(servers).toContainText("Invalid");
    await expect(servers).toContainText("/etc/nginx/conf.d/shop.conf:2");
});

for (const [lang, at, name] of [["en", "hosts/host-files-01", "Download PDF"], ["zh", "plant/hosts/host-files-01", "下载 PDF"]] as const) {
    test(`gives the report on files-01 as a PDF (${lang})`, async ({ page, demo }) => {
        await demo.open(`${at}/reports`, lang);
        await page.getByRole("button", { name: lang === "en" ? "Report" : "生成报告", exact: true }).click();
        await page.getByRole("dialog").getByRole("button", { name: lang === "en" ? "Create report" : "生成报告" }).click();
        const saved = page.waitForEvent("download");
        await page.getByRole("button", { name }).first().click();
        const file = await readFile(await (await saved).path());
        expect(file.subarray(0, 5).toString()).toBe("%PDF-");
    });
}

test("offers the plugins that come with the server", async ({ page, demo }) => {
    await demo.open("/marketplace");
    await expect(page.getByText("Web servers", { exact: true })).toBeVisible();
});

test("a rule that is off closes its alerts", async ({ page, demo }) => {
    await atNoon(page);
    await demo.open("alerts/rules");
    const badge = page.getByRole("link", { name: /^Alerts/ }).first();
    await expect(badge).toContainText("6");
    await page.getByRole("row", { name: /Many failed logins/ }).getByRole("switch").click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Turn off" }).click();
    await expect(page.getByRole("row", { name: /Many failed logins/ }).getByRole("switch")).not.toBeChecked();
    await expect(badge).toContainText("5");
});

test("starts again after signing out", async ({ page, demo }) => {
    await demo.open("overview");
    await page.getByText("AD", { exact: true }).click();
    await page.getByText("Log out", { exact: true }).click();
    await page.getByRole("button", { name: "Start again" }).click();
    await expect(page.getByText("Needs attention")).toBeVisible();
});

test("runs in a frame without storage", async ({ page, demo: _ }) => {
    await page.route("https://site.example.com/some/folder/frame", (route) =>
        route.fulfill({ contentType: "text/html", body: `<iframe sandbox="allow-scripts" src="${SITE}" style="width:1300px;height:800px"></iframe>` }),
    );
    await page.goto(`${SITE}frame`);
    const frame = page.frameLocator("iframe");
    await expect(frame.getByRole("heading", { name: "Office" })).toBeVisible();
    await frame.getByRole("link", { name: "Hosts", exact: true }).click();
    await expect(frame.getByText("files-01").last()).toBeVisible();
});

const PAGES = [
    "overview", "hosts", "hosts/map", "hosts/topology", "alerts/list", "alerts/rules", "alerts/channels", "alerts/mutes", "vulnerabilities", "inventory/vulnerabilities", "hosts/host-ci-01/info", "hosts/host-db-02/hardware",
    ...["", "/problems", "/backups", "/compare?host=host-web-01&host=host-web-02", "/file-changes", "/machines"].map((v) => `inventory${v}`),
    ...["sessions", "events", "logs", "recordings", "tasks", "scripts", "scripts/new", "scripts/ready", "scripts/script-1", "scripts/script-2/edit", "transfers"].map((v) => `activity/${v}`), "security", "security/inspections", "hosts/archived",
    ...["approvals", "install", "tokens"].map((v) => `hosts/enrollment/${v}`), ...["general", "members", "collection", "port-forwarding", "remote-desktop", "displays", "ssh-tools"].map((v) => `settings/${v}`),
    ...["account/tokens", "account/tokens/new", "account/ai-agents", "account/ai-agents/connect", "marketplace", "help", "help/terminal", "help/api", ...["users", "access-control", "access-control/new-role", "access-control/roles/operator", "settings", "channels", "plugin-publishers", "server"].map((v) => `admin/${v}`)].map((v) => `/${v}`),
    ...["info", "timeline", "usage", "files", "processes", "services", "disks", "disk-space", "mounts", "containers", "network", "logs", "security", "ssh", "logins", "credential-files", "network-security", "file-integrity", "autostart", "history", "config", "packages", "package-audit", "vulnerabilities", "tasks", "users", "backups", "hardware", "developer-tools", "repositories", "environment", "neighbours", "reports", "port-forwarding", "desktop", "ssh-tools"].map((v) => `hosts/host-web-01/${v}`),
    ...["info", "timeline", "usage", "reports", "files", "processes", "services", "packages", "package-audit", "tasks", "users", "disks", "environment", "security", "network", "port-forwarding", "ssh-tools", "firewall", "logs", "history", "plugins"].map((v) => `hosts/host-win-office/${v}`),
    ...["info", "timeline", "usage", "reports", "files", "processes", "services", "packages", "users", "disks", "mounts", "environment", "security", "network", "port-forwarding", "ssh-tools", "firewall", "config", "logs", "history", "plugins"].map((v) => `hosts/host-mac-design/${v}`),
];
for (const at of PAGES) {
    test(`has data for ${at}`, async ({ page, demo }) => {
        await demo.open(at);
        await expect(page.getByTestId("demo-bar")).toBeVisible();
        await loaded(page);
        await expect(page.locator("#main")).not.toContainText("Loading");
        await expect(page.getByText("not part of the demo")).toHaveCount(0);
    });
}

test("runs one command on the hosts that are chosen", async ({ page, demo }) => {
    await demo.open("hosts");
    for (const host of ["web-01", "web-02", "ci-01"]) await page.getByRole("row", { name: new RegExp(host) }).getByRole("checkbox").click();
    await page.getByRole("button", { name: "Run command…", exact: true }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("textbox").first().fill("curl -s http://127.0.0.1:3000/version");
    await dialog.getByRole("textbox", { name: "Type 3 to confirm" }).fill("3");
    await dialog.getByRole("button", { name: "Run on 3 hosts" }).click();
    await expect(page.getByRole("row", { name: /web-01/ })).toContainText("2.14.0");
    await expect(page.getByRole("row", { name: /web-02/ })).toContainText("2.13.2");
    await expect(page.getByRole("row", { name: /ci-01/ })).toContainText("Offline");
});

test("hears from the hosts without being asked", async ({ page, demo }) => {
    await demo.open("hosts");
    await expect(page.getByRole("row", { name: /pi-store/ })).toBeVisible();
    // All of them: one host can have the same numbers again.
    const hosts = page.getByRole("table");
    const before = await hosts.innerText();
    await expect(hosts).not.toHaveText(before, { useInnerText: true, timeout: 45_000 });
});

test("updates the plugins of the newest host, and shows its log", async ({ page, demo }) => {
    await demo.open("hosts/host-pi-store/info");
    const bar = page.getByTestId("prepare-bar");
    await expect(bar.getByRole("heading", { name: "Updating the host's plugins" })).toBeVisible();
    await bar.getByRole("button", { name: "View log" }).click();
    await expect(page.getByTestId("terminal-dock").getByRole("log").getByText("Installed").first()).toBeVisible();
});

test("has a report that ben made", async ({ page, demo }) => {
    await demo.open("hosts/host-web-01/reports");
    await expect(page.locator("#main")).toContainText("ben");
});

test("makes a report on a host, and shows it", async ({ page, demo }) => {
    await demo.open(`${FULL}/info`);
    await page.getByRole("button", { name: "Report", exact: true }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Create report" }).click();
    const report = page.locator("#main").frameLocator("iframe");
    await expect(report.getByRole("heading", { name: "files-01" })).toBeVisible();
    await expect(report.getByRole("heading", { name: "Autostart" })).toBeVisible();
});
