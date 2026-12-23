// The machines on the networks of the fake fleet (#490): the addresses and
// MACs are the ones reserved for documentation.

const HOUR = 3600;
const DAY = 24 * HOUR;
const now = () => Math.floor(Date.now() / 1000);

type Role = "admin" | "operator" | "viewer";
interface Machine {
    mac: string;
    state: string;
    addresses: { address: string; last_seen_unix: number }[];
    first_seen_unix: number;
    last_seen_unix: number;
    seen_by: { id: string; name?: string }[];
    seen_by_total: number;
    made_up?: boolean;
    router?: boolean;
    host_id?: string;
    host_name?: string;
    note?: string;
    marked_by?: string;
    marked_at_unix?: number;
}

const web = { id: "host-web", name: "web-fra-01" };
const cache = { id: "host-cache", name: "cache-fra-01" };

const machine = (last: string, state: string, seen: number, addresses: string[], over: Partial<Machine> = {}): Machine => ({
    mac: `00:00:5e:00:53:${last}`,
    state,
    addresses: addresses.map((address, i) => ({ address, last_seen_unix: now() - seen - i * HOUR })),
    first_seen_unix: now() - 40 * DAY,
    last_seen_unix: now() - seen,
    seen_by: [web],
    seen_by_total: 1,
    ...over,
});

const machines = (): Machine[] => [
    machine("01", "router", 40, ["192.0.2.1", "2001:db8:12::1"], { router: true, seen_by: [web, cache], seen_by_total: 2 }),
    machine("0b", "agent", 60, ["192.0.2.11"], { host_id: cache.id, host_name: cache.name }),
    machine("1f", "no_agent", 5 * 60, ["192.0.2.31", "2001:db8:12::31"], { seen_by: [web, cache], seen_by_total: 2 }),
    machine("20", "expected", 2 * HOUR, ["192.0.2.32"], { note: "Printer, 2nd floor", marked_by: "ada", marked_at_unix: now() - 12 * DAY }),
    { ...machine("", "no_agent", 3 * HOUR, ["192.0.2.140"], { made_up: true, first_seen_unix: now() - DAY }), mac: "02:00:5e:00:53:8c" },
    machine("2a", "other_project", 5 * HOUR, ["192.0.2.42"]),
    machine("33", "host_address", 9 * HOUR, ["192.0.2.51"], { host_id: "host-web", host_name: web.name, seen_by: [cache] }),
    machine("44", "no_agent", 3 * DAY, Array.from({ length: 30 }, (_, i) => `198.51.100.${i + 1}`)),
];

const counted = (rows: Machine[]) => rows.reduce<Record<string, number>>((n, m) => ({ ...n, [m.state]: (n[m.state] ?? 0) + 1 }), {});

/** The list and the marks of a project; a mark is kept. */
export function fakeMachines({ collecting = true, role = "admin" as Role, empty = false }) {
    const rows = empty ? [] : machines();
    return {
        list(params: URLSearchParams) {
            const [states, q] = [params.getAll("state"), (params.get("q") ?? "").toLowerCase()];
            const by = params.get("sort") === "first_seen" ? "first_seen_unix" : "last_seen_unix";
            const matching = rows.filter((m) => [m.mac, m.note ?? "", ...m.addresses.map((a) => a.address)].some((t) => t.toLowerCase().includes(q)));
            return {
                machines: matching
                    .filter((m) => !states.length || states.includes(m.state))
                    .sort((a, b) => (params.get("desc") === "false" ? a[by] - b[by] : b[by] - a[by])),
                counts: counted(matching),
                kept: rows.length,
                limit: 10_000,
                collecting,
                can_mark: role === "admin",
            };
        },
        mark(mac: string, { expected, note }: { expected: boolean; note: string }) {
            const m = rows.find((r) => r.mac === mac);
            if (m) Object.assign(m, { state: expected ? "expected" : "no_agent", note, marked_by: "admin", marked_at_unix: expected ? now() : undefined });
        },
        /** What the host saw at its last collection. */
        head: () => ({
            host_id: web.id, collected: collecting, collected_at_unix: now() - 2 * HOUR, incomplete: false, items_total: 6, types: { neighbour: 6 },
            users: [], counts: {}, warnings: [], policy_mode: "full", findings: [],
        }),
        items(params: URLSearchParams) {
            const q = (params.get("q") ?? "").toLowerCase();
            const items = rows
                .filter((m) => m.seen_by.includes(web) && m.addresses.length < 30 && JSON.stringify([m.mac, m.addresses]).toLowerCase().includes(q))
                .map((m) => ({ ...m, interface: "eth0" }));
            return { items, total: items.length };
        },
    };
}
