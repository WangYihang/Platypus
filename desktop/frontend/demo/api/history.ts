import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { PROJECT } from "../world/world";
import { chosenHosts, has, lets, page, within } from "./pages";
import { HOST, P, type Routes, hostOf } from "./server";

/** What the files of the shells have, the newest first. */
export function typedOn(h: Host): api.HistoryMatch[] {
    return ["root", "ada", "deploy"].flatMap((username) =>
        h.typed(username).map(({ at, command }, i): api.HistoryMatch => ({
            id: `command-${h.facts.name}-${username}-${i}`, project_id: PROJECT, host_id: h.id, hostname: h.facts.name, command, username, shell: "bash", source_path: `${username === "root" ? "/root" : `/home/${username}`}/.bash_history`,
            entry_index: i, line_no: 2 * i + 2, occurred_at_unix: at, first_seen_at_unix: at + 1700, last_seen_at_unix: h.lastSeen() - 30,
        })),
    ).sort((a, b) => b.occurred_at_unix! - a.occurred_at_unix!);
}

function search(hosts: Host[], query: URLSearchParams): api.HistorySearchResult {
    const found = hosts.flatMap(typedOn).filter((e) => has(query, e.command) && lets(query, "user", e.username) && lets(query, "shell", e.shell) && within(query, e.occurred_at_unix!)).sort((a, b) => b.occurred_at_unix! - a.occurred_at_unix!);
    const { items, ...more } = page(found, query);
    return { entries: items, ...more, limit: Number(query.get("limit")) || 50, offset: Number(query.get("offset")) || 0, redaction: "none" };
}

export const historyRoutes: Routes = {
    [`GET ${HOST}/command-history`]: (c) => search([hostOf(c)], c.query),
    [`POST ${HOST}/command-history/refresh`]: (c) => ({ recorded: typedOn(hostOf(c)).length }),
    [`GET ${P}/inventory/command-history/search`]: ({ query }) => search(chosenHosts(query), query),
};
