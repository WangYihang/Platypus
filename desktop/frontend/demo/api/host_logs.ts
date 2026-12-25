import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { hash } from "../world/random";
import { ago, HOUR } from "../world/time";
import { HOST, type Routes, hostOf } from "./server";

// What the plugins of a host told the server. The audit of the configuration
// is the one that meets files it may not read or that are too large for it.
const AUDIT = "com.platypus.sys-config-audit";
const AT = ["/etc/ssl/private/site.key", "/srv/app/shared/.env", "/var/lib/app/config.json"];

function entriesOf(h: Host): api.Entry[] {
    if (h.os !== "linux") return [];
    return AT.slice(0, Math.floor(hash(h.seed, 81) * (AT.length + 1))).map((path, i) => ({
        time: new Date(ago((20 - i * 6) * HOUR) * 1000).toISOString(),
        level: "warn",
        source: "plugin",
        plugin: AUDIT,
        message: `fs_read ${path}: capability_denied: path_not_in_allowlist`,
    }));
}

function logs(h: Host, query: URLSearchParams): api.HostLogsResponse {
    const all = entriesOf(h);
    const [plugin, source] = [query.get("plugin"), query.get("source")];
    const entries = all.filter((e) => (!plugin || e.plugin === plugin) && (!source || e.source === source));
    return {
        entries: entries.slice(-Number(query.get("limit") ?? 200)),
        counts: all.length > 0 ? { [AUDIT]: all.length } : {},
        since: new Date(ago(30 * HOUR) * 1000).toISOString(),
        forwarding: { level: "warn", streaming: h.online, supported: true },
    };
}

export const hostLogRoutes: Routes = {
    [`GET ${HOST}/logs`]: (c) => logs(hostOf(c), c.query),
};
