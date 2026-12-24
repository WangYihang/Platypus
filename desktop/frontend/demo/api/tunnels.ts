import type * as api from "@/lib/api/schema.gen";

import { workday } from "../world/clock";
import { BEN } from "../world/people";
import { MINUTE, ago, iso, now } from "../world/time";
import { fleet, hostByID } from "../world/world";
import { P, type Routes, notFound } from "./server";

const ip = (name: string) => fleet.find((h) => h.facts.name === name)!.facts.ip;

const policy: api.TunnelPolicyResponse = { enabled: true, server_enabled: true, targets: [`${ip("db-01")}:5432`, `${ip("metrics-01")}:9090`].map((target) => ({ target, metadata: false })) };

/** ben looks at the database of the shop from the office. */
const through = fleet.find((h) => h.facts.name === "api-01")!;
const tunnels: api.TunnelResponse[] = [{ id: "tunnel-1", host_id: through.id, hostname: through.facts.name, mode: "ports", user_id: BEN.id, username: BEN.name, started_at: iso(Math.max(ago(47 * MINUTE + 12), workday(1, "09:00:00"))) }];

export const tunnelRoutes: Routes = {
    [`GET ${P}/tunnels`]: () => ({ tunnels }),
    [`GET ${P}/tunnel_policy`]: () => policy,
    [`PUT ${P}/tunnel_policy`]: async (c) => {
        const { enabled, targets } = await c.json<{ enabled: boolean; targets: string[] }>();
        return Object.assign(policy, { enabled, targets: targets.map((target) => ({ target, metadata: target.startsWith("169.254.") })) });
    },
    // The code is for the command line, and that has no server to go to.
    [`POST ${P}/tunnels`]: async (c): Promise<api.OpenTunnelResponse> => {
        const { host } = await c.json<{ host: string }>();
        if (!hostByID(host)) throw notFound("host");
        return { id: "tunnel-demo", code: "only-in-the-demo", expires_at: iso(now() + MINUTE) };
    },
    [`DELETE ${P}/tunnels/:tunnel`]: ({ at }) => {
        const i = tunnels.findIndex((t) => t.id === at.tunnel);
        if (i < 0) throw notFound("tunnel");
        tunnels.splice(i, 1);
        return undefined;
    },
};
