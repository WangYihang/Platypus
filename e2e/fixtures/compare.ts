// What fakeFleet answers when hosts are compared: made-up rows, filtered
// and paged as the server does. The comparison itself is tested in Go.

const now = () => Math.floor(Date.now() / 1000);
const MASK = "[redacted]";

type Status = "different" | "missing" | "hidden" | "unknown" | "same";
interface Cell {
    state: "present" | "absent" | "unknown";
    values?: string[];
    values_omitted?: number;
    count?: number;
    masked?: boolean;
}
interface Row {
    kind?: string;
    group?: string;
    name: string;
    status: Status;
    key?: string;
    /** Of web-fra-01, cache-fra-01 and ad-ams-01. */
    cells: Cell[];
}

const HOSTS = ["host-web", "host-cache", "host-ad"];
const NAMES = ["web-fra-01", "cache-fra-01", "ad-ams-01"];
const has = (...values: string[]): Cell => ({ state: "present", values });
const absent: Cell = { state: "absent" };
const unknown: Cell = { state: "unknown" };
const masked: Cell = { state: "present", values: [MASK], masked: true };

const FACTS: Row[] = [
    { name: "Operating system", status: "different", cells: [has("linux"), has("linux"), has("windows")] },
    { name: "Platform", status: "different", cells: [has("ubuntu"), has("alpine"), has("Windows Server")] },
    { name: "Kernel", status: "different", cells: [has("6.8.0-51-generic"), has("6.12.13-0-virt"), unknown] },
    { name: "Architecture", status: "same", cells: [has("amd64"), has("amd64"), has("amd64")] },
    { name: "Time zone", status: "same", cells: [has("Europe/Berlin"), has("Europe/Berlin"), has("Europe/Berlin")] },
    { name: "GPU", status: "unknown", cells: [unknown, unknown, unknown] },
];

const ENVIRONMENT: Row[] = [
    { kind: "file", group: "/etc/environment", name: "HTTP_PROXY", status: "missing", cells: [has("http://proxy.internal:3128"), absent, unknown] },
    { kind: "file", group: "/etc/environment", name: "PATH", status: "same", cells: [has("/usr/bin:/bin"), has("/usr/bin:/bin"), unknown] },
    { kind: "process", group: "redis-server", name: "REDIS_PASSWORD", status: "hidden", cells: [masked, masked, unknown] },
    {
        kind: "process",
        group: "redis-server",
        name: "LANG",
        status: "different",
        key: "lang",
        cells: [has("C.UTF-8"), { state: "present", values: ["C.UTF-8", "de_DE.UTF-8", "en_US.UTF-8"], values_omitted: 2, count: 5 }, unknown],
    },
];

const PACKAGES: Row[] = [
    { name: "curl", status: "different", cells: [has("8.5.0-2ubuntu10.6"), has("8.11.1-r0"), unknown] },
    { name: "nginx", status: "missing", cells: [has("1.24.0-2ubuntu7.1"), absent, unknown] },
    { name: "redis", status: "missing", cells: [absent, has("7.2.7-r0"), unknown] },
    { name: "tzdata", status: "same", cells: [has("2026a"), has("2026a"), unknown] },
    ...Array.from({ length: 60 }, (_, i): Row => {
        const version = has(`1.${i}.0`);
        return { name: `zlib-${String(i + 1).padStart(2, "0")}`, status: "same", cells: [version, version, unknown] };
    }),
];

// Differences come first, as from the server.
const ORDER: Status[] = ["different", "missing", "hidden", "unknown", "same"];
const byStatus = (a: Row, b: Row) => ORDER.indexOf(a.status) - ORDER.indexOf(b.status);

const ROWS: Record<string, Row[]> = { facts: FACTS, tags: [], environment: ENVIRONMENT, packages: PACKAGES };
const ON_REQUEST = ["packages", "services", "listeners"];
const PAGE = 50;

/** The row with the values that its page leaves out. */
const whole = (r: Row, place: number[]) => ({
    ...r,
    key: undefined,
    cells: place.map((i) => ({
        ...r.cells[i],
        values: r.cells[i].values_omitted ? [...r.cells[i].values!, "fr_FR.UTF-8", "ja_JP.UTF-8"] : r.cells[i].values,
        values_omitted: undefined,
    })),
});

/** fakeCompare keeps which lists were read from the hosts. */
export function fakeCompare() {
    const read = new Map<string, number>();
    return {
        read(section: string, ids: string[]) {
            // cache-fra-01 is offline, but was read before.
            const online = ids.filter((id) => id !== "host-cache");
            for (const id of online) if (id !== "host-ad") read.set(section, now());
            return {
                hosts: ids.map((host_id) => ({
                    host_id,
                    error: { "host-cache": "agent is offline", "host-ad": "the plugin com.platypus.sys-pkg-windows is not installed" }[host_id],
                })),
            };
        },
        page(p: URLSearchParams) {
            const section = p.get("section") ?? "";
            const ids = p.getAll("host");
            const at = read.get(section);
            const nothing = ON_REQUEST.includes(section) && !at;
            const place = ids.map((id) => HOSTS.indexOf(id));
            const q = (p.get("q") ?? "").toLowerCase();
            const found = (nothing ? [] : (ROWS[section] ?? [])).filter((r) => `${r.group ?? ""} ${r.name}`.toLowerCase().includes(q));
            const key = p.get("row");
            if (key) return { section, hosts: [], rows: found.filter((r) => r.key === key).map((r) => whole(r, place)), counts: {}, redaction: "none" };
            const counts: Record<Status, number> = { different: 0, missing: 0, hidden: 0, unknown: 0, same: 0 };
            for (const r of found) counts[r.status]++;
            const on = p.getAll("status");
            const rows = found.filter((r) => on.length === 0 || on.includes(r.status)).sort(byStatus);
            const from = Number(p.get("cursor") ?? 0);
            return {
                section,
                hosts: place.map((i, n) => {
                    const collected = i !== 2 || section === "facts" || section === "tags";
                    return {
                        host_id: ids[n],
                        hostname: NAMES[i],
                        collected: collected && !nothing,
                        collected_at_unix: collected && !nothing && section !== "tags" ? (i === 1 ? now() - 5 * 86_400 : (at ?? now() - 7200)) : undefined,
                        source: section === "packages" && at && collected ? ["apt", "apk"][i] : undefined,
                        incomplete: section === "environment" && i === 1,
                        notes: section === "environment" && i === 1 ? ["process 2087: permission denied"] : undefined,
                    };
                }),
                rows: rows.slice(from, from + PAGE).map((r) => ({ ...r, cells: place.map((i) => r.cells[i]) })),
                counts,
                next_cursor: rows.length > from + PAGE ? String(from + PAGE) : undefined,
                redaction: section === "environment" ? "policy" : "none",
            };
        },
    };
}
