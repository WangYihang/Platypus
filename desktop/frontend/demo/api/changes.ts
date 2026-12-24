import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { DEPLOYED, DEPLOYED_API, DISK_FAILED, NEW_VERSION, OLD_VERSION, PASSWORDS_ALLOWED, RAID } from "../world/story";
import { HOUR } from "../world/time";
import { chosenHosts, has, lets, page, within } from "./pages";
import { HOST, P, type Routes, hostOf } from "./server";

type Change = api.InventoryChangeView;

/** What two collections found different, as far as the story has it. */
export function inventoryChanges(h: Host): Change[] {
    const change = (at: number, more: Pick<Change, "kind" | "title" | "item" | "fields"> & Partial<Change>): Change => {
        const seen = at + 600 + ((h.seed * 733) % 2400);
        return { id: `change-${h.facts.name}-${at}-${more.place ?? ""}`, host_id: h.id, hostname: h.facts.name, change: "changed", severity: "info", seen_at_unix: seen, after_at_unix: seen - HOUR, ...more };
    };
    const deployed = (names: string[], at: number) =>
        names.map((name) => change(at, {
            kind: "containers", item: "container", place: name, title: `Container ${name} (docker)`, host_time_unix: at + 33,
            fields: [{ field: "image", before: `registry.example.com/shop/${name === "shop" ? "web" : name}:${OLD_VERSION}`, after: `registry.example.com/shop/${name === "shop" ? "web" : name}:${NEW_VERSION}` }],
        }));
    switch (h.facts.name) {
        case "web-01":
            return deployed(["shop"], DEPLOYED);
        case "api-01":
            return deployed(["orders", "stock", "worker"], DEPLOYED_API);
        case "mail-01":
            return [change(PASSWORDS_ALLOWED, { kind: "ssh_audit", item: "setting", place: "/etc/ssh/sshd_config", title: "sshd setting passwordauthentication", severity: "medium", fields: [{ field: "value", before: "no", after: "yes" }] })];
        case "db-02":
            return [change(DISK_FAILED, { kind: "hardware", item: "raid", place: RAID, title: `RAID ${RAID}`, severity: "high", fields: [{ field: "missing", before: "0", after: "1" }] })];
        default:
            return [];
    }
}

const newest = (a: Change, b: Change) => b.seen_at_unix - a.seen_at_unix;
const search = (all: Change[], query: URLSearchParams) => {
    const { items, next_cursor } = page(all.filter((c) => has(query, c.title, c.place, c.hostname) && lets(query, "kind", c.kind) && lets(query, "change", c.change) && lets(query, "severity", c.severity) && within(query, c.seen_at_unix)).sort(newest), query);
    return { changes: items, next_cursor, redaction: "none" as const };
};

export const changeRoutes: Routes = {
    [`GET ${HOST}/inventory/changes`]: (c): api.HostInventoryChanges => ({ host_id: hostOf(c).id, since_unix: {}, ...search(inventoryChanges(hostOf(c)), c.query) }),
    [`GET ${P}/inventory/changes`]: ({ query }): api.InventoryChanges => search(chosenHosts(query).flatMap(inventoryChanges), query),
};
