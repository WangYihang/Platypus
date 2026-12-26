import { expect, it, vi } from "vitest";

import { hostTree } from "@/components/topology/hostTree";

import { byName, byText } from "./byName";

it("knows numbers, and case only by name", () => {
    expect(["host-10", "host-2", "Host-1"].sort(byName)).toEqual(["Host-1", "host-2", "host-10"]);
    expect(byText("Web", "web")).toBe(0);
    expect(byName("Web", "web")).not.toBe(0);
});

// It took 1 s of a slow computer for 5,000 hosts, at every change of a host.
it("the topology does not make a collator for each comparison", () => {
    const compare = vi.spyOn(String.prototype, "localeCompare");
    const machines = ["b", "c", "a"].map((name) => ({ host_id: name, hostname: name }));
    const tree = hostTree({ machines, mesh_nodes: [], links: [] } as unknown as Parameters<typeof hostTree>[0]);
    expect(tree.hosts.map((h) => h.id)).toEqual(["a", "b", "c"]);
    expect(compare).not.toHaveBeenCalled();
    compare.mockRestore();
});
