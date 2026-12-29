import CheckboxLabel from "@/components/CheckboxLabel";

import EventBoxes, { type EventsProps } from "./EventBoxes";
import Fold from "./Fold";
import type { Values } from "./MessageContent";
import { ACCOUNT_EVENTS, ADDRESSES, eventLabel } from "./kinds";
import { useT } from "@/i18n";

export interface AccountEventsProps extends EventsProps {
    values: Values;
    /** Not where the box for addresses is elsewhere, or there is none. */
    asksForAddresses: boolean;
    onSetting: (name: string, value: string | null) => void;
}

/** AccountEvents are those about accounts and rights, for a channel of the server. */
export default function AccountEvents({ values, asksForAddresses, onSetting, ...props }: AccountEventsProps) {
    const t = useT();
    const on = ACCOUNT_EVENTS.filter((event) => props.chosen.includes(event));
    const all = on.length === ACCOUNT_EVENTS.length;
    return (
        <Fold title={t("alerts:accounts.title")} on={all ? [t("alerts:accounts.all")] : on.map(eventLabel)} none={t("alerts:channel.noOtherEvents")}>
            <EventBoxes of={ACCOUNT_EVENTS} {...props} />
            {asksForAddresses && (
                <CheckboxLabel checked={!!values[ADDRESSES]} onChange={(on) => onSetting(ADDRESSES, on ? "true" : null)}>
                    {t("alerts:setting.addresses")}
                </CheckboxLabel>
            )}
            <p className="text-text-muted">{t("alerts:accounts.what")}</p>
            <p className="text-text-muted">{t("alerts:accounts.proxy")}</p>
        </Fold>
    );
}
