import type * as api from "@/lib/api/schema.gen";

import { FileError, textOf } from "../world/files";
import type { Host } from "../world/host";
import { iso } from "../world/time";
import { fleet } from "../world/world";
import { P, type Routes } from "./server";

const MOST = 500; // entries of one host

/** What a host has in one log, the oldest first, or the code that says why there is none. */
function read(h: Host, { source, name = "" }: api.LogSearchBody): api.LogEntry[] | string {
    if (!h.linux) return "unsupported";
    if (source === "journal") {
        const unit = name.replace(/\.service$/, "");
        const lines = h.journal.filter((l) => !unit || l.unit.replace(/\.service$/, "") === unit);
        return lines.map((l) => ({ source: l.unit.replace(/\.service$/, ""), text: l.message, time: iso(l.at) }));
    }
    if (source === "container") {
        const found = h.containers.find((c) => c.name === name);
        return found ? (found.log ?? []).map((l) => ({ source: name, text: l.message, time: iso(l.at) })) : "no_container";
    }
    try {
        const lines = textOf(h.files.file(name)).split("\n").filter(Boolean);
        return lines.map((text) => {
            const time = /\d{4}-\d\d-\d\dT[\d:]{8}(Z|[+-]\d\d:\d\d)/.exec(text);
            return { source: name, text, ...(time && { time: new Date(time[0]).toISOString() }) };
        });
    } catch (e) {
        if (e instanceof FileError) return "no_file";
        throw e;
    }
}

function searchHost(h: Host, body: api.LogSearchBody): api.LogSearchHost {
    const about = { agent_id: h.agentID, host_id: h.id, hostname: h.facts.name, entries: [] };
    const lines = h.online ? read(h, body) : "offline";
    if (typeof lines === "string") return { ...about, state: "failed", code: lines };
    const [from, until, text] = [Date.parse(body.since), Date.parse(body.until), body.text.toLowerCase()];
    const inTime = ({ time }: api.LogEntry) => !time || (Date.parse(time) >= from && Date.parse(time) <= until);
    const found = lines.filter((l) => l.text.toLowerCase().includes(text) && inTime(l)).reverse();
    const cut = found.length > MOST;
    return { ...about, entries: found.slice(0, MOST), state: cut ? "partial" : "done", ...(cut && { stopped: "entries" as const }) };
}

export const logSearchRoutes: Routes = {
    [`POST ${P}/logs/search`]: async (c) => {
        const body = await c.json<api.LogSearchBody>();
        const hosts = fleet.filter((h) => body.agent_ids.includes(h.agentID)).map((h) => searchHost(h, body));
        const result = { hosts: hosts.length, entries: hosts.reduce((sum, h) => sum + h.entries.length, 0), masked_values: 0 };
        const events: api.LogSearchEvent[] = [...hosts.map((host) => ({ host })), { result }];
        return new Response(events.map((e) => `${JSON.stringify(e)}\n`).join(""), { headers: { "Content-Type": "application/x-ndjson" } });
    },
};
