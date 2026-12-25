import type * as api from "@/lib/api/schema.gen";

import { world } from "../world/current";
import { MINUTE, ago, iso, now } from "../world/time";
import { fleet, hostByID, perProject } from "../world/world";
import { lets } from "./pages";
import { type Call, P, type Routes, notFound } from "./server";

const named = (name: string) => fleet.find((h) => h.facts.name === name)!;

const policies = perProject(({ tunnel }): api.TunnelPolicyResponse => ({ enabled: true, server_enabled: true, targets: tunnel.targets.map(([host, port]) => ({ target: `${named(host).facts.ip}:${port}`, metadata: false })) }));

/** Somebody looks at a database from the office. */
const tunnelsIn = perProject(({ tunnel: { open } }): api.TunnelResponse[] => {
    if (!open) return [];
    const through = named(open.through);
    return [{ id: "tunnel-1", host_id: through.id, hostname: through.facts.name, mode: "ports", user_id: open.who.id, username: open.who.name, started_at: iso(Math.max(ago(47 * MINUTE + 12), world.clock.workday(1, "09:00:00"))) }];
});

/** Who works on a host now: of what others do, the demo has only tunnels. */
const work = ({ at, query }: Call): api.HostWorkList => ({
    truncated: false,
    work: tunnelsIn(at.project).filter((t) => lets(query, "host_id", t.host_id)).map((t) => ({ id: t.id, host_id: t.host_id, kind: "tunnel", automatic: false, mine: t.user_id === world.visitor.id, started_at_ms: Date.parse(t.started_at), user_id: t.user_id, username: t.username })),
});

export const tunnelRoutes: Routes = {
    [`GET ${P}/host_work`]: work,
    [`GET ${P}/tunnels`]: ({ at }) => ({ tunnels: tunnelsIn(at.project) }),
    [`GET ${P}/tunnel_policy`]: ({ at }) => policies(at.project),
    [`PUT ${P}/tunnel_policy`]: async (c) => {
        const { enabled, targets } = await c.json<{ enabled: boolean; targets: string[] }>();
        return Object.assign(policies(c.at.project), { enabled, targets: targets.map((target) => ({ target, metadata: target.startsWith("169.254.") })) });
    },
    // The code is for the command line, and that has no server to go to.
    [`POST ${P}/tunnels`]: async (c): Promise<api.OpenTunnelResponse> => {
        const { host } = await c.json<{ host: string }>();
        if (!hostByID(host)) throw notFound("host");
        return { id: "tunnel-demo", code: "only-in-the-demo", expires_at: iso(now() + MINUTE) };
    },
    [`DELETE ${P}/tunnels/:tunnel`]: ({ at }) => {
        const tunnels = tunnelsIn(at.project);
        const i = tunnels.findIndex((t) => t.id === at.tunnel);
        if (i < 0) throw notFound("tunnel");
        tunnels.splice(i, 1);
        return undefined;
    },
};
