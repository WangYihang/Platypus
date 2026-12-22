// What changed on a host between collections (#453), as the API answers.

const HIDDEN = "[redacted]";

interface Field {
    field: string;
    before?: string;
    after?: string;
    private?: boolean;
    omitted?: boolean;
}

const minutes = (n: number) => Math.floor(Date.now() / 1000) - n * 60;

const row = (
    id: string,
    kind: string,
    change: string,
    title: string,
    ago: number,
    fields: Field[],
    more: { user?: string; place?: string; severity?: string; after?: number; host_time_unix?: number; item?: string } = {},
) => {
    const { after = 60, ...rest } = more;
    return {
        id, kind, change, title, fields, item: "entry", severity: "info", host_id: "host-web", hostname: "web-fra-01",
        seen_at_unix: minutes(ago), after_at_unix: after ? minutes(ago + after) : undefined, ...rest,
    };
};

const CHANGES = () => [
    row("c1", "autostart", "changed", "Cron job in /etc/cron.d/backup", 12, [
        { field: "command", before: "/usr/local/bin/backup.sh --keep 7", after: "/usr/local/bin/backup.sh --keep 7 --to s3://shop-backup --password=correct-horse", private: true },
        { field: "schedule", before: "0 3 * * *", after: "*/10 * * * *" },
    ], { user: "root", place: "/etc/cron.d/backup", host_time_unix: minutes(40) }),
    row("c2", "ssh_audit", "added", "SSH key SHA256:q7Vd2mXkP0aB for deploy", 12, [
        { field: "fingerprint", after: "SHA256:q7Vd2mXkP0aBzR4tYw8nLs1cEf6gHj3uKi5oMp9xQrT" },
        { field: "comment", after: "ada@laptop" },
    ], { user: "deploy", place: "/home/deploy/.ssh/authorized_keys", item: "key" }),
    row("c3", "containers", "changed", "Container shop-web (docker)", 72, [
        { field: "image", before: "registry.example.com/shop/web:4.1", after: "registry.example.com/shop/web:4.2" },
        { field: "privileges", after: "host network\nprivileged" },
    ], { place: "shop-web", severity: "critical", item: "container" }),
    row("c4", "autostart", "added", "Unit /etc/systemd/system/metrics-push.service", 200, [
        { field: "command", after: "ExecStart /opt/metrics/push --interval 30", private: true },
        { field: "enabled", after: "yes" },
        { field: "mode", after: "0666" },
    ], { user: "root", place: "/etc/systemd/system/metrics-push.service", severity: "high", after: 0 }),
    row("c5", "ssh_audit", "changed", "sshd setting permitrootlogin", 1500, [{ field: "value", before: "no", after: "yes" }], {
        place: "/etc/ssh/sshd_config", item: "setting",
    }),
    row("c7", "environment", "added", "Program /usr/bin/python3.12 running /opt/shop/worker.py", 1600, [
        { field: "command", after: "/usr/bin/python3.12 -u /opt/shop/worker.py --queue mail", private: true },
        { field: "working_directory", after: "/opt/shop" },
    ], { user: "deploy", place: "/usr/bin/python3.12", item: "program", after: 1440 }),
    row("c8", "environment", "changed", "Variable DATABASE_URL of program /usr/bin/node running /opt/shop/server.js", 1600, [{ field: "value", omitted: true }], {
        user: "deploy", place: "/usr/bin/node", item: "variable", after: 1440,
    }),
    row("c9", "network_security", "added", "Port 6379/tcp on 0.0.0.0", 1700, [
        { field: "programs", after: "redis-server (redis), redis.service" },
        { field: "reach", after: "all" },
    ], { user: "redis", place: "6379", item: "port", severity: "high", after: 60 }),
    row("c10", "package_audit", "added", "Package source example in /etc/apt/sources.list.d/example.list", 1750, [
        { field: "urls", after: "http://apt.example.com/debian" },
        { field: "enabled", after: "yes" },
        { field: "signed", after: "no" },
    ], { place: "/etc/apt/sources.list.d/example.list", item: "source", severity: "medium", after: 1440 }),
    row("c11", "hardware", "changed", "Memory", 1760, [{ field: "size", before: "32 GiB", after: "16 GiB" }], { item: "memory", after: 1440 }),
    row("c6", "containers", "removed", "Container old-cache (docker)", 3000, [{ field: "image", before: "redis:6" }], { place: "old-cache", item: "container" }),
];

const since = (days: number, ...kinds: string[]) => Object.fromEntries(kinds.map((k) => [k, minutes(60 * 24 * days)]));

export function hostChanges(params: URLSearchParams, hidden: boolean, nothing: boolean) {
    const has = (name: string, value: string) => !params.has(name) || params.getAll(name).includes(value);
    const q = (params.get("q") ?? "").toLowerCase();
    const changes = nothing
        ? []
        : CHANGES().filter(
              (c) =>
                  has("kind", c.kind) && has("change", c.change) && has("severity", c.severity) && has("user", c.user ?? "") &&
                  `${c.title} ${c.place} ${c.user}`.toLowerCase().includes(q) && c.seen_at_unix >= Number(params.get("since") ?? 0),
          );
    const shown = (f: Field, v?: string) => (v && hidden && f.private ? HIDDEN : v);
    return {
        host_id: "host-web",
        since_unix: nothing ? {} : { ...since(9, "autostart", "containers", "ssh_audit"), ...since(4, "environment", "hardware", "network_security", "package_audit", "credential_files", "developer_tools", "git_repositories") },
        redaction: hidden ? "all" : "none",
        changes: changes.map((c) => ({ ...c, fields: c.fields.map((f) => ({ ...f, before: shown(f, f.before), after: shown(f, f.after) })) })),
    };
}
