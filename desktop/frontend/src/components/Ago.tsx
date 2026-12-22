import { fromNow } from "@/lib/time";
import { useTick } from "@/lib/useTick";

// Ago is roughly how long ago something was, "3 hours ago", and keeps up
// with the clock. RelativeTime says it exactly.
export default function Ago({ at }: { at: string | Date }) {
    useTick();
    return fromNow(at);
}
