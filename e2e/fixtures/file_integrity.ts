import type { Page } from "@playwright/test";

// The watched files (#466) of the fake host host-web, and of the project.

const HOUR = 3600;
const DAY = 24 * HOUR;
const now = () => Math.floor(Date.now() / 1000);

type State = Record<string, unknown>;
interface Version {
    id: string;
    path: string;
    severity: string;
    change: string;
    review: string;
    state: State;
    [more: string]: unknown;
}

const hash = (c: string) => c.repeat(64);
const file = (c: string, size: number, over: State = {}): State => ({
    type: "file", sha256: hash(c), size, mode: 0o644, uid: 0, gid: 0, mtime_unix: now() - 3 * HOUR, ...over,
});
const gone = { type: "missing" };

const version = (id: string, path: string, severity: string, change: string, state: State, accepted: State | undefined, over: object = {}): Version => ({
    id, host_id: "host-web", path, severity, change, state, accepted, review: "open", seen_at_unix: now() - 2 * HOUR, after_at_unix: now() - 3 * HOUR, ...over,
});

const PASSWD = "/etc/passwd";
const versions = (): Version[] => [
    version("v-sudo", "/etc/sudoers.d/90-deploy", "high", "changed", file("b", 61, { mode: 0o440 }), file("a", 36, { mode: 0o440 })),
    version("v-passwd", PASSWD, "high", "changed", file("d", 1912), file("c", 1866)),
    version("v-shadow", "/etc/shadow", "medium", "changed", file("", 1104, { sha256: undefined, mode: 0o640, gid: 42, private: "path" }), file("", 1022, { sha256: undefined, mode: 0o640, gid: 42, private: "path" })),
    version("v-cron", "/etc/cron.d/backup", "medium", "added", file("e", 88), gone),
    version("v-old", PASSWD, "high", "changed", file("c", 1866), file("9", 1820), {
        review: "accepted", reviewed_by: "ada", reviewed_at_unix: now() - 8 * DAY, note: "New account for ada, OPS-311", seen_at_unix: now() - 9 * DAY, after_at_unix: now() - 9 * DAY - HOUR,
    }),
    version("v-sshd", "/etc/ssh/sshd_config", "high", "changed", file("7", 3270), file("6", 3254), {
        review: "package", package: "openssh-server", reviewed_at_unix: now() - 12 * DAY, seen_at_unix: now() - 12 * DAY, after_at_unix: now() - 12 * DAY - HOUR,
    }),
    version("v-first", PASSWD, "high", "", file("9", 1820), undefined, { review: "baseline", seen_at_unix: now() - 30 * DAY, after_at_unix: undefined }),
];

const line = (op: string, text: string, old?: number, now?: number) => ({ op, text, old, new: now });
const DIFFS: Record<string, object[]> = {
    "v-sudo": [
        line(" ", "# Managed by hand", 1, 1),
        line("-", "deploy ALL=(root) /usr/bin/systemctl", 2),
        line("+", "deploy ALL=(ALL) NOPASSWD: ALL", undefined, 2),
    ],
    "v-passwd": [
        line("@", ""),
        line(" ", "ada:x:1000:1000:Ada,,,:/home/ada:/bin/bash", 34, 34),
        line(" ", "deploy:x:1001:1001::/home/deploy:/bin/bash", 35, 35),
        line("+", "support:x:0:0::/home/support:/bin/bash", undefined, 36),
    ],
    "v-cron": [line("+", "15 2 * * * root /usr/local/bin/backup.sh", undefined, 1)],
};

/** A viewer gets no hash. */
const seenBy = (role: string, v: Version) =>
    role === "viewer" ? { ...v, state: { ...v.state, sha256: undefined }, accepted: v.accepted && { ...(v.accepted as State), sha256: undefined } } : v;

/** What the server answers on /file-integrity… of a host. accepted are the
 *  versions accepted so far; it is changed by accepting. */
export function fileIntegrity(rest: string, params: URLSearchParams, role: string, nothing: boolean, accepted: Set<string>, body: { ids?: string[] } | null): object | undefined {
    const all = versions().map((v) => (accepted.has(v.id) ? { ...v, review: "accepted", reviewed_by: "admin", reviewed_at_unix: now() } : v));
    const head = {
        host_id: "host-web", collected: !nothing, collected_at_unix: now() - 40 * 60, incomplete: false, files: 162,
        open: { critical: 0, high: 2, medium: 2, low: 0, info: 0 }, not_reviewed: 11, baseline_at_unix: now() - 30 * DAY,
        unread: [{ path: "/etc/polkit-1/rules.d", reason: "permission denied" }], warnings: [], policy_mode: "full",
    };
    const change = rest.match(/\/changes\/([^/]+)\/diff$/)?.[1];
    if (change) return DIFFS[change] ? { id: change, lines: DIFFS[change] } : { id: change, reason: "not_kept", lines: [] };
    switch (rest) {
        case "/file-integrity":
        case "/file-integrity/refresh":
            return head;
        case "/file-integrity/accept":
            body?.ids?.forEach((id) => accepted.add(id));
            return { accepted: body?.ids?.length ?? 0 };
        case "/file-integrity/changes": {
            const [path, review] = [params.get("path"), params.get("review")];
            const list = all.filter((v) => (path ? v.path === path : v.change) && (!review || v.review === review));
            return { changes: list.map((v) => seenBy(role, v)) };
        }
        case "/file-integrity/files": {
            const last = [...new Map([...all].reverse().map((v) => [v.path, v] as const)).values()].sort((a, b) => a.path.localeCompare(b.path));
            return { files: last.filter((v) => v.path.includes(params.get("q") ?? "")).map((v) => seenBy(role, v)) };
        }
    }
    return undefined;
}

const DEFAULTS = [
    ["/etc/ld.so.preload", "critical"], ["/etc/passwd", "high"], ["/etc/group", "high"], ["/etc/sudoers", "high"], ["/etc/sudoers.d", "high"],
    ["/etc/pam.d", "high"], ["/etc/ssh/sshd_config", "high"], ["/etc/shadow", "medium"], ["/etc/crontab", "medium"], ["/etc/systemd/system", "medium"],
].map(([path, severity]) => ({ path, severity }));

/** fakeFileChanges answers for the project: the changes on all hosts and the
 *  list of watched files. calls gets what was sent. */
export async function fakeFileChanges(page: Page) {
    const calls: string[] = [];
    const host = (id: string, hostname: string) => ({ host_id: id, hostname });
    let groups = [
        { path: "/etc/ssh/sshd_config.d/50-base.conf", state_hash: "s1", severity: "high", state: file("4", 214), hosts_total: 38, hosts: [host("host-web", "web-fra-01"), host("host-cache", "cache-fra-01")], first_seen_unix: now() - 5 * HOUR, last_seen_unix: now() - HOUR },
        { path: "/etc/sudoers.d/90-deploy", state_hash: "s2", severity: "high", state: file("b", 61, { mode: 0o440 }), hosts_total: 1, hosts: [host("host-web", "web-fra-01")], first_seen_unix: now() - 2 * HOUR, last_seen_unix: now() - 2 * HOUR },
        { path: "/etc/cron.daily/logrotate", state_hash: "s3", severity: "medium", state: gone, hosts_total: 1, hosts: [host("host-cache", "cache-fra-01")], first_seen_unix: now() - DAY, last_seen_unix: now() - DAY },
    ];
    let watch = { entries: [{ path: "/srv/shop/config/*.yml", severity: "high" }], disabled: [] as string[], defaults: DEFAULTS, max_entries: 50, updated_at_unix: 1 };
    await page.route(/\/api\/v1\/projects\/[^/]+\/inventory\/file-(changes|watch)(\/accept)?(\?|$)/, (route) => {
        const [request, url] = [route.request(), new URL(route.request().url())];
        if (request.method() !== "GET") calls.push(`${request.method()} ${url.pathname.replace(/.*\/projects\/[^/]+/, "")} ${request.postData()}`);
        const body = request.postDataJSON();
        if (url.pathname.endsWith("/accept")) {
            const taken = groups.find((g) => g.state_hash === body.state_hash)!;
            groups = groups.filter((g) => g !== taken);
            return route.fulfill({ json: { accepted: taken.hosts_total } });
        }
        if (url.pathname.endsWith("/file-watch")) {
            if (request.method() === "PUT") watch = { ...watch, ...body, updated_at_unix: watch.updated_at_unix + 1 };
            return route.fulfill({ json: watch });
        }
        const found = groups.filter((g) => g.path.includes(url.searchParams.get("q") ?? ""));
        return route.fulfill({ json: { groups: found, total: found.length } });
    });
    return calls;
}
