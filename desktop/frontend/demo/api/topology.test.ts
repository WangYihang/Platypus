import { expect, it } from "vitest";

import "../worlds/shop/open";

import type * as api from "@/lib/api/schema.gen";

import { hostByID } from "../world/world";
import { routes } from "./routes";
import { SERVER, serve } from "./server";

const fetch = serve(routes);
const get = async <T>(path: string) => (await fetch(`${SERVER}/api/v1/projects/office${path}`)).json() as Promise<T>;

it("has the night on which files-01 was lost, and all hosts back since", async () => {
    const { links } = await get<api.TopologyHistory>("/topology/history");
    const nameOf = (id?: string) => hostByID(id ?? "")?.facts.name;
    const of = (name: string) => links.filter((l) => nameOf(l.host_id) === name).slice(-3).map((l) => `${nameOf(l.via) ?? l.way} ${l.why}`);
    expect(of("win-office").slice(-2)).toEqual(["db-02 silent", "files-01 faster"]);
    expect(of("mail-01").at(-1)).toBe("files-01 ended");
    expect(of("files-01").at(-1)).toBe("direct silent");

    // The topology of now says the same.
    const { links: now, mesh_nodes } = await get<api.TopologySnapshot>("/topology");
    const hostOf = (node: string) => nameOf(mesh_nodes.find((n) => n.node_id === node)?.host_id);
    expect(now.filter((l) => hostOf(l.a)).map((l) => `${hostOf(l.b)} ${hostOf(l.a)}`).sort()).toEqual(["mac-design files-01", "mail-01 files-01", "win-office files-01"]);
});
