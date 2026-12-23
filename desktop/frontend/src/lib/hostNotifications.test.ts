// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// Capture the /notify subscriber so we can drive host.online events
// without a WebSocket.
const anyListeners = new Map<string, Set<(ev: { serverId: string; data: unknown }) => void>>();
vi.mock("./notify", () => ({
    NotifyEvent: { HostOnline: "host.online" },
    onNotifyAny: vi.fn((type: string, fn: (ev: { serverId: string; data: unknown }) => void) => {
        let set = anyListeners.get(type);
        if (!set) {
            set = new Set();
            anyListeners.set(type, set);
        }
        set.add(fn);
        return () => set?.delete(fn);
    }),
}));

import {
    formatHostOnlineNotification,
    notificationAvailability,
    requestNotificationPermission,
    showHostOnlineNotification,
    startHostOnlineNotifications,
} from "./hostNotifications";
import type { HostOnlinePayload } from "./notify";
import { writePreference } from "./preferences";
import { nth } from "@/lib/list";

const created: FakeNotification[] = [];

class FakeNotification {
    static permission: NotificationPermission = "default";
    static requestPermission = vi.fn(async (): Promise<NotificationPermission> => {
        FakeNotification.permission = "granted";
        return "granted";
    });

    onclick: (() => void) | null = null;
    close = vi.fn();

    constructor(
        public title: string,
        public options?: NotificationOptions,
    ) {
        created.push(this);
    }
}

function emitHostOnline(data: unknown) {
    for (const fn of anyListeners.get("host.online") ?? []) {
        fn({ serverId: "srv-1", data });
    }
}

const baseHost: HostOnlinePayload = {
    project_id: "p1",
    host_id: "h1",
    hostname: "alpha",
    platform: "ubuntu",
    platform_version: "24.04",
    arch: "amd64",
    current_user: "root",
    primary_ip: "192.168.1.10",
    primary_ip_info: {
        ip: "192.168.1.10",
        version: 4,
        is_private: true,
    },
    egress_ip: "198.51.100.20",
    public_ipv4: "203.0.113.8",
    public_ipv4_info: {
        ip: "203.0.113.8",
        version: 4,
        country: "中国",
        province: "浙江",
        city: "杭州",
        isp: "China Unicom",
    },
};

beforeEach(() => {
    created.length = 0;
    anyListeners.clear();
    localStorage.clear();
    FakeNotification.permission = "default";
    FakeNotification.requestPermission.mockClear();
    vi.stubGlobal("Notification", FakeNotification);
    vi.spyOn(window, "focus").mockImplementation(() => {});
});

afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
    localStorage.clear();
});

describe("host online notification formatting", () => {
    it("includes hostname, OS, user, IPs, and geo attribution", () => {
        const content = formatHostOnlineNotification(baseHost);
        expect(content.title).toBe("Host online: alpha");
        expect(content.tag).toBe("platypus-host-online:p1:h1");
        expect(content.body.split("\n")).toEqual([
            "OS: ubuntu 24.04 (amd64)",
            "User: root",
            "IP: 192.168.1.10 (private) · Public: 203.0.113.8",
            "Location: 中国 · 浙江 · 杭州 · China Unicom",
        ]);
    });

    it("does not call a private address public", () => {
        const content = formatHostOnlineNotification({
            project_id: "p1",
            host_id: "h3",
            primary_ip: "10.0.0.4",
            egress_ip: "10.0.0.1",
            egress_ip_info: { ip: "10.0.0.1", is_private: true },
        });
        expect(content.body).toBe("IP: 10.0.0.4");
    });

    it("falls back gracefully when optional details are missing", () => {
        const content = formatHostOnlineNotification({
            project_id: "p1",
            host_id: "h2",
            primary_ip: "10.0.0.4",
        });
        expect(content.title).toBe("Host online: 10.0.0.4");
        expect(content.body).toBe("IP: 10.0.0.4");
    });
});

describe("browser notification permission and display", () => {
    it("reports unsupported when the Notification API is absent", () => {
        vi.unstubAllGlobals();
        vi.stubGlobal("Notification", undefined);
        expect(notificationAvailability()).toBe("unsupported");
    });

    it("requests permission only when it is still default", async () => {
        expect(notificationAvailability()).toBe("default");
        await expect(requestNotificationPermission()).resolves.toBe("granted");
        expect(FakeNotification.requestPermission).toHaveBeenCalledTimes(1);

        await requestNotificationPermission();
        expect(FakeNotification.requestPermission).toHaveBeenCalledTimes(1);
    });

    it("does nothing when the preference is off", () => {
        vi.stubGlobal("Notification", FakeNotification);
        FakeNotification.permission = "granted";
        expect(showHostOnlineNotification(baseHost)).toBe(false);
        expect(created).toHaveLength(0);
    });

    it("shows a notification when enabled and permission is granted", () => {
        vi.stubGlobal("Notification", FakeNotification);
        FakeNotification.permission = "granted";
        writePreference("notifications.hostOnline", true);

        expect(showHostOnlineNotification(baseHost)).toBe(true);
        expect(created).toHaveLength(1);
        expect(created[0]?.title).toBe("Host online: alpha");
        expect(created[0]?.options?.body).toContain("User: root");
        expect(created[0]?.options?.tag).toBe("platypus-host-online:p1:h1");

        nth(created, 0).onclick?.();
        expect(window.focus).toHaveBeenCalled();
        expect(created[0]?.close).toHaveBeenCalled();
    });

    it("skips notifications when permission is not granted", () => {
        vi.stubGlobal("Notification", FakeNotification);
        FakeNotification.permission = "denied";
        writePreference("notifications.hostOnline", true);
        expect(showHostOnlineNotification(baseHost)).toBe(false);
        expect(created).toHaveLength(0);
    });

    it("wires host.online events to browser notifications", () => {
        vi.stubGlobal("Notification", FakeNotification);
        FakeNotification.permission = "granted";
        writePreference("notifications.hostOnline", true);

        const stop = startHostOnlineNotifications();
        emitHostOnline(baseHost);
        expect(created).toHaveLength(1);
        emitHostOnline({ project_id: "p1" }); // malformed: no host_id
        expect(created).toHaveLength(1);
        stop();
        emitHostOnline(baseHost);
        expect(created).toHaveLength(1);
    });
});
