import type { ServerChannel } from "@/lib/api";

import { alertsFrom, eventLabel } from "./kinds";
import { useT } from "@/i18n";

// TellsOf is what a channel is told of beside the alerts of rules, behind
// where it sends to.
export default function TellsOf({ channel: { least_severity, host_events, events } }: { channel: Pick<ServerChannel, "least_severity" | "host_events" | "events"> }) {
    const t = useT();
    return (
        <span className="text-text-secondary">
            {least_severity && <> · {alertsFrom(least_severity)}</>}
            {host_events && <> · {t("alerts:channels.hostEvents")}</>}
            {events.length > 0 && (
                <span title={events.map((e) => eventLabel(e)).join("\n")}>
                    {" "}
                    · {t("alerts:message.events", { count: events.length })}
                </span>
            )}
        </span>
    );
}
