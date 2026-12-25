import { describe, expect, it } from "vitest";

import "../worlds/shop/open";
import { now } from "../world/time";
import { routes } from "./routes";
import { nextRun } from "./schedule";
import { SERVER, serve } from "./server";

import type * as api from "@/lib/api/schema.gen";

const ask = serve(routes);
const call = async <T>(path: string, method = "GET", body?: object) => (await (await ask(`${SERVER}/api/v1/projects/office${path}`, { method, body: body && JSON.stringify(body) })).json()) as T;

describe("scripts", () => {
    it("have run before, and run by themselves every day", async () => {
        const { scripts } = await call<api.ScriptsPage>("/scripts");
        expect(scripts.map((s) => s.last_run?.state)).toEqual(["finished", "finished"]);
        const { tasks } = await call<api.BulkTasksResponse>("/bulk_tasks?script_id=script-1");
        expect(tasks.length).toBeGreaterThan(1);
        expect(tasks.every((t) => t.scheduled)).toBe(true);
    });
    it("say which version of the shop runs", async () => {
        const { tasks } = await call<api.BulkTasksResponse>("/bulk_tasks?script_id=script-2");
        const { hosts } = await call<{ hosts: api.BulkTaskHostResponse[] }>(`/bulk_tasks/${tasks[0]!.id}/hosts`);
        expect(tasks[0]!.counts).toEqual({ succeeded: 2 });
        expect(hosts.map((h) => h.output)).toEqual([expect.stringMatching(/^shop .*web:2\.14\.0$/), expect.stringMatching(/^shop .*web:2\.13\.2$/)]);
    });
    it("run again when they are due", () => {
        const at = nextRun({ every: "week", weekday: "monday", at: "03:30", time_zone: "Asia/Shanghai" });
        expect(at - now()).toBeGreaterThan(0);
        expect(at - now()).toBeLessThanOrEqual(7 * 86_400);
        expect(new Date(at * 1000).toLocaleString("en-US", { timeZone: "Asia/Shanghai", weekday: "short", hour: "2-digit", minute: "2-digit", hour12: false })).toBe("Mon 03:30");
    });
});

describe("mutes", () => {
    it("hold back what is told about an alert, and end", async () => {
        const mutedOn = async (name: string) => (await call<api.AlertsPage>("/alerts?state=open")).alerts.filter((a) => a.hostname === name && a.muted_until_ms).length;
        const before = await mutedOn("files-01");
        const mute = await call<api.AlertMuteView>("/alert_mutes", "POST", { host_id: "host-files-01", ends_at_ms: Date.now() + 3_600_000 });
        expect([before, await mutedOn("files-01") > 0]).toEqual([0, true]);
        await call(`/alert_mutes/${mute.id}`, "DELETE");
        expect(await mutedOn("files-01")).toBe(0);
        expect((await call<api.AlertMutesPage>("/alert_mutes")).mutes.map((m) => m.ended_by_name ?? "planned")).toEqual(["planned", "ada", "ben"]);
    });
});
