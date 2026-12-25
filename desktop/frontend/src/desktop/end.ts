import { type TextKey, t } from "@/i18n";
import { reasonText } from "@/lib/detailText";

// The reasons that the server closes a desktop with (internal/operations/desktops.go).
// A text of the desktop may follow after ": ".
const ENDS: Record<string, TextKey> = {
    access_ended: "desktop:end.access_ended",
    turned_off: "desktop:end.turned_off",
    ended: "desktop:end.ended",
    link_lost: "desktop:end.link_lost",
    agent_reconnected: "desktop:end.agent_reconnected",
    connection_moved: "desktop:end.connection_moved",
    desktop_closed: "desktop:end.desktop_closed",
    desktop_unreachable: "desktop:end.desktop_unreachable",
    desktop_failed: "desktop:end.desktop_failed",
    desktop_unrecorded: "desktop:end.desktop_unrecorded",
    recording_changed: "desktop:end.recording_changed",
    desktop_refused: "desktop:end.desktop_refused",
};

/** What to tell about a desktop whose WebSocket closed with this reason. */
export function endText(reason: string): string {
    const at = reason.indexOf(": ");
    const kind = at < 0 ? reason : reason.slice(0, at);
    if (!Object.hasOwn(ENDS, kind)) return t("desktop:end.cut");
    return t(ENDS[kind]!, { text: at < 0 ? "" : reasonText(reason.slice(at + 2)) });
}
