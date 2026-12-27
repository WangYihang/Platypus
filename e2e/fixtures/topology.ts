// Made-up answers of the topology. Hosts have the names, systems and round
// trips of a fleet in several places.
const ROLES = ["web", "api", "db", "cache", "queue", "files", "ci", "edge", "mail", "build"];
const PLACES = ["fra", "ams", "sin", "sjc", "gru"];
const SYSTEMS = [
    { os: "linux", platform: "ubuntu", platform_version: "24.04" },
    { os: "linux", platform: "debian", platform_version: "13" },
    { os: "linux", platform: "rocky", platform_version: "9.5" },
    { os: "windows", platform: "Windows Server", platform_version: "2025" },
    { os: "linux", platform: "alpine", platform_version: "3.22" },
    { os: "darwin", platform: "darwin", platform_version: "26.1" },
];
const RTT_MS = [4, 12, 18, 240, 31, 9, 88, 15];

interface Sample {
    name?: string;
    state?: "online" | "offline" | "pending";
    /** The host it is connected through; directly if there is none. */
    through?: string;
    ms?: number;
    /** What it uses, if it is online; null if that is not recorded. */
    usage?: { cpu: number; memory: number; disk: number } | null;
}

const ago = (seconds: number) => new Date(Date.now() - seconds * 1000).toISOString();
export const hostID = (name: string) => `host-${name}`;

/** The answer for these hosts. also are links between two of them. */
export function topologyOf(hosts: Sample[], also: [string, string, number][] = []) {
    const link = (a: string, b: string, up: boolean, ms: number) => ({
        a, b, up, ...(up && { rtt_ns: ms * 1e6 }),
    });
    const named = hosts.map((h, i) => ({
        ...h,
        name: h.name ?? `${ROLES[i % 10]}-${PLACES[Math.floor(i / 10) % 5]}-${String(Math.floor(i / 50) + 1).padStart(2, "0")}`,
        state: h.state ?? "online",
        ms: h.ms ?? RTT_MS[i % RTT_MS.length],
        usage: h.usage === undefined ? { cpu: (i * 37) % 71, memory: 20 + ((i * 23) % 58), disk: 30 + ((i * 13) % 45) } : h.usage,
    }));
    const node = (name?: string) => (name ? `n-${name}` : "server");
    const online = named.filter((h) => h.state === "online");
    return {
        generated_at: ago(0),
        project_id: "p",
        machines: named.map(({ name, state, usage }, i) => {
            const { os, ...system } = SYSTEMS[i % SYSTEMS.length];
            return {
                host_id: hostID(name),
                project_id: "p",
                hostname: name,
                online: state === "online",
                approval_status: state === "pending" ? "pending" : "approved",
                os,
                fingerprint: name,
                first_seen_at: ago(864_000),
                last_seen_at: ago(state === "offline" ? 7200 * (i + 1) : 5),
                sys_info: { ...system, kernel_version: "6.12.1", mem_total_bytes: 16 * 1024 ** 3 },
                sessions: [],
                ...(state === "online" && usage && { usage: { at: Math.floor(Date.now() / 1000), ...usage, disk_mount: "/var/lib" } }),
            };
        }),
        mesh_nodes: [
            { node_id: "server", kind: "self" },
            ...online.map(({ name }) => ({ node_id: node(name), kind: "agent", host_id: hostID(name) })),
        ],
        links: [
            ...online.map((h) => link(node(h.through), node(h.name), true, h.ms)),
            ...also.map(([a, b, ms]) => link(node(a), node(b), true, ms)),
        ],
    };
}

/** That many hosts directly at the server, one in seventeen offline. */
export const topology = (hosts: number) =>
    topologyOf(Array.from({ length: hosts }, (_, i) => ({ state: i % 17 === 3 ? "offline" : "online" })));

/** Hosts behind others, up to two deep, one of them with two ways to go. */
export const relayedTopology = () =>
    topologyOf(
        [
            { name: "gw-fra-01", ms: 6 },
            { name: "gw-sin-01", ms: 210 },
            { name: "web-fra-01", ms: 9 },
            { name: "db-fra-01", through: "gw-fra-01", ms: 1 },
            { name: "db-fra-02", through: "gw-fra-01", ms: 1 },
            { name: "plc-fra-01", through: "db-fra-01", ms: 3 },
            { name: "files-sin-01", through: "gw-sin-01", ms: 2 },
            { name: "cam-sin-01", through: "gw-sin-01", ms: 14 },
            { name: "mail-ams-01", state: "offline" },
            { name: "laptop-anna", state: "pending" },
        ],
        [["web-fra-01", "db-fra-02", 2]],
    );

/** The same, once gw-sin-01 is much slower than it was when its line began. */
export function slowTopology() {
    const all = relayedTopology();
    const line = all.links.find((l) => l.b === "n-gw-sin-01")!;
    const links = all.links.filter((l) => l.a === "server" || l !== line).filter((l) => l.b.startsWith("n-")).map((l) => {
        const host_id = hostID(l.b.slice(2));
        const via = l.a === "server" ? {} : { via: hostID(l.a.slice(2)) };
        return { host_id, way: l.a === "server" ? "direct" : "host", ...via, start: ago(864_000), rtt_ms: l === line ? 45 : (l.rtt_ns ?? 0) / 1e6 };
    });
    line.rtt_ns = 380e6;
    // By its place in the list it would be a Mac.
    Object.assign(all.machines.find((m) => m.hostname === "plc-fra-01")!, { os: "linux", sys_info: { ...all.machines[1]!.sys_info } });
    for (const l of all.links) if (l.a === line.b) l.rtt_ns = 382e6;
    return { now: all, history: { from: ago(86_400), to: ago(0), links, networks: {} } };
}

/** What goes over the connections of these hosts, in KiB a second. */
export const trafficOf = (toHost: Record<string, number>) => ({
    known: true,
    links: Object.entries(toHost).map(([name, kib]) => ({ node_id: `n-${name}`, to_host: kib * 1024, from_host: 2048 })),
});
