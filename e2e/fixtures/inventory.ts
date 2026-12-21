import type { Locator, Page, Route } from "@playwright/test";

import { loginAsAdmin, openBaselineHost } from "./auth";
import { test as base, expect } from "./test";

// Shared fixture for the host Environment and History tabs (#479).
//
// The tabs run against the real backend, agent and login, but their
// inventory routes are answered here from a fixed data set. The real
// baseline agent collects this machine's own process environments and
// shell history on connect: that is neither deterministic nor fit for
// the screenshots in docs/, and the harness has no second host to show
// the empty state with. The fake keeps state, so a "Collect now"
// changes what the next read returns, as the server does.

export type InventoryTab = "environment" | "history";

// HostView keeps every plugin tab mounted, so a spec scopes its
// locators to the open tab's body.
const TAB_PLUGIN: Record<InventoryTab, string> = {
    environment: "com.platypus.sys-env-linux",
    history: "com.platypus.sys-command-history-linux",
};

export interface InventorySeed {
    environment?: "populated" | "empty";
    history?: "populated" | "empty";
}

// History timestamps are fixed and specs pin the time zone to UTC, so
// the rendered times never move. Collection times are relative to now
// because the tabs render them relative ("5 minutes ago").
const T = (iso: string) => Math.floor(Date.parse(iso) / 1000);
const nowUnix = () => Math.floor(Date.now() / 1000);

// The fields of a process the Environment tab renders.
interface EnvProcess {
    pid: number;
    ppid: number;
    uid: number;
    gid: number;
    user: string;
    name: string;
    cmdline: string[];
    executable: string;
    cwd: string;
    started_at_unix: number;
    environment: Record<string, string>;
}

function snapshot(collectedAt: number, extraProcess = false) {
    const processes: EnvProcess[] = [
        {
            pid: 1,
            ppid: 0,
            uid: 0,
            gid: 0,
            user: "root",
            name: "systemd",
            cmdline: ["/sbin/init"],
            executable: "/usr/lib/systemd/systemd",
            cwd: "/",
            started_at_unix: T("2026-03-01T08:00:00Z"),
            environment: { HOME: "/", LANG: "C.UTF-8", PATH: "/usr/sbin:/usr/bin:/sbin:/bin" },
        },
        {
            pid: 812,
            ppid: 1,
            uid: 0,
            gid: 0,
            user: "root",
            name: "sshd",
            cmdline: ["sshd: /usr/sbin/sshd -D [listener] 0 of 10-100 startups"],
            executable: "/usr/sbin/sshd",
            cwd: "/",
            started_at_unix: T("2026-03-01T08:00:04Z"),
            environment: { LANG: "C.UTF-8", SSHD_OPTS: "", PATH: "/usr/sbin:/usr/bin" },
        },
        {
            pid: 1432,
            ppid: 1,
            uid: 33,
            gid: 33,
            user: "www-data",
            name: "nginx",
            cmdline: ["nginx: worker process"],
            executable: "/usr/sbin/nginx",
            cwd: "/var/www",
            started_at_unix: T("2026-03-01T08:00:06Z"),
            environment: { NGINX_ENV: "production", PATH: "/usr/sbin:/usr/bin" },
        },
        {
            pid: 2087,
            ppid: 1,
            uid: 1000,
            gid: 1000,
            user: "deploy",
            name: "gunicorn",
            cmdline: ["/srv/shop/venv/bin/python3", "-m", "gunicorn", "shop.wsgi", "--workers", "4"],
            executable: "/usr/bin/python3.12",
            cwd: "/srv/shop",
            started_at_unix: T("2026-03-01T08:01:10Z"),
            environment: {
                APP_ENV: "production",
                DATABASE_URL: "postgres://shop@db.internal:5432/shop",
                HOME: "/home/deploy",
                PATH: "/srv/shop/venv/bin:/usr/bin",
                SENTRY_RELEASE: "shop@4.2.1",
            },
        },
        {
            pid: 2390,
            ppid: 1,
            uid: 116,
            gid: 122,
            user: "postgres",
            name: "postgres",
            cmdline: ["/usr/lib/postgresql/16/bin/postgres", "-D", "/var/lib/postgresql/16/main"],
            executable: "/usr/lib/postgresql/16/bin/postgres",
            cwd: "/var/lib/postgresql/16/main",
            started_at_unix: T("2026-03-01T08:00:09Z"),
            environment: { PGDATA: "/var/lib/postgresql/16/main", LANG: "en_US.UTF-8" },
        },
    ];
    if (extraProcess) {
        processes.push({
            pid: 4242,
            ppid: 1,
            uid: 1000,
            gid: 1000,
            user: "deploy",
            name: "backup",
            cmdline: ["/usr/local/bin/backup", "--target", "s3://shop-backups"],
            executable: "/usr/local/bin/backup",
            cwd: "/home/deploy",
            started_at_unix: T("2026-03-02T02:00:00Z"),
            environment: { BACKUP_BUCKET: "shop-backups", HOME: "/home/deploy" },
        });
    }
    const files = [
        {
            path: "/etc/environment",
            kind: "system",
            variables: { PATH: "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin" },
        },
        {
            path: "/home/deploy/.profile",
            kind: "user",
            user: "deploy",
            variables: { APP_ENV: "production", EDITOR: "vim", PATH: "$HOME/bin:$PATH" },
        },
        {
            path: "/etc/profile.d/proxy.sh",
            kind: "system",
            variables: { HTTPS_PROXY: "http://proxy.internal:3128", NO_PROXY: "localhost,.internal" },
        },
    ];
    const names = new Set<string>();
    for (const p of processes) Object.keys(p.environment).forEach((k) => names.add(k));
    for (const f of files) Object.keys(f.variables).forEach((k) => names.add(k));
    return {
        collected_at_unix: collectedAt,
        hostname: "shop-web-01",
        agent_pid: 731,
        processes,
        files,
        truncated: false,
        process_count: processes.length,
        file_count: files.length,
        variable_count: names.size,
    };
}

interface HistoryRow {
    username: string;
    shell: string;
    source_path: string;
    occurred_at_unix: number;
    command: string;
}

const HISTORY: HistoryRow[] = [
    { username: "deploy", shell: "bash", source_path: "/home/deploy/.bash_history", occurred_at_unix: T("2026-03-02T09:14:05Z"), command: "git -C /srv/shop pull --ff-only" },
    { username: "deploy", shell: "bash", source_path: "/home/deploy/.bash_history", occurred_at_unix: T("2026-03-02T09:15:31Z"), command: "sudo systemctl restart shop" },
    { username: "deploy", shell: "bash", source_path: "/home/deploy/.bash_history", occurred_at_unix: T("2026-03-02T09:16:02Z"), command: "journalctl -u shop --since '10 min ago'" },
    { username: "root", shell: "zsh", source_path: "/root/.zsh_history", occurred_at_unix: T("2026-03-02T11:02:47Z"), command: "apt-get install -y postgresql-16" },
    { username: "root", shell: "zsh", source_path: "/root/.zsh_history", occurred_at_unix: T("2026-03-02T11:05:12Z"), command: "ufw allow 443/tcp" },
    { username: "root", shell: "zsh", source_path: "/root/.zsh_history", occurred_at_unix: T("2026-03-02T11:06:40Z"), command: "tail -n 50 /var/log/nginx/error.log" },
];

// Entries a "Collect now" on the History tab records.
const COLLECTED_HISTORY: HistoryRow[] = [
    { username: "deploy", shell: "bash", source_path: "/home/deploy/.bash_history", occurred_at_unix: T("2026-03-03T07:30:00Z"), command: "df -h /srv" },
    { username: "deploy", shell: "bash", source_path: "/home/deploy/.bash_history", occurred_at_unix: T("2026-03-03T07:30:20Z"), command: "du -sh /srv/shop/media" },
];

const INVENTORY_ROUTE =
    /\/api\/v1\/projects\/([^/]+)\/hosts\/([^/]+)\/(env|env\/refresh|command-history|command-history\/refresh|inventory\/status)(?:\?|$)/;

// FakeInventory answers the five host inventory routes for one page.
class FakeInventory {
    private env: ReturnType<typeof snapshot> | null;
    private history: HistoryRow[];

    constructor(seed: InventorySeed) {
        this.env = seed.environment === "empty" ? null : snapshot(nowUnix() - 5 * 60);
        this.history = seed.history === "empty" ? [] : [...HISTORY];
    }

    async handle(route: Route): Promise<void> {
        const url = new URL(route.request().url());
        const [, projectID, hostID, kind] = url.pathname.match(INVENTORY_ROUTE) ?? [];
        const ids = { project_id: projectID, host_id: hostID };
        switch (kind) {
            case "env/refresh":
                this.env = snapshot(nowUnix(), true);
                return this.reply(route, this.envBody(ids));
            case "env":
                return this.reply(route, this.envBody(ids));
            case "command-history/refresh": {
                const fresh = COLLECTED_HISTORY.filter((e) => !this.history.includes(e));
                this.history.push(...fresh);
                return this.reply(route, { recorded: fresh.length });
            }
            case "command-history":
                return this.reply(route, this.historyBody(ids, url.searchParams));
            default:
                return this.reply(route, this.statusBody(hostID));
        }
    }

    private reply(route: Route, body: unknown): Promise<void> {
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(body) });
    }

    private envBody(ids: { project_id: string; host_id: string }) {
        return {
            ...ids,
            collected_at_unix: this.env?.collected_at_unix,
            snapshot: this.env,
            redaction: "none",
            masked_values: 0,
            policy_mode: "full",
        };
    }

    private historyBody(ids: { project_id: string; host_id: string }, params: URLSearchParams) {
        const q = (params.get("q") ?? "").trim().toLowerCase();
        const limit = Number(params.get("limit") ?? 200);
        const matching = this.history
            .map((e, i) => ({
                ...e,
                ...ids,
                id: `hist-${i}`,
                entry_index: i,
                first_seen_at_unix: e.occurred_at_unix,
                last_seen_at_unix: e.occurred_at_unix,
            }))
            .filter((e) => !q || [e.command, e.source_path, e.username].some((s) => s.toLowerCase().includes(q)))
            .sort((a, b) => b.occurred_at_unix - a.occurred_at_unix);
        return {
            entries: matching.slice(0, limit),
            total: matching.length,
            limit,
            offset: 0,
            redaction: "none",
            masked_values: 0,
        };
    }

    private statusBody(hostID: string) {
        const now = nowUnix();
        const kind = (name: string, collected: boolean) => ({
            kind: name,
            auto_collect: true,
            last_attempt_unix: collected ? now - 5 * 60 : 0,
            last_success_unix: collected ? now - 5 * 60 : 0,
            last_trigger: collected ? "connect" : undefined,
            consecutive_failures: 0,
            next_run_unix: now + 23 * 3600,
        });
        return {
            host_id: hostID,
            online: true,
            schedule_interval_seconds: 24 * 3600,
            policy_mode: "full",
            kinds: [kind("environment", this.env !== null), kind("command_history", this.history.length > 0)],
        };
    }
}

export class InventoryHost {
    constructor(private readonly page: Page) {}

    // open logs in, answers the inventory routes from `seed`, lands on
    // the baseline host's `tab` and returns the tab's body.
    async open(tab: InventoryTab, seed: InventorySeed = {}): Promise<Locator> {
        const fake = new FakeInventory(seed);
        await this.page.route(INVENTORY_ROUTE, (route) => fake.handle(route));
        await loginAsAdmin(this.page);
        await openBaselineHost(this.page);
        await this.page.getByTestId(`host-activity-${tab}`).click();
        await expect(this.page).toHaveURL(new RegExp(`/hosts/[^/]+/${tab}$`));
        // HostView opens a shell for a live host on the first visit;
        // close it so the tab has the page to itself.
        const drawer = this.page.getByTestId("terminal-drawer");
        await drawer.getByRole("button", { name: "Close shell" }).click();
        await expect(drawer).toHaveCount(0);
        const body = this.page.getByTestId(`host-tab-body-${TAB_PLUGIN[tab]}`);
        await expect(body).toBeVisible();
        return body;
    }
}

// Screenshots in docs/ share one viewport at 2x, and times render in
// UTC en-US wherever the suite runs.
export const test = base.extend<{ inventory: InventoryHost }>({
    viewport: { width: 1280, height: 800 },
    deviceScaleFactor: 2,
    timezoneId: "UTC",
    locale: "en-US",
    inventory: async ({ page }, use) => {
        await use(new InventoryHost(page));
    },
});

export { expect };
