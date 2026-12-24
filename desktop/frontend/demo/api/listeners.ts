import type * as api from "@/lib/api/schema.gen";

import type { Host, Port } from "../world/host";

function listener(port: Port, owner: api.ListenerOwner): api.InventoryListener {
    const address = port.local ? "127.0.0.1" : "0.0.0.0";
    return { protocol: port.protocol ?? "tcp", family: "ipv4", address, port: port.port, exposure: port.local ? "loopback" : "any", user: owner.user, processes: 1, owners: [owner] };
}

/** The ports that somebody waits on, with the process: also for ss. */
export function listeners(h: Host): api.InventoryListener[] {
    const running = h.processes();
    const owner = (pid?: number): api.ListenerOwner => {
        const p = running.find((r) => r.pid === pid)!;
        return { pid: p.pid, ppid: p.ppid, name: p.name, user: p.user, command: p.command, exe: p.command.split(" ")[0] };
    };
    const ofServices = h.services.filter((s) => s.pid).flatMap((s) => (s.ports ?? []).map((p) => listener(p, { ...owner(s.pid), unit: s.name })));
    const ofContainers = h.containers.flatMap((c) =>
        c.pid && c.port ? [listener({ port: c.port.host, local: true }, { ...owner(c.pid), container_id: h.containerID(c), container_name: c.name })] : [],
    );
    return [...ofServices, ...ofContainers].sort((a, b) => a.port - b.port);
}
