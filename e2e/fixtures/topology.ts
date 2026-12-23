// A mesh in which every host has a link to the server, and one in ten a
// link to another host.
export function topology(hosts: number) {
    const at = new Date().toISOString();
    const link = (a: string, b: string) => ({ a, b, up: true, rtt_ns: 2e7, bytes_in: 0, bytes_out: 0, msgs_in: 0, msgs_out: 0 });
    const n = Array.from({ length: hosts }, (_, i) => i);
    return {
        generated_at: at,
        project_id: "p",
        mesh_enabled: true,
        machines: n.map((i) => ({
            host_id: `host-node-${i}`,
            project_id: "p",
            hostname: `node-${String(i).padStart(4, "0")}`,
            os: "linux",
            fingerprint: `f${i}`,
            first_seen_at: at,
            last_seen_at: at,
            sessions: [{ id: `s-${i}`, user: "root", connected_at: at, active: true }],
        })),
        mesh_nodes: [{ node_id: "server", kind: "self" }, ...n.map((i) => ({ node_id: `n-${i}`, kind: "agent", host_id: `host-node-${i}` }))],
        links: [...n.map((i) => link("server", `n-${i}`)), ...n.filter((i) => i % 10 === 1).map((i) => link(`n-${i - 1}`, `n-${i}`))],
    };
}
