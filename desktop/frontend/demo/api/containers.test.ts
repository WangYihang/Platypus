import { describe, expect, it, vi } from "vitest";

import "../worlds/shop/open";
import { hostByID } from "../world/world";
import { routes } from "./routes";
import { SERVER, serve } from "./server";

import type * as api from "@/lib/api/schema.gen";

const ask = serve(routes);
const web = hostByID("host-web-02")!;
const shop = web.containers[0]!;
const base = `${SERVER}/api/v1/projects/office/hosts/host-web-02/containers/${web.containerID(shop)}`;
const logs = async (query: string) => ((await (await ask(`${base}/logs?${query}`)).json()) as api.ContainerLogs).lines;

describe("a container", () => {
    it("stops, says so, and starts again", async () => {
        vi.useFakeTimers({ toFake: ["setTimeout"] });
        const [stopped] = await Promise.all([ask(`${base}/stop`, { method: "POST" }), vi.runAllTimersAsync()]);
        vi.useRealTimers();
        expect(await stopped.json()).toEqual({ state: "exited" });
        expect((await logs("lines=1"))[0]!.text).toContain("SIGTERM");
        await ask(`${base}/start`, { method: "POST" });
        expect(shop.state).toBe("running");
        expect((await logs("lines=1"))[0]!.text).toContain("listens on :3000");
    });
    it("gives the lines from a time on", async () => {
        const all = await logs("lines=50");
        // How many there are depends on the hour.
        const since = all[Math.floor(all.length / 2)]!.time;
        const later = await logs(`lines=1000&since=${since}`);
        expect(later[0]!.time).toBe(since);
        expect(later.length).toBeGreaterThanOrEqual(Math.floor(all.length / 2));
        expect(later.length).toBeLessThan(all.length);
    });
});
