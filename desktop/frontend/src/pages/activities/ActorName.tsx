import Mono from "@/components/Mono";
import type { ActivityItem } from "@/lib/api";

const UUID = /^[0-9a-f]{8}-[0-9a-f-]{27}$/i;

// ActorName is who did an event: a user, or the host of an agent. One that
// no longer exists has only its ID, shown short and in full on hover; the
// details of the event have it too.
export default function ActorName({ item }: { item: ActivityItem }) {
    const name = item.actor_name;
    if (!item.actor_user) return <span className="text-text-muted">{name}</span>;
    if (name !== item.actor_user || !UUID.test(name)) return name;
    return (
        <span title={name} className="text-text-secondary">
            <Mono>{name.slice(0, 8)}…</Mono>
        </span>
    );
}
