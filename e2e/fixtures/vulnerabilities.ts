// The known vulnerabilities of the fake fleet (#603).

const HOUR = 3600;
const DAY = 24 * HOUR;
const now = () => Math.floor(Date.now() / 1000);

const HOSTS: Record<string, string> = { "host-web": "web-fra-01", "host-cache": "cache-fra-01" };
const RANK = ["critical", "high", "medium", "low"];

interface Mark {
    host_id?: string;
    item: string;
    problem: string;
    note: string;
}
interface Row {
    id: string;
    package: string;
    severity: string;
    /** The installed version by host. */
    on: Record<string, string>;
    fixed?: string;
    pro?: string;
    since?: number;
    /** By host, "" for all of them. */
    marks: Record<string, { everywhere: boolean; note: string; marked_by: string; marked_at_unix: number }>;
}

const row = (id: string, pkg: string, severity: string, on: Row["on"], more: Partial<Row> = {}): Row => ({ id, package: pkg, severity, on, marks: {}, ...more });

/** The list and the marks of a project; a mark is kept. */
export function fakeVulnerabilities({ role = "admin", empty = false, off = false }: { role?: string; empty?: boolean; off?: boolean }) {
    const both = (version: string) => ({ "host-web": version, "host-cache": version });
    const rows: Row[] = empty
        ? []
        : [
              row("CVE-2026-31789", "openssl", "critical", { "host-web": "3.0.11-1~deb12u2", "host-cache": "3.0.9-1" }, { fixed: "3.0.18-1~deb12u2", since: 6 * HOUR }),
              row("CVE-2026-28390", "openssl", "high", both("3.0.11-1~deb12u2"), { fixed: "3.0.18-1~deb12u2", since: 6 * HOUR }),
              row("CVE-2025-15467", "expat", "high", { "host-web": "2.5.0-1" }, { fixed: "2.5.0-1+deb12u2" }),
              row("CVE-2026-0861", "glibc", "medium", both("2.36-9+deb12u7"), { fixed: "2.36-9+deb12u13", since: 9 * DAY }),
              row("CVE-2025-6020", "pam", "high", both("1.5.2-6+deb12u1")),
              row("CVE-2026-23111", "linux", "high", { "host-web": "6.1.76-1" }, { fixed: "6.1.164-1", since: 2 * DAY }),
          ];
    const expected = (r: Row, host: string) => r.marks[""] ?? (host ? r.marks[host] : undefined);
    const hostsOf = (r: Row, host: string) => Object.keys(r.on).filter((h) => !host || h === host);
    const isOpen = (r: Row, host: string) => hostsOf(r, host).some((h) => !expected(r, h));
    const marked = ({ item, problem }: Omit<Mark, "note">) => rows.filter((r) => r.package === item && r.id === problem);
    return {
        list(params: URLSearchParams) {
            const host = params.get("host_id") ?? "";
            const [severity, q, pkg] = [params.getAll("severity"), (params.get("q") ?? "").toLowerCase(), params.get("package")];
            const matching = rows.filter(
                (r) =>
                    hostsOf(r, host).length > 0 &&
                    (severity.length === 0 || severity.includes(r.severity)) &&
                    (!pkg || r.package === pkg) &&
                    (params.get("repaired") !== "true" || r.fixed) &&
                    (params.get("no_kernel") !== "true" || r.package !== "linux") &&
                    `${r.id} ${r.package}`.toLowerCase().includes(q),
            );
            const open = matching.filter((r) => isOpen(r, host));
            const counts = (of: Row[]) => Object.fromEntries([...RANK, "info"].map((s) => [s, of.filter((r) => r.severity === s).length]));
            const key = { since: (r: Row) => -(r.since ?? 1e9), hosts: (r: Row) => hostsOf(r, host).length }[params.get("sort") ?? ""];
            const by = key ?? ((r: Row) => RANK.indexOf(r.severity));
            const sign = params.get("desc") === "true" ? -1 : 1;
            return {
                enabled: !off,
                vulnerabilities: [...(params.get("expected") === "true" ? matching : open)]
                    .sort((a, b) => sign * (by(a) - by(b)))
                    .map((r) => {
                        const versions = new Set(hostsOf(r, host).map((h) => r.on[h]));
                        return {
                            id: r.id, package: r.package, severity: r.severity, hosts: hostsOf(r, host).length, installed: [...versions][0], versions: versions.size,
                            fixed: r.fixed, fixes: r.fixed ? 1 : 0, unfixed: r.fixed ? 0 : hostsOf(r, host).length, since_unix: r.since && now() - r.since,
                            expected_hosts: hostsOf(r, host).filter((h) => expected(r, h)).length, expected: expected(r, host),
                        };
                    }),
                counts: counts(open),
                total: open.length,
                expected: matching.length - open.length,
                packages: [...new Set(open.map((r) => r.package))].map((p) => {
                    const of = open.filter((r) => r.package === p);
                    return { package: p, total: of.length, counts: counts(of) };
                }),
                states: off ? {} : { compared: 2, old_plugin: empty ? 0 : 1 },
                host: host ? { state: "compared", packages: 412, unknown: empty ? 0 : 7, compared_unix: now() - 2 * HOUR, list_unix: now() - 2 * HOUR } : undefined,
                sources: off ? [] : [{ id: "debian", name: "Debian", releases: ["12"], read_unix: now() - 5 * HOUR, checked_unix: now() - 5 * HOUR, failed: false }],
                can_mark: role !== "viewer",
            };
        },
        hosts(params: URLSearchParams) {
            const of = rows.filter((r) => r.id === params.get("vulnerability") && r.package === params.get("package"));
            return {
                hosts: of.flatMap((r) =>
                    Object.entries(r.on).map(([id, installed]) => ({
                        host_id: id, hostname: HOSTS[id], installed, fixed: r.fixed, severity: r.severity, since_unix: r.since && now() - r.since, expected: expected(r, id),
                    })),
                ),
            };
        },
        expect(mark: Mark) {
            for (const r of marked(mark)) r.marks[mark.host_id ?? ""] = { everywhere: !mark.host_id, note: mark.note, marked_by: "ada", marked_at_unix: now() };
        },
        unexpect(params: URLSearchParams) {
            for (const r of marked({ item: params.get("item") ?? "", problem: params.get("problem") ?? "" })) delete r.marks[params.get("host_id") ?? ""];
        },
    };
}
