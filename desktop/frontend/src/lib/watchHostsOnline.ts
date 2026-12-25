import { withTexts } from "@/i18n";

import { NotifyEvent, type HostOnlinePayload, onNotifyAny } from "./notify";
import { readPreference } from "./preferences";
import { loadCode } from "./staleCode";

const notifications = withTexts(() => import("./hostNotifications"), "notifications");

/** Shows a notification of the browser when a host of any saved server comes
 *  online, if the user wants them. Returns what ends it. */
export const watchHostsOnline = (): (() => void) =>
    onNotifyAny(NotifyEvent.HostOnline, (ev) => {
        const payload = ev.data as HostOnlinePayload | null;
        if (typeof payload?.host_id !== "string" || payload.host_id === "") return;
        if (!readPreference("notifications.hostOnline")) return;
        // Without the code, after an update of the server, there is none.
        loadCode(notifications).then((n) => n.showHostOnlineNotification(payload), () => undefined);
    });
