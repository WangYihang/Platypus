import type { Page, Route } from "@playwright/test";

// Bulk tasks answered in the browser: one of each kind, with hosts in every
// state. All agents of a test machine are the same host, so the server
// itself can only show tasks with one host (73-bulk-tasks.spec.ts).
// Cancelling and retrying are kept.

type State = "queued" | "running" | "succeeded" | "failed" | "offline" | "cancelled" | "unknown";

interface FakeTaskHost {
    seq: number;
    host_id: string;
    agent_id: string;
    hostname: string;
    state: State;
    code?: string;
    started_at_ms?: number;
    finished_at_ms?: number;
    [key: string]: unknown;
}

interface FakeTask {
    id: string;
    kind: string;
    title: string;
    request: Record<string, unknown>;
    created_by_name?: string;
    created_at_ms: number;
    finished_at_ms?: number;
    cancelled_at_ms?: number;
    retry_of?: string;
    selector?: string;
    percent?: number;
    rows: FakeTaskHost[];
}

const now = Date.now();
const MIN = 60_000;
const b64 = (s: string) => Buffer.from(s).toString("base64");

const NAMES = ["web-fra-01", "web-fra-02", "web-ams-01", "db-fra-01", "files-ams-01", "cache-fra-01", "edge-sin-01", "mail-fra-01"];

function hosts(at: number, ...rows: ({ state: State } & Record<string, unknown>)[]): FakeTaskHost[] {
    return rows.map((r, seq) => ({
        seq,
        host_id: `host-${seq}`,
        agent_id: `agent-${seq}`,
        hostname: NAMES[seq] ?? `host-${seq}`,
        ...(["succeeded", "failed", "unknown"].includes(r.state) && {
            started_at_ms: at + seq * 100,
            finished_at_ms: at + seq * 900 + 1400,
        }),
        ...(r.state === "running" && { started_at_ms: at + 100 }),
        ...r,
    }));
}

const scopeChange = (digest: string, path: string) => ({
    plugin_id: "com.acme.disk-monitor",
    from_version: "1.4.2",
    to_version: "1.5.0",
    known: true,
    from_key_id: "abcdef1234567890",
    to_key_id: "abcdef1234567890",
    added_families: ["net.http"],
    widened: { "fs.read": [path] },
    newly_declared: ["net.http"],
    granted_capabilities: ["fs.read", "net.http"],
    widens: true,
    digest,
});
const waiting = (digest: string, path: string) => ({
    state: "failed" as const,
    code: "needs_approval",
    plugin: { agent_id: "x", status: "needs_approval", from_version: "1.4.2", scope_change: scopeChange(digest, path) },
});

const took = (start: number, seconds: number) => ({ started_at_ms: now - 26 * MIN + start * 1000, finished_at_ms: now - 26 * MIN + (start + seconds) * 1000 });
const LOG = Array.from({ length: 80 }, (_, i) => `${i + 1}: apt: unpacking package ${i + 1} of 80`).join("\n");

function tasks(): FakeTask[] {
    const run = (line: string) => ({ command: "sh", args: ["-c", line], timeout_ms: 30_000 });
    return [
        {
            id: "task-upgrade",
            kind: "agent_upgrade",
            title: "v2.9.0 (stable)",
            request: { target_version: "v2.9.0", channel: "stable" },
            created_at_ms: now - 2 * MIN,
            rows: hosts(
                now - 2 * MIN,
                { state: "succeeded", upgrade: { phase: "", resolved_version: "v2.9.0" } },
                { state: "succeeded", upgrade: { phase: "", resolved_version: "v2.9.0" } },
                { state: "running", upgrade: { phase: "PHASE_DOWNLOAD", bytes_done: 48, bytes_total: 100 } },
                { state: "running", upgrade: { phase: "PHASE_VERIFY_SHA256" } },
                { state: "queued" },
                { state: "queued" },
                { state: "failed", code: "busy" },
                { state: "offline" },
            ),
        },
        {
            id: "task-command",
            kind: "exec",
            title: "sh -c apt-get update && apt-get -y upgrade openssl",
            request: run("apt-get update && apt-get -y upgrade openssl"),
            selector: "tag:env=prod",
            created_at_ms: now - 26 * MIN,
            finished_at_ms: now - 26 * MIN + 48_300,
            rows: hosts(
                now - 26 * MIN,
                { state: "succeeded", exit_code: 0, output: "Processing triggers for libc-bin (2.39-0ubuntu8.6) ...", ...took(0.2, 17.6) },
                { state: "succeeded", exit_code: 0, output: "openssl is already the newest version (3.0.13-0ubuntu3.7).", ...took(0.2, 6.3) },
                {
                    state: "failed",
                    code: "exit_nonzero",
                    exit_code: 100,
                    ...took(0.3, 4.1),
                    output: "E: Could not get lock /var/lib/dpkg/lock-frontend. It is held by process 4711 (unattended-upgr)",
                    result: {
                        stdout: b64(LOG),
                        stderr: b64("E: Could not get lock /var/lib/dpkg/lock-frontend. It is held by process 4711 (unattended-upgr)\n"),
                        stdout_truncated: true,
                        stdout_bytes: 91_234,
                        stderr_bytes: 97,
                    },
                },
                { state: "failed", code: "agent_error", error: "fork/exec /usr/bin/sh: resource temporarily unavailable", ...took(0.3, 1.2) },
                { state: "offline" },
                { state: "offline" },
                { state: "unknown", code: "no_reply", error: "stream closed before the reply", ...took(4.5, 43.8) },
            ),
        },
        {
            id: "task-plugin",
            kind: "plugin_upgrade",
            title: "com.acme.disk-monitor@1.5.0",
            request: { plugin_id: "com.acme.disk-monitor", version: "1.5.0", publisher_key_id: "abcdef1234567890" },
            selector: "plugin_updates:com.acme.disk-monitor",
            created_at_ms: now - 3 * 60 * MIN,
            finished_at_ms: now - 3 * 60 * MIN + 40_000,
            rows: hosts(
                now - 3 * 60 * MIN,
                { state: "succeeded", plugin: { agent_id: "x", status: "installed", from_version: "1.4.2" } },
                waiting("3f2a9c1d5e7b8a6f", "/var/log/**"),
                waiting("3f2a9c1d5e7b8a6f", "/var/log/**"),
                waiting("77aa9c1d5e7b8a6f", "/etc/fstab"),
            ),
        },
        {
            id: "task-cancelled",
            kind: "exec",
            title: "systemctl restart nginx",
            request: { command: "systemctl", args: ["restart", "nginx"], timeout_ms: 30_000 },
            created_at_ms: now - 26 * 60 * MIN,
            cancelled_at_ms: now - 26 * 60 * MIN + 3000,
            finished_at_ms: now - 26 * 60 * MIN + 4000,
            rows: hosts(now - 26 * 60 * MIN, { state: "succeeded", exit_code: 0 }, { state: "cancelled", code: "cancelled" }, {
                state: "cancelled",
                code: "cancelled",
            }),
        },
    ];
}

/** A reading of the hardware that waits for a free place on the server, while nothing else goes on. */
const waitingRead = (): FakeTask => ({
    id: "task-waits", kind: "inventory_read", title: "hardware", request: {}, created_at_ms: Date.now(), rows: hosts(now, { state: "queued" }),
});

/** Those of a single host, for the picture of the list. */
function onOneHost(): FakeTask[] {
    const one = (id: string, minutes: number, seconds: number, kind: string, title: string, seq: number, row: { state: State } & Record<string, unknown>, percent?: number): FakeTask => {
        const at = now - minutes * MIN;
        const ended = row.state === "running" ? undefined : at + seconds * 1000;
        const cancelled_at_ms = row.state === "cancelled" ? ended : undefined;
        return { id, kind, title, percent, request: {}, created_at_ms: at, finished_at_ms: ended, cancelled_at_ms, rows: [{ ...hosts(at, row)[0]!, hostname: NAMES[seq]!, host_id: `host-${seq}` }] };
    };
    return [
        one("task-scan", 1, 0, "security_scan", "", 3, { state: "running", job: { done: 42, total: 100 } }, 42),
        one("task-restart", 4, 7, "service_action", "restart nginx.service", 0, { state: "succeeded" }),
        one("task-delete", 9, 31, "file_delete", "100 in /srv/uploads/2025/", 4, { state: "cancelled", code: "cancelled", removed: { total: 100, done: 40, left: 0 } }, 40),
        one("task-read", 14, 6, "inventory_read", "vulnerabilities", 1, { state: "succeeded" }),
    ];
}

// inStates matches a host with the states of a filter or a retry: state,
// state:code or state:!code.
const inStates = (h: FakeTaskHost, terms: string[]) =>
    terms.some((term) => {
        const [state, code = ""] = term.split(":");
        if (h.state !== state) return false;
        return code.startsWith("!") ? h.code !== code.slice(1) : !code || h.code === code;
    });

const count = (values: (string | undefined)[]) => {
    const out: Record<string, number> = {};
    for (const v of values) if (v) out[v] = (out[v] ?? 0) + 1;
    return out;
};

// view is the task as the server sends it.
function view({ rows, ...t }: FakeTask) {
    const left = rows.some((h) => h.state === "queued" || h.state === "running");
    return {
        project_id: "default",
        created_by: "u1",
        created_by_name: "admin",
        max_concurrency: 4,
        ...t,
        state: left ? "running" : "finished",
        hosts: rows.length,
        hostname: rows.length === 1 ? rows[0]!.hostname : undefined,
        can_cancel: rows.some((h) => h.state === "queued") || (t.kind === "security_scan" && left),
        can_retry: !left,
        counts: count(rows.map((h) => h.state)),
        codes: count(rows.map((h) => h.code)),
    };
}

const json = (route: Route, body: unknown, status = 200) =>
    route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

interface KeyChange {
    agent_ids: string[];
    user?: string;
    keys?: string[];
    fingerprints?: string[];
    last_way_in?: boolean;
}

// keyTask is what adding or removing SSH keys did: nobody could sign in on the
// first host without them, so removing waits there until somebody approves.
function keyTask(id: string, what: string, body: KeyChange): FakeTask {
    const file = { user: "ada", path: "/home/ada/.ssh/authorized_keys", keys: 1 };
    const changed = { ...file, state: "changed", copy: "/home/ada/.ssh/.authorized_keys.platypus-20261224-120000~" };
    const waits = what === "remove" && !body.last_way_in;
    return {
        id,
        kind: `ssh_key_${what}`,
        title: "ada@laptop",
        request: { user: body.user, fingerprints: body.fingerprints },
        created_at_ms: Date.now(),
        finished_at_ms: Date.now(),
        rows: hosts(
            Date.now(),
            ...body.agent_ids.map((agent_id, i) =>
                waits && i === 0
                    ? { state: "failed" as const, code: "needs_approval", agent_id, ssh_keys: { files: [{ ...file, state: "waiting" }] } }
                    : { state: "succeeded" as const, agent_id, ssh_keys: { files: [changed] } },
            ),
        ),
    };
}

interface FileSend {
    file_id: string;
    name: string;
    path: string;
    agent_ids: string[];
}

// fileTask sent a file: the last host had the same one already.
function fileTask(id: string, body: FileSend): FakeTask {
    const file = { path: body.path, sha256: "5f".repeat(32) };
    const copy = `/etc/nginx/.platypus/${body.name}.20261224-1200~`;
    return {
        id,
        kind: "file_send",
        title: `${body.name} → ${body.path}`,
        request: { name: body.name, path: body.path, size: 10, sha256: file.sha256 },
        created_at_ms: Date.now(),
        finished_at_ms: Date.now(),
        rows: hosts(
            Date.now(),
            ...body.agent_ids.map((agent_id, i, all) => ({
                state: "succeeded" as const,
                agent_id,
                file: i === all.length - 1 ? { ...file, state: "same" } : { ...file, state: "replaced", copy, old_sha256: "a0".repeat(32) },
            })),
        ),
    };
}

/** Answers the task routes of every project; retries, keyChanges and sent are what was sent. */
export async function fakeTasks(page: Page, { single = false, waits = false } = {}) {
    const all = [...(waits ? [waitingRead()] : []), ...(single ? onOneHost() : []), ...tasks().filter((t) => !waits || view(t).state === "finished")].sort((a, b) => b.created_at_ms - a.created_at_ms);
    const keyChanges: KeyChange[] = [];
    await page.route(/\/api\/v1\/projects\/[^/]+\/ssh_keys\/(add|remove)$/, (route) => {
        const body = route.request().postDataJSON() as KeyChange;
        const task = keyTask(`task-keys-${keyChanges.push(body)}`, route.request().url().split("/").pop()!, body);
        all.unshift(task);
        return json(route, view(task), 202);
    });
    const sent: ({ held: string } | FileSend)[] = [];
    await page.route(/\/api\/v1\/projects\/[^/]+\/files\/(held|send)$/, (route) => {
        if (route.request().url().endsWith("/held")) {
            sent.push({ held: route.request().postData() ?? "" });
            return json(route, { id: "held-1", size: 10, sha256: "5f".repeat(32) }, 201);
        }
        const body = route.request().postDataJSON() as FileSend;
        const task = fileTask(`task-file-${sent.push(body)}`, body);
        all.unshift(task);
        return json(route, view(task), 202);
    });
    const retries: { states?: string[]; confirm_scope_change?: boolean; scope_digest?: string }[] = [];
    await page.route(/\/api\/v1\/projects\/[^/]+\/bulk_tasks(\/|\?|$)/, async (route) => {
        const url = new URL(route.request().url());
        const listed = (name: string) => url.searchParams.get(name)?.split(",");
        const [id, what, seq] = url.pathname.split("/bulk_tasks")[1]!.split("/").filter(Boolean);
        if (!id) {
            const kinds = listed("kind");
            const list = all
                .filter((t) => !kinds || kinds.includes(t.kind))
                .map(view)
                .filter((t) => url.searchParams.get("active") !== "true" || t.state === "running");
            return json(route, { tasks: list });
        }
        const task = all.find((t) => t.id === id);
        if (!task) return json(route, { error: "task not found" }, 404);
        switch (what) {
            case undefined:
                return json(route, view(task));
            case "hosts": {
                if (seq) return json(route, task.rows[Number(seq)]);
                const states = listed("state");
                return json(route, {
                    hosts: task.rows
                        .filter((h) => !states || inStates(h, states))
                        .map(({ result: _, ...h }) => h),
                });
            }
            case "cancel":
                task.cancelled_at_ms = Date.now();
                for (const h of task.rows) if (h.state === "queued") Object.assign(h, { state: "cancelled", code: "cancelled" });
                return json(route, view(task));
            case "restore": {
                const back = { ...task, id: `${id}-back`, kind: "file_restore", rows: task.rows.slice(0, 1) };
                all.unshift(back);
                return json(route, view(back), 202);
            }
            default: {
                const body = route.request().postDataJSON() as (typeof retries)[number];
                retries.push(body);
                const again = task.rows.filter(
                    (h) =>
                        inStates(h, body.states ?? []) &&
                        (!body.scope_digest ||
                            (h.plugin as { scope_change?: { digest: string } })?.scope_change?.digest === body.scope_digest),
                );
                const next: FakeTask = {
                    ...task,
                    id: `${task.id}-retry`,
                    retry_of: task.id,
                    created_at_ms: Date.now(),
                    finished_at_ms: undefined,
                    rows: again.map(({ host_id, agent_id, hostname }, i) => ({ seq: i, host_id, agent_id, hostname, state: "queued" })),
                };
                all.unshift(next);
                return json(route, view(next), 202);
            }
        }
    });
    return { retries, keyChanges, sent };
}
