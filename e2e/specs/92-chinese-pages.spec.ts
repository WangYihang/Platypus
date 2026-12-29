import { readFileSync, readdirSync } from "node:fs";
import * as path from "node:path";

import type { Page } from "@playwright/test";

import { fakeAlerts } from "../fixtures/alerts";
import { loginAsAdmin } from "../fixtures/auth";
import { barriers } from "../fixtures/axe";
import { BASELINE_HOST_ID, FRONTEND_DIR } from "../fixtures/env";
import { fakeFleet } from "../fixtures/fleet";
import { fakeInspections } from "../fixtures/inspections";
import { expect, test } from "../fixtures/inventory";
import { loaded } from "../fixtures/loaded";
import { busyProject, fakeOverview, fakeTopology } from "../fixtures/overview";
import { fakeTasks } from "../fixtures/tasks";
import { fakeTransfers } from "../fixtures/transfers";

// Every page in Chinese, with no English but names, what the server and
// plugins send as sentences, and the words below; nothing wider than a
// phone; and nothing that axe finds in the way of a screen reader or a keyboard. A text that is missing shows as its key, which is English too.

const I18N = path.join(FRONTEND_DIR, "src", "i18n");
const read = (file: string): unknown => JSON.parse(readFileSync(path.join(I18N, file), "utf8"));

// Words that are the same in Chinese texts: commands, files, formats, keys of
// the keyboard, terms without a common translation, and in the last line data
// of the fixtures. Abbreviations in capitals and the names of permissions are
// always allowed.
const TERMS = `
    agent shell swap socket rootless capabilities masked rebase asciinema wasm mDNS systemd init udev
    sudo sudoers su cron anacron at sysctl sshd permitrootlogin authorized_keys fstab inittab nftables iptables journal legacy publickey
    pacman apk apt pip Snap Flatpak containerd crictl docker ping mtr rc ntfy smartctl inode nginx Nginx Caddy xx Apache HAProxy MySQL MariaDB ci
    srv usr bin local opt www var etc env ssl pki letsencrypt kubernetes
    Node js Shell Goroutine MiB GiB IPv Ctrl Cmd Alt alt Backspace
    host port vnc rdp db internal cli stable beta dev pending auto_approve true enabled http pat Authorization mcp
    KiB MiB GiB TiB Web Model Context Protocol Copilot Grok Build Anthropic React Flow attribution Ubuntu debian Debian Alpine git
    default staging operator viewer vm node home data platypus keys password permission denied Example Internal Rocky clean oncall runner plt backup postgres
    Asia Shanghai osv vulnerabilities storage googleapis com security metadata canonical raid sql gz
    api ipify org ident me stun example
    ssh scp rsync file folder Remote
    external addr Cloudflare trycloudflare passkey Passkey
`;

const oneLine = (text: string) => text.replace(/\s+/g, " ").trim();

/** The strings of an answer. */
function strings(value: unknown, into: Set<string>) {
    if (typeof value === "string") into.add(oneLine(value));
    else if (value && typeof value === "object") for (const v of Object.values(value)) strings(v, into);
}

/** The last parts of the keys of all texts: among them the codes of the
 *  server that the UI has words for. Those with a dot are the actions, which
 *  the events page shows as they are. */
function lastParts(texts: object, into: Set<string>) {
    for (const [key, text] of Object.entries(texts)) {
        if (typeof text !== "string") lastParts(text as object, into);
        else if (!key.includes(".")) into.add(key.replace(/_other$/, ""));
    }
}

const allowed = new Set([...(read("names.json") as string[]).flatMap((n) => n.split(" ")), ...TERMS.trim().split(/\s+/)]);
const translated = new Set<string>();
for (const file of readdirSync(path.join(I18N, "locales", "zh-CN"))) lastParts(read(`locales/zh-CN/${file}`) as object, translated);
// The table of events shows and searches the names of actions; the timeline of a host has words for them.
const actions = new Set(Object.keys((read("locales/zh-CN/activities.json") as { kind: object }).kind));

/** All that can be read or heard on the page, but for code. */
const texts = (page: Page) =>
    page.evaluate(() => {
        const found = new Set<string>();
        const code = "code, pre, kbd, samp, .font-mono, .xterm, .cm-editor, .tsqd-parent-container, script, style";
        for (const el of document.body.querySelectorAll("*")) {
            if (el.closest(code) || !el.checkVisibility()) continue;
            for (const name of ["aria-label", "title", "placeholder", "alt"]) found.add(el.getAttribute(name) ?? "");
            for (const node of el.childNodes) if (node.nodeType === Node.TEXT_NODE) found.add(node.textContent ?? "");
        }
        return [...found].map((s) => s.trim()).filter(Boolean);
    });

/** A piece of data where it is not a part of a longer word or path. */
const whole = (d: string) => new RegExp(`(?<!\\w)${d.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}(?![\\w/])`, "g");

/** The words of a text that are neither Chinese, allowed nor data. */
function english(text: string, data: string[]): string[] {
    let rest = oneLine(text);
    for (const d of data) if (rest.includes(d)) rest = rest.replace(whole(d), " ");
    // Permissions, keys, paths and ports.
    rest = rest.replace(/\b[a-z]+:[a-z-]+\b|SHA256:\S+|(\/[\w.-]+){2,}|\b\d+\/(tcp|udp)\b/g, " ");
    return (rest.match(/[A-Za-z][\w'’]*[A-Za-z]/g) ?? []).filter((word) => !allowed.has(word) && !/^[A-Z\d_]+$/.test(word));
}

// Reading every page takes minutes, so the workers share them.
test.describe.configure({ mode: "parallel" });

const P = "/projects/default";
const HOST = `${P}/hosts/host-web`;

class Walk {
    private readonly data = new Set<string>();
    private readonly wrong: string[] = [];
    /** Answers that the page may show before their data is here. */
    private readonly answers: Promise<void>[] = [];
    /** On a live host a process may have the name of a code. */
    live = false;

    constructor(private readonly page: Page) {
        page.on("response", (r) => {
            if (!r.url().includes("/api/v1/")) return;
            this.answers.push(r.json().then((body) => strings(body, this.data), () => undefined));
        });
    }

    async read(address: string) {
        await this.page.goto(address);
        await loaded(this.page);
        await this.check(address);
    }

    async check(where: string) {
        // First the texts: what comes after them is then only data too many.
        const shown = await texts(this.page);
        await Promise.all(this.answers.splice(0));
        const named = (d: string) => where.startsWith(`${P}/activity/events`) && actions.has(d);
        const data = [...this.data].filter((d) => d.length > 1 && (this.live || !translated.has(d) || named(d))).sort((a, b) => b.length - a.length);
        for (const text of shown) {
            const words = english(text, data);
            if (words.length > 0) this.wrong.push(`${where}: ${words.join(" ")}   in "${text.slice(0, 120)}"`);
        }
        this.wrong.push(...(await barriers(this.page)).map((b) => `${where}: ${b}`));
        await this.page.setViewportSize({ width: 390, height: 844 });
        const width = await this.page.evaluate(() => document.documentElement.scrollWidth);
        if (width > 390) this.wrong.push(`${where}: ${width} px wide on a phone`);
        await this.page.setViewportSize({ width: 1440, height: 900 });
    }

    /** The addresses in the navigations of the page. */
    links = () => this.page.locator("nav a[href]").evaluateAll((all) => [...new Set(all.map((a) => a.getAttribute("href")!))]);

    done = () => expect(this.wrong).toEqual([]);
}

async function start(page: Page): Promise<Walk> {
    await page.setViewportSize({ width: 1440, height: 900 });
    await fakeFleet(page, { more: 3 });
    await loginAsAdmin(page);
    await page.evaluate(() => localStorage.setItem("platypus.lang", "zh-CN"));
    return new Walk(page);
}

// The tabs of a project, in groups that take about as long. A page that
// belongs to none of them fails every group.
const TABS = [["overview", "hosts"], ["alerts", "activity"], ["security", "inventory", "settings"]];
const START: Record<string, string[]> = { hosts: ["hosts/topology", "hosts/map"], activity: ["activity/tasks/task-command"] };

for (const tabs of TABS) {
    test(`the pages of a project: ${tabs.join(", ")}`, async ({ page }) => {
        test.setTimeout(120_000);
        const walk = await start(page);
        await fakeOverview(page, busyProject());
        await fakeTopology(page);
        await fakeAlerts(page);
        await fakeTasks(page);
        await fakeTransfers(page);
        await fakeInspections(page);
        // The real answer has the processes of this machine.
        await page.route(/\/inventory\/env\/search/, (route) =>
            route.fulfill({ json: { items: [], hosts_scanned: 4, redaction: "none" } }),
        );

        const tabOf = (link: string) => link.slice(P.length + 1).split(/[/?]/)[0];
        const pages = new Set(tabs.flatMap((tab) => [tab, ...(START[tab] ?? [])]).map((at) => `${P}/${at}`));
        const others = new Set<string>();
        // A set also visits what is added on the way: the sub-tabs of each tab.
        for (const address of pages) {
            await walk.read(address);
            for (const link of await walk.links()) {
                if (!link.startsWith(`${P}/`) || /\/hosts\/host-/.test(link)) continue;
                (tabs.includes(tabOf(link)) ? pages : others).add(link);
            }
        }
        expect(pages.size).toBeGreaterThan(5);
        expect([...others].filter((link) => !TABS.flat().includes(tabOf(link)))).toEqual([]);
        walk.done();
    });
}

// The views that the faked fleet has no answers for. They are read on the
// agent of this run.
const LIVE = ["reports", "files", "processes", "security", "config", "plugins"];

const PARTS = 3;
for (let part = 0; part < PARTS; part++) {
    test(`the views of a host, part ${part + 1} of ${PARTS}`, async ({ page, inventory }) => {
        test.setTimeout(120_000);
        const walk = await start(page);
        await inventory.fake();

        await walk.read(`${HOST}/info`);
        const views = (await walk.links()).filter((link) => link.startsWith(`${HOST}/`) && link !== `${HOST}/info`);
        expect(views.length).toBeGreaterThan(20);
        const faked = views.filter((view) => !LIVE.some((v) => view === `${HOST}/${v}`));
        for (const [i, view] of faked.entries()) if (i % PARTS === part) await walk.read(view);
        walk.done();
    });
}

test("the views of a live host", async ({ page }) => {
    const walk = await start(page);
    walk.live = true;
    await page.unrouteAll({ behavior: "wait" });
    // Nobody has run one, which the browser logs as an error.
    await page.route(/\/config-audit$/, (route) => route.fulfill({ json: null }));
    for (const view of LIVE) await walk.read(`${P}/hosts/${BASELINE_HOST_ID}/${view}`);
    walk.done();
});

test("the pages of the server and of the user", async ({ page }) => {
    test.setTimeout(120_000);
    const walk = await start(page);
    for (const address of [
        "/projects",
        "/servers",
        "/admin/users",
        "/admin/access-control",
        "/admin/access-control/new-role",
        "/admin/access-control/roles/operator",
        "/admin/settings",
        "/admin/channels",
        "/admin/activity",
        "/admin/plugin-publishers",
        "/admin/server",
        "/account",
        "/account/sign-in",
        "/account/tokens",
        "/account/tokens/new",
        "/account/ai-agents",
        "/account/ai-agents/connect",
        "/preferences",
        "/marketplace",
    ]) {
        await walk.read(address);
    }
    await page.keyboard.press("Control+k");
    await expect(page.getByRole("dialog")).toBeVisible();
    await walk.check("the command palette");
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await page.keyboard.press("?");
    // While it fades in, its colours are weaker.
    await page.getByRole("dialog").evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)));
    await walk.check("the keyboard shortcuts");
    await page.keyboard.press("Escape");
    await page.evaluate(() => localStorage.removeItem("platypus.sessions"));
    await walk.read("/login");
    await walk.read("/onboarding");
    walk.done();
});
