// What is broken on the hosts of the fake fleet (#581).

const HOUR = 3600;
const DAY = 24 * HOUR;
const now = () => Math.floor(Date.now() / 1000);
/** A time that many seconds ago, as the server writes it in a detail. */
const utc = (ago: number) => `${new Date((now() - ago) * 1000).toISOString().slice(0, 16).replace("T", " ")} UTC`;

interface Mark {
    host_id?: string;
    item: string;
    problem: string;
    note: string;
}

export const RULES = {
    raid_degraded: {
        title: "A RAID is missing a disk",
        description: "The RAID runs without all of its disks. Depending on its level, the next disk that fails takes the data with it.",
        remediation: "See `cat /proc/mdstat` and `mdadm --detail`, replace the disk and add it with `mdadm --add`.",
    },
    disk_offline: {
        title: "A disk is offline",
        description: "The disk no longer answers and the kernel took it offline. File systems on it fail or are read-only.",
        remediation: "Check the kernel log, cable and controller. Save the data and replace the disk if it fails again.",
    },
    memory_corrected: {
        title: "Memory had errors that were corrected",
        description: "The memory controller corrected errors since the start. A few are normal; a growing number announces a failing module.",
        remediation: "Watch the number, and replace the module if it grows.",
    },
    reboot_pending: { title: "The host waits for a reboot", description: "Updates were installed that only take effect after a reboot, such as a new kernel.", remediation: "Plan a reboot." },
    service_failed: {
        title: "Service failed",
        description: "The service or timed job ended with an error and does not run.",
        remediation: "Read its last log lines with `journalctl -u NAME`, remove the cause and start it again.",
    },
    backup_small: {
        title: "Backup much smaller than before",
        description: "The newest file has less than half of the usual size, the median of up to 5 files before it. The check only shows that a file is there, not that it can be restored.",
        remediation: "See whether data is missing in it. After a cleanup it can be right: then mark it as expected.",
    },
} as const;

const KINDS: Partial<Record<keyof typeof RULES, string>> = { service_failed: "services", backup_small: "backups" };

const problem = (host: [string, string], severity: string, rule: keyof typeof RULES, item: string, detail: string, ago: number) => ({
    host_id: host[0], hostname: host[1], kind: KINDS[rule] ?? "hardware", item, name: KINDS[rule] ? item : item.split(" ")[1], problem: rule, severity, detail, ...RULES[rule],
    first_seen_unix: now() - ago, checked_at_unix: now() - 2 * HOUR,
    expected: undefined as undefined | { everywhere: boolean; note: string; marked_by: string; marked_at_unix: number },
});
type Row = ReturnType<typeof problem>;

const web: [string, string] = ["host-web", "web-fra-01"];
const cache: [string, string] = ["host-cache", "cache-fra-01"];

const RANK = ["critical", "high", "medium", "low", "info"];

/** The list and the marks of a project; a mark is kept. */
export function fakeProblems({ role = "admin", empty = false }: { role?: string; empty?: boolean }) {
    const rows: Row[] = empty
        ? []
        : [
              problem(web, "high", "raid_degraded", "disk md0", "md0 (raid1): 1 missing", 3 * HOUR),
              problem(web, "high", "service_failed", "backup-db.service", "backup-db.service: exit code 1", 3 * HOUR),
              problem(cache, "high", "disk_offline", "disk sdc", "sdc: offline", 2 * DAY),
              problem(web, "medium", "backup_small", "Database dump", `/backup/db/shop-5h.sql.gz of ${utc(5 * HOUR)} has 2 MiB, the 5 before it about 840 MiB.`, 5 * HOUR),
              problem(cache, "medium", "memory_corrected", "memory", "12 corrected errors", 9 * DAY),
              problem(web, "low", "reboot_pending", "boot", "running 6.8.0-49-generic, installed 6.8.0-51-generic", 12 * DAY),
          ];
    const same = (r: Row, { host_id, item, problem }: Omit<Mark, "note">) => r.item === item && r.problem === problem && (!host_id || r.host_id === host_id);
    return {
        list(params: URLSearchParams) {
            const [severity, q, host] = [params.getAll("severity"), (params.get("q") ?? "").toLowerCase(), params.get("host_id")];
            const matching = rows.filter(
                (r) =>
                    (severity.length === 0 || severity.includes(r.severity)) &&
                    (!host || r.host_id === host) &&
                    [r.title, r.detail, r.hostname].some((t) => t.toLowerCase().includes(q)),
            );
            const open = matching.filter((r) => !r.expected);
            const by = (r: Row) => (params.get("sort") === "since" ? r.first_seen_unix : RANK.indexOf(r.severity));
            const sign = params.get("desc") === "true" ? -1 : 1;
            return {
                problems: [...(params.get("expected") === "true" ? matching : open)].sort((a, b) => sign * (by(a) - by(b))),
                counts: Object.fromEntries(RANK.map((s) => [s, open.filter((r) => r.severity === s).length])),
                kinds: Object.fromEntries(["hardware", "services", "backups"].map((k) => [k, open.filter((r) => r.kind === k).length])),
                hosts: new Set(open.map((r) => r.host_id)).size,
                expected: matching.length - open.length,
                coverage: [{ kind: "hardware", checked: empty ? 0 : 2, failed: empty ? 0 : 1, never: empty ? 0 : 3 }],
                can_mark: role !== "viewer",
                all_kinds: ["hardware", "services", "backups"],
            };
        },
        expect(mark: Mark) {
            for (const r of rows.filter((r) => same(r, mark)))
                r.expected = { everywhere: !mark.host_id, note: mark.note, marked_by: "ada", marked_at_unix: now() };
        },
        unexpect(params: URLSearchParams) {
            const key = { host_id: params.get("host_id") ?? undefined, item: params.get("item") ?? "", problem: params.get("problem") ?? "" };
            for (const r of rows.filter((r) => same(r, key))) r.expected = undefined;
        },
    };
}
