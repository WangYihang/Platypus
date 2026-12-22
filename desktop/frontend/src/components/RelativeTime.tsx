import { absoluteTimestamp, fromNowPrecise } from "@/lib/time";
import { useTick } from "@/lib/useTick";

// RelativeTime shows a two-unit relative time ("1d 23h ago") with the
// full local + UTC timestamp on hover (#494). Pass `online` for a host
// whose heartbeat keeps it current, so it reads "just now" without
// depending on clock skew in last_seen_at. Renders a <time> element so
// the machine-readable instant travels in `dateTime`.
export default function RelativeTime({
    value,
    online,
    className,
}: {
    value: string | Date | null | undefined;
    online?: boolean;
    className?: string;
}) {
    useTick();
    const text = online ? "just now" : fromNowPrecise(value);
    const title = absoluteTimestamp(value);
    let iso: string | undefined;
    if (value) {
        const d = new Date(value);
        if (Number.isFinite(d.getTime())) iso = d.toISOString();
    }
    return (
        <time className={className} dateTime={iso} title={title}>
            {text}
        </time>
    );
}
