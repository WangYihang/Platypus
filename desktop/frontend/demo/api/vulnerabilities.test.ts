import { describe, expect, it, vi } from "vitest";

import "../worlds/shop/open";
import { routes } from "./routes";
import { SERVER, serve } from "./server";

import type * as api from "@/lib/api/schema.gen";

const ask = serve(routes);
const base = `${SERVER}/api/v1/projects/office`;
const list = async (query: string) => (await (await ask(`${base}/vulnerabilities?${query}`)).json()) as api.Vulnerabilities;

describe("known vulnerabilities", () => {
    it("are those of the installed versions, the worst first", async () => {
        const found = await list("repaired=true&no_kernel=true&limit=500");
        expect(found.total).toBe(found.vulnerabilities.length);
        expect(found.total).toBeGreaterThan(20);
        expect(found.vulnerabilities[0]!.severity).toBe("critical");
        expect(found.states).toEqual({ compared: 11, no_data: 2 });
    });
    it("go with the update that repairs them", async () => {
        const of = "host_id=host-db-02&repaired=true&no_kernel=true";
        expect((await list(of)).total).toBeGreaterThan(100);
        const post = async (what: string, body: object) => {
            const task = (await (await ask(`${base}/package_updates/${what}`, { method: "POST", body: JSON.stringify(body) })).json()) as api.BulkTaskView;
            await vi.waitFor(async () => expect(((await (await ask(`${base}/bulk_tasks/${task.id}`)).json()) as api.BulkTaskView).counts).toEqual({ succeeded: 1 }), 9000);
            return task.id;
        };
        const check_id = await post("check", { agent_ids: ["agent-db-02"], security_only: true });
        await post("install", { check_id });
        expect((await list(of)).total).toBe(0);
    });
    it("are left out when somebody expects them", async () => {
        const [first] = (await list("host_id=host-db-01")).vulnerabilities;
        const key = { host_id: "host-db-01", kind: "vulnerabilities", item: first!.package, problem: first!.id };
        await ask(`${base}/problems/expected`, { method: "PUT", body: JSON.stringify({ ...key, note: "not reachable" }) });
        const after = await list("host_id=host-db-01");
        expect([after.expected, after.vulnerabilities.some((v) => v.id === first!.id && v.package === first!.package)]).toEqual([1, false]);
    });
});
