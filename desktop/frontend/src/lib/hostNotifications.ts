// Browser desktop notifications for live host-online events (phase 1).
//
// Everything here rides the existing authenticated /notify WebSocket,
// so notifications only arrive while a Platypus tab is open. Background
// delivery with the browser closed is tracked separately (Web Push +
// service worker).

import i18n from "../i18n";
import { ipAttribution, publicAddress } from "./ipinfo";
import {
    NotifyEvent,
    onNotifyAny,
    type HostOnlinePayload,
} from "./notify";
import { readPreference } from "./preferences";

export type NotificationAvailability = NotificationPermission | "unsupported";

export function notificationAvailability(): NotificationAvailability {
    if (typeof window === "undefined" || typeof Notification === "undefined") {
        return "unsupported";
    }
    return Notification.permission;
}

// requestNotificationPermission must be called from a user gesture (the
// Preferences toggle). Returns the resulting permission, or "unsupported"
// when the browser has no Notification API / the request throws.
export async function requestNotificationPermission(): Promise<NotificationAvailability> {
    if (notificationAvailability() === "unsupported") return "unsupported";
    if (Notification.permission !== "default") return Notification.permission;
    try {
        return await Notification.requestPermission();
    } catch {
        return Notification.permission;
    }
}

export function showBrowserNotification(
    title: string,
    options: NotificationOptions = {},
): boolean {
    if (notificationAvailability() !== "granted") return false;
    try {
        const n = new Notification(title, options);
        n.onclick = () => {
            try {
                window.focus();
            } catch {
                // Some embedded webviews disallow focus(); ignore.
            }
            n.close();
        };
        return true;
    } catch {
        return false;
    }
}

function hostDisplayName(h: HostOnlinePayload): string {
    const name = h.hostname || h.primary_alias || h.primary_ip || h.host_id;
    return name.trim() || "host";
}

function hostOSLabel(h: HostOnlinePayload): string {
    const base = h.platform
        ? `${h.platform}${h.platform_version ? ` ${h.platform_version}` : ""}`
        : h.os || "";
    if (base && h.arch) return `${base} (${h.arch})`;
    return base || h.arch || "";
}

// hostGeoLine is where the host is, by its public address or else its
// primary one.
function hostGeoLine(h: HostOnlinePayload): string {
    return ipAttribution(publicAddress(h)?.info).text || ipAttribution(h.primary_ip_info).text;
}

function hostIPLine(h: HostOnlinePayload): string {
    const primary = h.primary_ip || "";
    const pub = publicAddress(h)?.ip;
    const parts: string[] = [];
    if (primary) {
        const info = h.primary_ip_info;
        const badge = info?.is_loopback
            ? i18n.t("hostOnline.ipLoopback", { ns: "notifications" })
            : info?.is_private
              ? i18n.t("hostOnline.ipPrivate", { ns: "notifications" })
              : "";
        parts.push(badge ? `${primary} (${badge})` : primary);
    }
    if (pub && pub !== primary) {
        parts.push(
            `${i18n.t("hostOnline.publicIp", { ns: "notifications" })}: ${pub}`,
        );
    }
    return parts.join(" · ");
}

export interface HostNotificationContent {
    title: string;
    body: string;
    tag: string;
}

export function formatHostOnlineNotification(
    h: HostOnlinePayload,
): HostNotificationContent {
    const label = (key: string, value: string) =>
        value
            ? `${i18n.t(`hostOnline.${key}`, { ns: "notifications" })}: ${value}`
            : "";

    const lines = [
        label("os", hostOSLabel(h)),
        label("user", h.current_user || ""),
        label("ip", hostIPLine(h)),
        label("location", hostGeoLine(h)),
    ].filter(Boolean);

    return {
        title: i18n.t("hostOnline.title", {
            ns: "notifications",
            host: hostDisplayName(h),
        }),
        body: lines.join("\n"),
        tag: `platypus-host-online:${h.project_id}:${h.host_id}`,
    };
}

export function showHostOnlineNotification(h: HostOnlinePayload): boolean {
    if (!readPreference("notifications.hostOnline")) return false;
    const content = formatHostOnlineNotification(h);
    return showBrowserNotification(content.title, {
        body: content.body,
        tag: content.tag,
    });
}

export function showTestNotification(): boolean {
    return showBrowserNotification(
        i18n.t("hostOnline.testTitle", { ns: "notifications" }),
        {
            body: i18n.t("hostOnline.testBody", { ns: "notifications" }),
            tag: "platypus-test",
        },
    );
}

// startHostOnlineNotifications listens across the notify pool. It is
// mounted by ProjectShell (authenticated chrome) and returns an
// unsubscribe function for effect cleanup.
export function startHostOnlineNotifications(): () => void {
    return onNotifyAny(NotifyEvent.HostOnline, (ev) => {
        const payload = ev.data as HostOnlinePayload | null;
        if (!payload || typeof payload !== "object") return;
        if (typeof payload.host_id !== "string" || payload.host_id === "") return;
        showHostOnlineNotification(payload);
    });
}
