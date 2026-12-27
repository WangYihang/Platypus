import { afterEach, beforeEach, expect, it, vi } from "vitest";

import "../worlds/shop/open";
import { hostByID } from "../world/world";
import { routes } from "./routes";
import { SERVER, serve } from "./server";

import type * as api from "@/lib/api/schema.gen";

const ask = serve(routes);
const get = async <T>(path: string, init?: RequestInit) => (await ask(`${SERVER}/api/v1/projects/office${path}`, init)).json() as Promise<T>;
const newest = async () => (await get<api.BulkTasksResponse>("/bulk_tasks")).tasks[0]!;

beforeEach(() => void vi.useFakeTimers({ toFake: ["setTimeout"] }));
afterEach(() => void vi.useRealTimers());

it("reads a host as a task once nobody waits, and says when it is done", async () => {
    const asked = get<api.StillReadingJSON>("/hosts/host-web-01/vulnerabilities/refresh", { method: "POST" });
    await vi.advanceTimersByTimeAsync(2500);
    expect((await asked).reading.read).toBe("vulnerabilities");
    expect(await newest()).toMatchObject({ kind: "inventory_read", title: "vulnerabilities", hostname: "web-01", state: "running" });
    const read = async () => (await get<api.InventoryStatusResult>("/hosts/host-web-01/inventory/status")).kinds.find((k) => k.kind === "vulnerabilities")!;
    expect((await read()).reading_since_unix).toBe((await asked).reading.reading_since_unix);
    await vi.runAllTimersAsync();
    expect((await newest()).state).toBe("finished");
    expect((await read()).reading_since_unix).toBeUndefined();
    expect((await read()).last_attempt_unix).toBeGreaterThanOrEqual((await asked).reading.reading_since_unix);
});

it("stops a deletion between two files", async () => {
    const { files } = hostByID("host-web-01")!;
    const paths = ["a", "b", "c", "d"].map((name) => `/srv/many/${name}`);
    for (const path of paths) files.mkdir(path, { parents: true });
    const { id, title } = await get<api.BulkTaskView>("/agents/agent-web-01/fs/delete", { method: "POST", body: JSON.stringify({ paths }) });
    expect(title).toBe("4 in /srv/many/");
    await vi.waitFor(async () => {
        await vi.advanceTimersByTimeAsync(50);
        expect((await newest()).percent).toBe(50);
    });
    expect(await get(`/bulk_tasks/${id}/cancel`, { method: "POST" })).toMatchObject({ state: "finished", percent: 50, counts: { cancelled: 1 } });
    await vi.runAllTimersAsync();
    expect([...files.dir("/srv/many").entries.keys()]).toEqual(["c", "d"]);
});
