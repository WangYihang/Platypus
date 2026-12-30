import { describe, expect, it } from "vitest";

import type { TimelineEvent, TimelineSource } from "@/lib/api";

import { hoursAround } from "./around";
import { countOf, entryTime, entryTitle, entryUsers, eventTime, fold, missingSources, reach, titleOf } from "./timeline";

// By the clock of the browser: the headings are its days.
const at = (h: number, m = 0, day = 9) => new Date(2026, 11, day, h, m).getTime() * 1000;
let n = 0;
const event = (source: TimelineEvent["source"], at_us: number, more: object): TimelineEvent => ({ source, at_us, time: "occurred", clock: "host", ...more });
const failed = (at_us: number, user: string, remote_ip = "198.51.100.7", count?: number) =>
    event("failed_logins", at_us, { login: { id: `f${n++}`, ts_us: at_us, kind: "login_failed", user, remote_ip, count, sources: [] } });
const link = (at_us: number, online: boolean) =>
    event("connections", at_us, { clock: "server", connection: { online, session: { id: `s${n++}`, remote_addr: "192.0.2.9:4000" } } });
const command = (at_us: number, text: string, username = "root") => event("commands", at_us, { command: { id: `c${n++}`, command: text, username } });

describe("what was done with Platypus", () => {
    const did = (action: string, more: object = {}) => event("platypus", at(9), { activity: { id: n++, action, outcome: "success", actor_type: "user", actor_name: "zhao", ...more } });

    it("is said in words, with what it was done to, and how it ended unless well", () => {
        expect(titleOf(did("shell.open"))).toBe("Open terminal");
        expect(titleOf(did("host.approve", { target_label: "8d8cfd25" }))).toBe("Approve host");
        expect(titleOf(did("download.file", { target_label: "/etc/hosts" }))).toBe("Download file /etc/hosts");
        expect(titleOf(did("file.delete", { meta: { path: "/tmp/a" }, outcome: "denied" }))).toBe("Delete file /tmp/a (denied)");
        expect(titleOf(did("command.exec", { meta: { command: "ls", args: ["-l"] } }))).toBe("Run command ls -l");
        expect(titleOf(did("not.known"))).toBe("not.known");
        const [row] = fold([did("plugin.system.scope_widened", { actor_type: "system", actor_user: "system:reconcile", actor_name: "system:reconcile" })]);
        expect(entryUsers(row!)).toEqual(["system"]);
    });
});

describe("fold", () => {
    it("puts failed logins from one address into one row", () => {
        const [row, ...rest] = fold([failed(at(9, 12), "root", undefined, 30), failed(at(9, 5), "admin"), failed(at(9), "root")]);
        expect(rest).toEqual([]);
        expect(countOf(row!)).toBe(32);
        expect(entryTitle(row!)).toBe("32 failed logins from 198.51.100.7");
        expect(entryUsers(row!)).toEqual(["root", "admin"]);
        expect(entryTime(row!)).toBe("09:00 to 09:12");
    });

    it("counts attempts, not the lines that sshd and PAM write for one", () => {
        const line = (kind: string, count?: number) => event("failed_logins", at(9), { login: { id: `l${n++}`, kind, remote_ip: "198.51.100.7", count, sources: [] } });
        const [row] = fold([line("pam_auth_failed", 2), failed(at(9), "x"), failed(at(9), "x"), line("pam_auth_failed"), line("invalid_user")]);
        expect(row!.events).toHaveLength(5);
        expect(entryTitle(row!)).toBe("2 failed logins from 198.51.100.7");
        expect(fold([line("pam_auth_failed", 2), line("pam_auth_failed")]).map(entryTitle)).toEqual(["PAM refused from 198.51.100.7 (3 times)"]);
    });

    it("keeps apart what differs, has something between, or is of another day", () => {
        expect(fold([failed(at(9), "root"), failed(at(8), "root", "203.0.113.5")])).toHaveLength(2);
        expect(fold([command(at(9), "ls"), command(at(8), "id"), command(at(7), "ls")])).toHaveLength(3);
        expect(fold([command(at(9), "ls"), command(at(8), "ls", "ada")])).toHaveLength(2);
        expect(fold([command(at(9), "ls"), command(at(8), "ls")])).toHaveLength(1);
        expect(fold([command(at(0, 1), "ls"), command(at(23, 59, 8), "ls")]).map((r) => r.day)).toEqual([
            "Wednesday, 9 December 2026",
            "Tuesday, 8 December 2026",
        ]);
        const change = (id: string) => event("changes", at(9), { change: { id, change: "added", title: "Cron job" } });
        expect(fold([change("a"), change("b")])).toHaveLength(2);
    });

    it("counts how often the agent reconnected, but lists connections asked for alone", () => {
        const four = [link(at(9), true), link(at(8), false), link(at(7), true), link(at(6), false)];
        expect(fold(four).map(entryTitle)).toEqual(["Agent connected 2 times, disconnected 2 times"]);
        expect(fold(four.slice(0, 2)).map(entryTitle)).toEqual(["Agent reconnected"]);
        expect(fold(four.slice(1, 3)).map(entryTitle)).toEqual(["Agent connected and disconnected"]);
        expect(fold(four, true).map(entryTitle)).toEqual([
            "Agent connected from 192.0.2.9:4000",
            "Agent disconnected",
            "Agent connected from 192.0.2.9:4000",
            "Agent disconnected",
        ]);
    });

    it("keeps the row's id while older events join it", () => {
        const all = [failed(at(9), "a"), failed(at(8), "b")];
        expect(fold(all)[0]!.id).toBe(fold(all.slice(0, 1))[0]!.id);
    });
});

it("says how the plugins of a host were installed (#677)", () => {
    const entry = (action: string, meta: object, outcome = "success") =>
        titleOf(event("platypus", at(9), { activity: { id: `a${n++}`, action, outcome, meta, target_label: "web-1" } }));
    const round = { round: "r1", kind: "first", total: 31, done: 31, duration_ms: 9200 };
    expect(entry("host.prepared", round)).toBe("The host is ready: 31 plugins in 9.2s");
    expect(entry("host.prepared", { ...round, kind: "upgrade", total: 1, done: 1 })).toBe("1 plugin updated in 9.2s");
    expect(entry("host.prepared", { ...round, done: 30 }, "error")).toBe("30 of 31 plugins installed in 9.2s");
    expect(entry("host.prepare_failed", { plugin_id: "org.db", code: "sha256_mismatch" }, "error")).toBe(
        "“org.db” could not be installed: it did not arrive as it was sent.",
    );
    expect(entry("host.prepare_retry", {})).toBe("Installation of the missing plugins started again");
    expect(entry("host.stop", {})).toBe("Stop agent");
});

describe("events", () => {
    it("say what happened", () => {
        const login = (l: object) => titleOf(event("logins", at(9), { login: l }));
        expect(login({ kind: "login", remote_ip: "192.0.2.4" })).toBe("Login from 192.0.2.4");
        expect(login({ kind: "sudo", target_user: "root", command: "/usr/bin/id" })).toBe("sudo as root: /usr/bin/id");
        expect(login({ kind: "boot" })).toBe("Boot");
        expect(titleOf(event("changes", at(9), { change: { change: "removed", title: "Cron job" } }))).toBe("Removed: Cron job");
        expect(titleOf(event("changes", at(9), { change: { change: "changed", item: "machine", title: "x" } }))).toBe("Different machine");
        expect(titleOf(event("platypus", at(9), { activity: { action: "file.write", outcome: "success", target_label: "/etc/hosts" } }))).toBe("file.write /etc/hosts");
    });

    it("say whether the time is when it happened", () => {
        const e = command(at(9), "ls");
        expect(eventTime(e)).toContain("by the host's clock");
        expect(entryTime(fold([{ ...e, time: "seen" }])[0]!)).toBe("Seen 09:00");
        expect(eventTime({ ...e, time: "seen", clock: "server" })).toContain("When it happened is not known");
        expect(eventTime({ ...e, time: "seen", after_us: at(8) })).toContain("It happened after");
    });
});

it("around takes only a time", () => {
    expect(hoursAround("1765267200")).toEqual({ at: 1765267200, since: 1765263600, until: 1765270801 });
    for (const bad of [undefined, "", "x", "-5", "1.5", "1e99"]) expect(hoursAround(bad)).toBeUndefined();
});

it("names what is not shown, and how far back the rest goes", () => {
    const source = (name: TimelineSource["source"], more: Partial<TimelineSource> = {}): TimelineSource => ({
        source: name, allowed: true, shown: true, needs: "hosts:read", ...more,
    });
    const no = { allowed: false, shown: false, needs: "inventory:history" };
    const all = [
        source("changes", { since_us: at(9), not_collected: ["ssh_audit"], limited: ["environment"] }),
        source("logins", no),
        source("failed_logins", no),
        source("commands", no),
        source("connections"),
        source("platypus", { since_us: at(9, 0, 1) }),
        source("alerts", { also_needs: ["inventory:history"] }),
    ];
    expect(missingSources(all)).toEqual([
        "Logins, failed logins and commands are not shown: you need inventory:history.",
        "Some alerts are not shown: you need inventory:history.",
    ]);
    expect(reach(all, { look_only: true })).not.toContain("Environment");
    expect(reach(all, { look_only: false })).toBe("Goes back to: changes 9 Dec 2026, Platypus 1 Dec 2026. Nothing recorded: connections, alerts. Changes not collected yet: SSH. Environment: the host has more than is compared, so some changes are missing.");
});
