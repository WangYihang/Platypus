import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";

/** Whether a host has the tag "key" or "key=value". */
export const hasTag = (h: Host, tag: string) => h.tags.some((t) => t.key === tag || `${t.key}=${t.value}` === tag);

/** Whether a rule or a script with this scope is for the host. */
export const inScope = (h: Host, { tag, not_tag }: api.AlertScope) => (!tag || hasTag(h, tag)) && !(not_tag && hasTag(h, not_tag));
