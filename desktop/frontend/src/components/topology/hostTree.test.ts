import { describe, expect, it } from "vitest";

import type { TopologyLink, TopologyMachine } from "@/lib/api";
import { nth } from "@/lib/list";

import { countBehind, endsOf, type HostTree, hostTree, linksOf, SERVER } from "./hostTree";

const machine = (id: string, more: Partial<TopologyMachine> = {}) =>
    ({ host_id: id, hostname: id, online: true, approval_status: "approved", sessions: [], ...more }) as TopologyMachine;
const link = (a: string, b: string, up = true) => ({ a, b, up }) as TopologyLink;

/** Each node is called like its host; the server is "s". */
function treeOf(machines: TopologyMachine[], links: TopologyLink[]): HostTree {
    const mesh_nodes = [
        { node_id: "s", kind: "self" as const },
        ...machines.map((m) => ({ node_id: m.host_id, kind: "agent" as const, host_id: m.host_id })),
    ];
    return hostTree({ machines, mesh_nodes, links });
}
const parents = (t: HostTree) => Object.fromEntries(t.hosts.map((h) => [h.id, h.parent]));

describe("hostTree", () => {
    it("is by name, however the server sent the hosts", () => {
        const machines = ["web-10", "web-9", "api"].map((id) => machine(id));
        const names = ["api", "web-9", "web-10"];
        expect(treeOf(machines, []).hosts.map((h) => h.name)).toEqual(names);
        expect(treeOf(machines.toReversed(), []).hosts.map((h) => h.name)).toEqual(names);
    });

    it("calls a host by its alias, and leaves out the rejected ones", () => {
        const { hosts } = treeOf([machine("a", { primary_alias: "Shop" }), machine("b", { approval_status: "rejected" })], []);
        expect(hosts.map((h) => h.name)).toEqual(["Shop"]);
    });

    it("puts a host behind the one it is connected through, at any depth", () => {
        const t = treeOf(["a", "b", "c"].map((id) => machine(id)), [link("s", "a"), link("b", "a"), link("b", "c")]);
        expect(parents(t)).toEqual({ a: SERVER, b: "a", c: "b" });
        expect(t.others).toEqual([]);
    });

    it("takes the way over the fewest links, and the first by name of two as good", () => {
        const both = [link("s", "b"), link("s", "a"), link("b", "c"), link("a", "c"), link("s", "d"), link("c", "d")];
        const t = treeOf(["a", "b", "c", "d"].map((id) => machine(id)), both);
        expect(parents(t)).toEqual({ a: SERVER, b: SERVER, c: "a", d: SERVER });
        expect(t.others.map((o) => [o.a, o.b])).toEqual([["b", "c"], ["c", "d"]]);
    });

    it("takes a link that is down only where there is no other way", () => {
        const t = treeOf(["a", "b", "c"].map((id) => machine(id)), [link("s", "b", false), link("s", "a"), link("a", "b"), link("a", "c", false)]);
        expect(parents(t)).toEqual({ a: SERVER, b: "a", c: "a" });
    });

    it("connects hosts without a link to the server: offline or pending", () => {
        const machines = [machine("off", { online: false }), machine("wait", { online: false, approval_status: "pending" }), machine("on")];
        const t = hostTree({ machines, mesh_nodes: [{ node_id: "s", kind: "self" }], links: [link("s", "unknown")] });
        expect(t.hosts.map((h) => [h.id, h.parent, h.state, h.link])).toEqual([
            ["off", SERVER, "offline", undefined],
            ["on", SERVER, "online", undefined],
            ["wait", SERVER, "pending", undefined],
        ]);
    });

    it("tells from the link what is online if the server does not say it", () => {
        const older = { online: undefined, approval_status: undefined };
        const { hosts } = treeOf([machine("a", older), machine("b", older)], [link("s", "a")]);
        expect(hosts.map((h) => h.state)).toEqual(["online", "offline"]);
    });

    it("survives a snapshot without lists, and links in a circle", () => {
        expect(hostTree({ machines: null, mesh_nodes: null, links: null } as never)).toEqual({ hosts: [], others: [] });
        const t = treeOf([machine("a"), machine("b")], [link("a", "b")]);
        expect(parents(t)).toEqual({ a: SERVER, b: SERVER });
        expect(t.others).toHaveLength(1);
    });

    it("counts who is behind a host, also over others", () => {
        const t = treeOf(["a", "b", "c", "d"].map((id) => machine(id)), [link("s", "a"), link("a", "b"), link("b", "c"), link("s", "d")]);
        expect(["a", "b", "c", "d"].map((id) => countBehind(t, id))).toEqual([2, 1, 0, 0]);
    });

    it("names the links of a host and the ends of a link", () => {
        const t = treeOf(["a", "b", "c"].map((id) => machine(id)), [link("s", "a"), link("a", "b"), link("s", "c"), link("a", "c")]);
        expect(linksOf(t, nth(t.hosts, 0)).map((l) => l.to)).toEqual([undefined, "b", "c"]);
        expect(endsOf(t, nth(t.hosts, 1).link!)).toEqual(["a", "b"]);
        expect(endsOf(t, nth(t.others, 0).link)).toEqual(["a", "c"]);
        expect(endsOf(t, nth(t.hosts, 0).link!)).toEqual([undefined, "a"]);
    });
});
