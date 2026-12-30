import { expect, it } from "vitest";

import type { BulkTask, BulkTaskHost } from "@/lib/api";

import { placeOf } from "./onePlace";
import { hostSentence, retryChoices, runningPart, taskState, taskTitle, unknownMeaning } from "./tasks";

const task = (kind: string, title = "", more: object = {}) =>
    ({ kind, title, hosts: 1, state: "finished", counts: { unknown: 1 }, ...more }) as unknown as BulkTask;
const host = (state: string, more: object = {}) => ({ state, ...more }) as BulkTaskHost;

it("says what was done to what, and has the page of the result", () => {
    const of = (t: BulkTask) => [taskTitle(t), placeOf(t)];
    expect(of(task("security_scan"))).toEqual(["Security scan", "security"]);
    expect(of(task("service_action", "restart nginx.service"))).toEqual(["Restart nginx.service", "services"]);
    expect(of(task("container_action", "stop web 1"))).toEqual(["Stop web 1", "containers"]);
    expect(of(task("inventory_read", "hardware"))).toEqual(["Collect: Hardware", "hardware"]);
    expect(of(task("inventory_read", "package_files"))).toEqual(["Check of the installed files", "package-audit"]);
    expect(of(task("inventory_read", "of_a_newer_server"))).toEqual(["Collect: of_a_newer_server", undefined]);
    expect(placeOf(task("exec", "uptime"))).toBeUndefined();
});

it("says how far a scan is, and what an action that nobody saw end means", () => {
    const half = host("running", { job: { done: 1, total: 2 } });
    expect(hostSentence("security_scan", half)).toBe("50% done");
    expect(runningPart([half])).toBe(0.5);
    expect(hostSentence("config_audit", host("running", { job: { done: 1, total: 2, waiting: true } }))).toContain("offline");
    expect(hostSentence("inventory_read", host("failed", { error: "no lspci" }))).toBe("no lspci");
    expect(hostSentence("security_scan", host("failed", { error: "plugin_not_installed: com.platypus.sys-security" }))).toBe("The plugin is not installed on this host.");
    expect(hostSentence("security_scan", host("succeeded", { job: { done: 1, total: 1, found: { critical: 1, high: 0, medium: 3, low: 0, info: 0 } } }))).toBe(
        "Found: 1 critical, 3 medium. The result is on the page of the host.",
    );
    expect(hostSentence("service_action", host("unknown", { code: "still_working" }))).toBe(
        "After a minute the service manager was still at it. It may have been done, or may still finish. The page of the host shows the present state.",
    );
    expect(unknownMeaning("service_action")).toContain("present state");
});

it("says why a deletion stopped in between", () => {
    const stopped = host("cancelled", { code: "forbidden", removed: { total: 3, done: 2, left: 0 } });
    expect(hostSentence("file_delete", stopped)).toBe("Deleted 2 of 3 items, then it stopped: who started it may no longer do this");
});

it("offers a retry only where the server takes one", () => {
    expect(retryChoices(task("service_action"))).toEqual([]);
    expect(retryChoices(task("inventory_read", "hardware", { can_retry: true }))).toMatchObject([{ outcome: "unknown", ticked: true }]);
});

it("says that a reading waits for a place on the server, and why it was given up", () => {
    const waits = { state: "running", counts: { queued: 1 } };
    expect(taskState(task("inventory_read", "hardware", waits)).label).toBe("Waiting");
    expect(taskState(task("inventory_read", "hardware", { ...waits, counts: { running: 1 } })).label).toBe("Running");
    expect(taskState(task("exec", "uptime", waits)).label).toBe("Running");
    expect(hostSentence("inventory_read", host("queued"))).toBe("The server is busy with other hosts. This starts by itself.");
    expect(hostSentence("exec", host("queued"))).toBe("");
    expect(hostSentence("inventory_read", host("failed", { code: "server_busy", error: "not sent" }))).toContain("busy for an hour");
});
