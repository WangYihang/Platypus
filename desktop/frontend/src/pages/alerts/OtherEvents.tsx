import CheckboxLabel from "@/components/CheckboxLabel";
import type { ChannelEvent } from "@/lib/api";

import Fold from "./Fold";
import { CHANNEL_EVENTS, SERVER_DISK_LOW, eventLabel } from "./kinds";
import { useT } from "@/i18n";

/** OtherEvents are those a channel is told of beside alerts and hosts going on and off. */
export default function OtherEvents({ ofServer, chosen, onChange }: { ofServer: boolean; chosen: readonly ChannelEvent[]; onChange: (events: readonly ChannelEvent[]) => void }) {
    const t = useT();
    return (
        <Fold title={t("alerts:channel.otherEvents")} on={chosen.map(eventLabel)} none={t("alerts:channel.noOtherEvents")}>
            <div className="grid gap-1 sm:grid-cols-2">
                {CHANNEL_EVENTS.filter((event) => ofServer || event !== SERVER_DISK_LOW).map((event) => (
                    <CheckboxLabel key={event} checked={chosen.includes(event)} onChange={(on) => onChange(on ? [...chosen, event] : chosen.filter((e) => e !== event))}>
                        {eventLabel(event)}
                    </CheckboxLabel>
                ))}
            </div>
            <p className="text-text-muted">{t("alerts:channel.otherEventsHint")}</p>
        </Fold>
    );
}
