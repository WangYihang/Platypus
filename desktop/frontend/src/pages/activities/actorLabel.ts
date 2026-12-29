import type { T } from "@/i18n";
import type { ActivityItem } from "@/lib/api";
import { personName } from "@/lib/personName";

/** The name of who did an event. The server and a caller without a name have a word; "system:command-line" and others say more as they are. */
export function actorLabel(t: T, { actor_type: type, actor_name: name }: Pick<ActivityItem, "actor_type" | "actor_name">): string {
    if (name === type && (type === "system" || type === "anonymous")) return t(`activities:actorType.${type}`);
    return personName(t, name);
}
