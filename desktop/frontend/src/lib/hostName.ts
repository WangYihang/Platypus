import type { Host } from "./api";

// hostName is what a host is called everywhere: its alias, else its
// hostname, else the start of an id.
export function hostName(h: Partial<Pick<Host, "primary_alias" | "hostname" | "machine_id" | "id">>): string {
    return h.primary_alias || h.hostname || h.machine_id?.slice(0, 8) || h.id?.slice(0, 8) || "unknown";
}
