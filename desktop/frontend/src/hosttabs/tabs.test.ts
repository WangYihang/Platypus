// @vitest-environment jsdom
import { beforeEach, expect, it } from "vitest";

import { type HostTab, neighbour, useHostTabs } from "./tabs";

const tab = (id: string, path = "info", projectID = "p1"): HostTab => ({ id, projectID, name: id, path });
const now = () => useHostTabs.getState();
const paths = () => now().tabs.map((t) => `${t.id}/${t.path}`);

beforeEach(() => {
    sessionStorage.clear();
    useHostTabs.setState({ of: "", tabs: [], pair: null, closed: [], working: [] });
    now().begin("s1 u1");
});

it("has no tabs until somebody opens one, and then one for each host", () => {
    now().visit(tab("a"));
    expect(paths()).toEqual([]);
    now().add([tab("a"), tab("a"), tab("b")]);
    now().visit(tab("c", "files?path=/etc"));
    now().visit(tab("a", "usage"));
    now().add([tab("a")]);
    expect(paths()).toEqual(["a/usage", "b/info", "c/files?path=/etc"]);
});

it("reopens closed tabs where they were, but not one that is open again or whose host is gone", () => {
    now().add([tab("a", "logs?q=x"), tab("b"), tab("c"), tab("d")]);
    now().close(["a"]);
    now().close(["b", "c"]);
    now().visit(tab("c"));
    now().forget("b");
    expect(now().reopen()).toMatchObject({ id: "a", path: "logs?q=x" });
    expect(now().reopen()).toBeUndefined();
    expect(paths()).toEqual(["d/info", "c/info", "a/logs?q=x"]);
});

it("moves a tab, and knows which one is next when it is closed", () => {
    now().add([tab("a"), tab("b"), tab("c")]);
    now().move("a", 2);
    now().move("b", -1);
    expect(paths()).toEqual(["b/info", "c/info", "a/info"]);
    expect(neighbour(now().tabs, "c")?.id).toBe("a");
    expect(neighbour(now().tabs, "a")?.id).toBe("c");
});

it("shows both of a pair on the same page, each with its own filters", () => {
    now().add([tab("a", "usage"), tab("b", "files?path=/etc"), tab("c")]);
    now().setPair(["a", "b"]);
    expect(paths()).toEqual(["a/usage", "b/usage", "c/info"]);
    now().visit(tab("b", "files?path=/srv"));
    now().visit(tab("a", "files?path=/etc"));
    expect(paths()).toEqual(["a/files?path=/etc", "b/files?path=/srv", "c/info"]);
    now().close(["b"]);
    expect(now().pair).toBeNull();
});

it("survives a reload, for the same user only", () => {
    now().add([tab("a", "usage"), tab("b")]);
    now().setPair(["a", "b"]);
    now().begin("s1 u2");
    expect([now().tabs, now().pair]).toEqual([[], null]);
    now().begin("s1 u1");
    expect(paths()).toEqual(["a/usage", "b/usage"]);
    expect(now().pair).toEqual(["a", "b"]);
});

it("drops the tabs of a project that the user is no longer in", () => {
    now().add([tab("a"), tab("b", "info", "p2"), tab("c", "info", "p2")]);
    now().setPair(["a", "b"]);
    now().close(["c"]);
    now().keepProjects(["p1"]);
    expect(paths()).toEqual(["a/info"]);
    expect([now().pair, now().closed]).toEqual([null, []]);
});
