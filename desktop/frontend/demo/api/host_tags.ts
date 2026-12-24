import type { Host } from "../world/host";

/** Whether a host has the tag "key" or "key=value". */
export const hasTag = (h: Host, tag: string) => h.tags.some((t) => t.key === tag || `${t.key}=${t.value}` === tag);
