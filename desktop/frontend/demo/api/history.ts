import type * as api from "@/lib/api/schema.gen";

import { logins } from "../world/accounts";
import type { Host } from "../world/host";
import { outside } from "../world/paths";
import { chosenHosts, has, lets, page, within } from "./pages";
import { HOST, P, type Routes, hostOf } from "./server";

export const SHELLS: Record<Host["os"], string> = { linux: "bash", darwin: "zsh", windows: "powershell" };

/** PowerShell keeps no times: then it is when the entry was found. */
const seen = (e: api.HistoryMatch) => e.occurred_at_unix ?? e.first_seen_at_unix;
const newest = (a: api.HistoryMatch, b: api.HistoryMatch) => seen(b) - seen(a);

/** What the files of the shells have, the newest first. */
export function typedOn(h: Host): api.HistoryMatch[] {
    return [h.kind.user, ...(h.linux ? logins() : [])].flatMap((username) =>
        h.typed(username).map(({ at, command }, i): api.HistoryMatch => ({
            id: `command-${h.facts.name}-${username}-${i}`, project_id: h.project.id, host_id: h.id, hostname: h.facts.name, command, username, shell: SHELLS[h.os], source_path: outside(`${h.kind.home(username)}/${h.kind.history}`),
            entry_index: i, line_no: h.linux ? 2 * i + 2 : i + 1, ...(h.os !== "windows" && { occurred_at_unix: at }), first_seen_at_unix: at + 1700, last_seen_at_unix: h.lastSeen() - 30,
        })),
    ).sort(newest);
}

function search(hosts: Host[], query: URLSearchParams): api.HistorySearchResult {
    const found = hosts.flatMap(typedOn).filter((e) => has(query, e.command) && lets(query, "user", e.username) && lets(query, "shell", e.shell) && within(query, seen(e))).sort(newest);
    const { items, ...more } = page(found, query);
    return { entries: items, ...more, limit: Number(query.get("limit")) || 50, offset: Number(query.get("offset")) || 0, redaction: "none" };
}

export const historyRoutes: Routes = {
    [`GET ${HOST}/command-history`]: (c) => search([hostOf(c)], c.query),
    [`POST ${HOST}/command-history/refresh`]: (c) => ({ recorded: typedOn(hostOf(c)).length }),
    [`GET ${P}/inventory/command-history/search`]: (c) => search(chosenHosts(c), c.query),
};
