import CheckboxLabel from "@/components/CheckboxLabel";
import type { ChannelEvent } from "@/lib/api";

import { eventLabel } from "./kinds";

export interface EventsProps {
    chosen: readonly ChannelEvent[];
    onChange: (events: readonly ChannelEvent[]) => void;
}

/** EventBoxes has a box for each of these events; the others that are chosen stay. */
export default function EventBoxes({ of, chosen, onChange }: EventsProps & { of: readonly ChannelEvent[] }) {
    return (
        <div className="grid gap-1 sm:grid-cols-2">
            {of.map((event) => (
                <CheckboxLabel key={event} checked={chosen.includes(event)} onChange={(on) => onChange(on ? [...chosen, event] : chosen.filter((e) => e !== event))}>
                    {eventLabel(event)}
                </CheckboxLabel>
            ))}
        </div>
    );
}
