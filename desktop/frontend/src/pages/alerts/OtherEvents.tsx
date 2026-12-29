import AccountEvents, { type AccountEventsProps } from "./AccountEvents";
import EventBoxes, { type EventsProps } from "./EventBoxes";
import Fold from "./Fold";
import { ACCOUNT_EVENTS, CHANNEL_EVENTS, SERVER_DISK_LOW, eventLabel } from "./kinds";
import { useT } from "@/i18n";

/** OtherEvents are those a channel is told of beside alerts and hosts going on and off. */
export default function OtherEvents({ ofServer, ...props }: AccountEventsProps & { ofServer: boolean }) {
    return (
        <>
            {ofServer && <AccountEvents {...props} />}
            <PlainEvents ofServer={ofServer} chosen={props.chosen} onChange={props.onChange} />
        </>
    );
}

function PlainEvents({ ofServer, ...of }: EventsProps & { ofServer: boolean }) {
    const t = useT();
    const on = of.chosen.filter((event) => !ACCOUNT_EVENTS.includes(event));
    return (
        <Fold title={t("alerts:channel.otherEvents")} on={on.map(eventLabel)} none={t("alerts:channel.noOtherEvents")}>
            <EventBoxes of={CHANNEL_EVENTS.filter((event) => ofServer || event !== SERVER_DISK_LOW)} {...of} />
            <p className="text-text-muted">{t("alerts:channel.otherEventsHint")}</p>
        </Fold>
    );
}
