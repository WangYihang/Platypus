import { type TextKey, t } from "@/i18n";
import { reasonText } from "@/lib/detailText";
import { endedBy } from "@/lib/terminalClose";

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

// Why Windows did not let the user in (internal/rdp/handshake.go).
const REFUSALS: Record<string, TextKey> = {
    wrong_password: "desktop:refused.wrong_password",
    locked: "desktop:refused.locked",
    password_must_change: "desktop:refused.password_must_change",
    disabled: "desktop:refused.disabled",
    not_allowed: "desktop:refused.not_allowed",
};

// Why Windows ended the desktop (internal/rdp/end.go).
const WINDOWS_ENDS: Record<string, TextKey> = {
    disconnected_by_admin: "desktop:windows.disconnected_by_admin",
    signed_out_by_admin: "desktop:windows.signed_out_by_admin",
    idle: "desktop:windows.idle",
    time_over: "desktop:windows.time_over",
    taken_over: "desktop:windows.taken_over",
    disconnected: "desktop:windows.disconnected",
    signed_out: "desktop:windows.signed_out",
    shutdown: "desktop:windows.shutdown",
    restart: "desktop:windows.restart",
    screen_locked: "desktop:windows.screen_locked",
};

/** Whether the host or its agent went away, for which somebody may be the cause. */
export const hostWentAway = (reason: string) => /^(link_lost|agent_reconnected|desktop_closed: (shutdown|restart))\b/.test(reason);

/** What to tell about a desktop whose WebSocket closed with this reason, after it was open or before. */
export function endText(reason: string, wasOpen: boolean, protocol = ""): string {
    const name = endedBy(reason);
    if (name !== undefined) return t("desktop:end.ended_by", { name });
    const at = reason.indexOf(": ");
    const kind = at < 0 ? reason : reason.slice(0, at);
    if (!Object.hasOwn(ENDS, kind)) return t(wasOpen ? "desktop:end.lost" : "desktop:end.cut");
    const text = at < 0 ? "" : reason.slice(at + 2);
    if (kind === "desktop_refused" && Object.hasOwn(REFUSALS, text)) return t(REFUSALS[text]!);
    if (kind === "desktop_closed" && text) {
        return Object.hasOwn(WINDOWS_ENDS, text) ? t(WINDOWS_ENDS[text]!) : t("desktop:windows.other", { number: text });
    }
    if (kind === "desktop_unreachable" && protocol === "rdp") return t("desktop:end.unreachableRdp", { text: reasonText(text) });
    return t(ENDS[kind]!, { text: reasonText(text) });
}
