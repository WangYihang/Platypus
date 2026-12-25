import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { RouterProvider, createMemoryRouter, useParams, useSearchParams } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import HostPages from "./HostPages";
import { usePairMax, usePairState } from "./pair";
import { useHostTabs } from "./tabs";
import { useKeepWorking } from "./useKeepWorking";

const projects = [{ id: "p1", slug: "shop" }];
const held = vi.hoisted(() => ({ asked: [] as string[], wide: false }));

vi.mock("@/layout/ProjectShell", () => ({
    useShell: () => ({ projects, project: projects[0], loading: false }),
    ShellOfProject: ({ children }: { children: React.ReactNode }) => children,
}));
vi.mock("@/lib/queries/hosts", () => ({ useHost: () => ({}) }));
vi.mock("@/lib/useMediaQuery", () => ({ useMediaQuery: () => held.wide }));
vi.mock("@/lib/auth", async (original) => ({ ...(await original<object>()), getSession: () => ({ serverId: "s1", user: { id: "u1" } }) }));
vi.mock("./hostPage", () => ({ loadHostPage: async () => ({ default: Page }) }));

/** A page as those of a host are: it polls, and has a filter in its address and a state. */
function Page() {
    const { hostId = "", view } = useParams();
    const [search, setSearch] = useSearchParams();
    const [count, setCount] = useState(0);
    const [range, setRange] = usePairState("range", "24h");
    const max = usePairMax("load", { a: 4, b: 2 }[hostId] ?? 1);
    const [working, setWorking] = useState(false);
    useKeepWorking(working);
    const { data } = useQuery({ queryKey: [hostId], queryFn: () => held.asked.push(hostId), refetchInterval: 1000 });
    if (!data) return <section aria-label={hostId}>loading</section>;
    return (
        <section aria-label={hostId}>
            <p>{`${view} ${search.get("q") ?? ""} ${count} ${range}`}</p>
            <output>{max}</output>
            <button onClick={() => setCount(count + 1)}>count</button>
            <button onClick={() => setSearch({ q: "x" })}>filter</button>
            <button onClick={() => setRange("7d")}>range</button>
            <button onClick={() => setWorking(true)}>work</button>
        </section>
    );
}

let router: ReturnType<typeof createMemoryRouter>;
const address = () => router.state.location.pathname.replace("/projects/shop/hosts/", "") + router.state.location.search;
const settle = () => act(() => vi.advanceTimersByTimeAsync(10));
async function to(path: string) {
    await act(() => router.navigate(`/projects/shop/hosts/${path}`));
    await settle();
}
const page = (id: string) => screen.getByLabelText(id, { selector: "section" });
const press = (id: string, name: string) => act(async () => within(page(id)).getByText(name).click());
const says = (id: string) => page(id).querySelector("p")!.textContent;
/** Which hosts are asked in the next seconds. */
async function asks() {
    held.asked = [];
    await act(() => vi.advanceTimersByTimeAsync(3500));
    return [...new Set(held.asked)].sort();
}

async function open(...ids: string[]) {
    useHostTabs.getState().begin("s1 u1");
    useHostTabs.getState().add(ids.map((id) => ({ id, projectID: "p1", name: id, path: "usage" })));
    router = createMemoryRouter([{ path: "*", element: <HostPages /> }], { initialEntries: ["/projects/shop/hosts/a/usage"] });
    renderWithQueryClient(<RouterProvider router={router} />);
    // The code of the page has to load first.
    await vi.waitFor(async () => {
        await settle();
        expect(says("a")).toBeTruthy();
    });
}

beforeEach(() => {
    vi.useFakeTimers();
    sessionStorage.clear();
    held.wide = false;
    useHostTabs.setState({ of: "", tabs: [], pair: null, closed: [], working: [] });
});
afterEach(() => vi.useRealTimers());

it("keeps a tab as it was left, and asks nothing for it meanwhile", async () => {
    await open("a", "b");
    await press("a", "count");
    await press("a", "filter");
    expect(address()).toBe("a/usage?q=x");
    await to("b/usage");
    expect(page("a")).not.toBeVisible();
    expect(await asks()).toEqual(["b"]);

    // Longer than what nobody looks at is remembered: it is there at once.
    await act(() => vi.advanceTimersByTimeAsync(600_000));
    await act(() => router.navigate("/projects/shop/hosts/a/usage?q=x"));
    expect(says("a")).toBe("usage x 1 24h");
    expect(await asks()).toEqual(["a"]);
    // The list of hosts is open.
    await to("");
    expect(await asks()).toEqual([]);
});

it("keeps nothing of a host without a tab", async () => {
    await open();
    await press("a", "count");
    await to("b/usage");
    expect(screen.queryByLabelText("a")).toBeNull();
    await to("a/usage");
    expect(says("a")).toBe("usage  0 24h");
});

it("lets work go on in a hidden tab, but does not poll", async () => {
    await open("a", "b");
    await press("a", "work");
    await to("b/usage");
    expect(useHostTabs.getState().working).toEqual(["a"]);
    expect(page("a")).not.toBeVisible();
    expect(await asks()).toEqual(["b"]);
});

it("shows two hosts side by side on the same page, with one address", async () => {
    held.wide = true;
    await open("a", "b", "c");
    await press("a", "range");
    await act(async () => useHostTabs.getState().setPair(["a", "b"]));
    await settle();
    expect([says("a"), says("b")]).toEqual(["usage  0 7d", "usage  0 7d"]);
    expect(await asks()).toEqual(["a", "b"]);
    const scale = (id: string) => within(page(id)).getByRole("status").textContent;
    expect([scale("a"), scale("b")]).toEqual(["4", "4"]);

    // A filter is that of one host, and the address goes with what is used.
    fireEvent.pointerDown(page("b"));
    await press("b", "filter");
    expect(address()).toBe("b/usage?q=x");
    await to("b/files");
    expect([says("a"), says("b")]).toEqual(["files  0 7d", "files  0 7d"]);

    await to("c/usage");
    expect(await asks()).toEqual(["c"]);
    expect(says("c")).toBe("usage  0 24h");
    expect(scale("c")).toBe("1");
});
