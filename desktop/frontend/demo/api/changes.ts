import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { RAID } from "../world/fleet";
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
    const { deployed, passwordsSince, hardware } = h.facts;
    const containers = (deployed?.containers ?? []).map((name) => {
        const [image] = h.containers.find((c) => c.name === name)!.image.split(":");
        return change(deployed!.at, { kind: "containers", item: "container", place: name, title: `Container ${name} (docker)`, host_time_unix: deployed!.at + 33, fields: [{ field: "image", before: `${image}:${deployed!.from}`, after: `${image}:${deployed!.to}` }] });
    });
    return [
        ...containers,
        ...(passwordsSince ? [change(passwordsSince, { kind: "ssh_audit", item: "setting", place: "/etc/ssh/sshd_config", title: "sshd setting passwordauthentication", severity: "medium", fields: [{ field: "value", before: "no", after: "yes" }] })] : []),
        ...(hardware?.diskFailed ? [change(hardware.diskFailed, { kind: "hardware", item: "raid", place: RAID, title: `RAID ${RAID}`, severity: "high", fields: [{ field: "missing", before: "0", after: "1" }] })] : []),
    ];
}

const newest = (a: Change, b: Change) => b.seen_at_unix - a.seen_at_unix;
const search = (all: Change[], query: URLSearchParams) => {
    const { items, next_cursor } = page(all.filter((c) => has(query, c.title, c.place, c.hostname) && lets(query, "kind", c.kind) && lets(query, "change", c.change) && lets(query, "severity", c.severity) && within(query, c.seen_at_unix)).sort(newest), query);
    return { changes: items, next_cursor, redaction: "none" as const };
};

export const changeRoutes: Routes = {
    [`GET ${HOST}/inventory/changes`]: (c): api.HostInventoryChanges => ({ host_id: hostOf(c).id, since_unix: {}, ...search(inventoryChanges(hostOf(c)), c.query) }),
    [`GET ${P}/inventory/changes`]: (c): api.InventoryChanges => search(chosenHosts(c).flatMap(inventoryChanges), c.query),
};
