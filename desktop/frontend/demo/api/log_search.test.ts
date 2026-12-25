import { expect, it } from "vitest";

import "../worlds/shop/open";
import { hostByID } from "../world/world";
import { routes } from "./routes";
import { SERVER, serve } from "./server";

import type * as api from "@/lib/api/schema.gen";

const ask = serve(routes);
const web = hostByID("host-web-01")!;
const windows = hostByID("host-win-office")!;

async function search(body: Partial<api.LogSearchBody>) {
    const asked = { agent_ids: [web.agentID, windows.agentID], since: "2000-01-01T00:00:00Z", until: "2100-01-01T00:00:00Z", source: "journal", text: "", ...body };
    const answer = await ask(`${SERVER}/api/v1/projects/office/logs/search`, { method: "POST", body: JSON.stringify(asked) });
    const events = (await answer.text()).trim().split("\n").map((line) => JSON.parse(line) as api.LogSearchEvent);
    return { host: events.find((e) => e.host?.agent_id === web.agentID)!.host!, windows: events.find((e) => e.host?.agent_id === windows.agentID)!.host!, end: events.at(-1)!.result };
}

it("finds a text in the journal, a file and a container", async () => {
    const journal = await search({ text: "STARTED" });
    expect(journal.host.entries[0]!.text).toMatch(/started/i);
    expect(journal.windows).toMatchObject({ state: "failed", entries: [] });
    expect(journal.end).toMatchObject({ hosts: 2, entries: journal.host.entries.length });
    expect((await search({ source: "file", name: "/var/log/nginx/access.log", text: "GET" })).host.entries[0]!.time).toBeTruthy();
    expect((await search({ source: "file", name: "/none" })).host.code).toBe("no_file");
    expect((await search({ source: "container", name: web.containers[0]!.name })).host.entries.length).toBeGreaterThan(0);
});
