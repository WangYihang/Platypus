import { type QueryClient, useQueryClient } from "@tanstack/react-query";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    fetchTopologySnapshot: vi.fn(),
    fetchTopologyTraffic: vi.fn(),
}));

import { fetchTopologySnapshot, fetchTopologyTraffic, type TopologyLink, type TopologyMachine, type TopologySnapshot } from "@/lib/api";
import { ZOOM_STEP } from "@/components/ZoomButtons";
import { refreshPage } from "@/lib/refreshPage";
import HostTopology from "@/pages/fleet/HostTopology";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const machine = (id: string, more: Partial<TopologyMachine> = {}) =>
    ({
        host_id: `id-${id}`,
        hostname: id,
        os: "linux",
        online: true,
        approval_status: "approved",
        last_seen_at: new Date(Date.now() - 2 * 3600_000).toISOString(),
        sessions: [],
        ...more,
    }) as TopologyMachine;
const link = (a: string, b: string, ms: number) => ({ a, b, up: true, rtt_ns: ms * 1e6 }) as TopologyLink;

function show(machines: TopologyMachine[], links: TopologyLink[] = [], pageScrolls = false) {
    vi.mocked(fetchTopologySnapshot).mockResolvedValue({
        machines,
        mesh_nodes: [{ node_id: "s", kind: "self" }, ...machines.map((m) => ({ node_id: m.hostname, kind: "agent", host_id: m.host_id }))],
        links,
    } as TopologySnapshot);
    renderWithQueryClient(
        <MemoryRouter>
            <HostTopology project={{ id: "p1", slug: "shop" }} pageScrolls={pageScrolls} />
        </MemoryRouter>,
    );
    return userEvent.setup();
}
// The library hides a card until the browser has measured it, which jsdom
// does not.
const card = (name: string | RegExp) => screen.findByRole("link", { name, hidden: true });

beforeEach(() => {
    vi.mocked(fetchTopologyTraffic).mockResolvedValue({ known: false, links: [] });
    vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(1000);
    vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(360);
});

it("says of each host its system, state, latency and way, and nothing of nodes", async () => {
    show(
        [machine("gw"), machine("db"), machine("old", { online: false }), machine("new", { online: false, approval_status: "pending" })],
        [link("s", "gw", 6), link("gw", "db", 0.4)],
    );
    expect(await card("gw, Linux, Online, 6 ms")).toHaveAttribute("href", "/projects/shop/hosts/id-gw/info");
    await card("db, Linux, Online, <1 ms, connected through gw");
    await card("old, Linux, Offline, 2h ago");
    await card("new, Linux, Pending approval");
    // Not the application that the library makes of it.
    const graph = screen.getByRole("group", { name: "Topology of 4 hosts with 2 connections" });
    expect(graph).toHaveTextContent("Server2 of 4 online");
    expect(graph).not.toHaveTextContent("id-");
});

it("says that a host is behind one that the reader does not see", async () => {
    const user = show([machine("db")], [{ ...link("s", "db", 2), through_another: true }]);
    (await card("db, Linux, Online, 2 ms, connected through another host")).focus();
    await user.keyboard("{Enter}");
    await user.click(within(screen.getByRole("dialog", { name: "db" })).getByRole("button", { name: /^another host/ }));
    expect(screen.getByRole("dialog", { name: "another host ↔ db" })).toHaveTextContent("connected · 2 ms from db to the server and back");
});

it("opens the details of a host, and from there those of its links", async () => {
    const user = show([machine("gw"), machine("db")], [link("s", "gw", 6), link("gw", "db", 2)]);
    (await card(/^gw/)).focus();
    await user.keyboard("{Enter}");
    const host = screen.getByRole("dialog", { name: "gw" });
    expect(host).toHaveTextContent("1 host is connected through this one.");
    expect(within(host).getByRole("link", { name: "Open host" })).toHaveAttribute("href", "/projects/shop/hosts/id-gw/info");
    await user.click(within(host).getByRole("button", { name: /^db/ }));
    expect(screen.getByRole("dialog", { name: "gw ↔ db" })).toHaveTextContent("connected · 2 ms from db to the server and back");
    expect(screen.getAllByRole("dialog")).toHaveLength(1);
});

it("says how much goes over a connection, unless it is quiet", async () => {
    vi.mocked(fetchTopologyTraffic).mockResolvedValue({
        known: true,
        links: [
            { node_id: "gw", to_host: 12 * 1024 ** 2, from_host: 1024 },
            { node_id: "db", to_host: 2048, from_host: 2048 },
        ],
    });
    const user = show([machine("gw"), machine("db")], [link("s", "gw", 6), link("s", "db", 2)]);
    (await card("gw, Linux, Online, 6 ms, 12 MiB/s")).focus();
    await user.keyboard("{Enter}");
    await card("db, Linux, Online, 2 ms");
    const host = screen.getByRole("dialog", { name: "gw" });
    expect(host).toHaveTextContent("To the host12 MiB/s");
    expect(host).toHaveTextContent("From the host1 KiB/s");
});

it("adds to a line what goes on to the hosts behind it, and says what lines look like", async () => {
    vi.mocked(fetchTopologyTraffic).mockResolvedValue({ known: true, links: [{ node_id: "gw", to_host: 1024 ** 2, from_host: 0 }, { node_id: "db", to_host: 2 * 1024 ** 2, from_host: 0 }] });
    show([machine("gw"), machine("db")], [link("s", "gw", 6), link("gw", "db", 300)]);
    await card(/^gw, Linux, Online, 6 ms, 3 MiB\/s/);
    expect(document.body).toHaveTextContent(/Latency<50.*Traffic.*1 MiB\/s.*Offline/);
});

it("shows the way of the host below the pointer, with the others dim", async () => {
    vi.spyOn(window, "matchMedia").mockImplementation((query) => ({ matches: query.includes("hover"), addEventListener: () => {}, removeEventListener: () => {} }) as unknown as MediaQueryList);
    const user = show([machine("gw"), machine("db"), machine("web")], [link("s", "gw", 6), link("gw", "db", 2), link("s", "web", 2)]);
    await user.hover(await card(/^db/));
    await waitFor(async () => expect(await card(/^web/)).toHaveClass("opacity-40"));
    expect(await card(/^gw/)).not.toHaveClass("opacity-40");
    await user.unhover(await card(/^db/));
    expect(await card(/^web/)).not.toHaveClass("opacity-40");
});

const usage = (cpu?: number, memory?: number, disk?: number) => ({ usage: { at: 0, cpu, memory, disk, disk_mount: "/data" } });

it("says what a host uses, and of its disks only that one is nearly full", async () => {
    const user = show(
        [machine("a", usage(0, 41.4, 79)), machine("b", usage(12, 85, 94)), machine("c"), machine("d", { ...usage(50, 50), online: false })],
    );
    expect(await card("a, Linux, Online, CPU 0%, Mem 41%")).toHaveTextContent(/CPU0%Mem41%$/);
    const full = await card("b, Linux, Online, CPU 12%, Mem 85%, Disk 94%");
    expect(within(full).getByText("Disk").parentElement).toHaveClass("text-warning");
    expect(within(full).getByText("CPU").parentElement).not.toHaveClass("text-warning");
    await card("c, Linux, Online");
    await card("d, Linux, Offline, 2h ago");
    (await card(/^a,/)).focus();
    await user.keyboard("{Enter}");
    const host = screen.getByRole("dialog", { name: "a" });
    expect(within(host).getByRole("progressbar", { name: "Fullest disk" })).toHaveAttribute("aria-valuenow", "79");
    expect(host).toHaveTextContent("79%/data");
});

it("leaves out what a narrow card has no room for, but says it", async () => {
    vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(358);
    show([machine("a", usage(12, 85, 94))]);
    expect(await card("a, Linux, Online, CPU 12%, Mem 85%, Disk 94%")).toHaveTextContent(/OnlineMem85%Disk94%$/);
});

it("does not show the usage on the overview, where it could not be read", async () => {
    show([machine("a", usage(12, 85))], [], true);
    expect(await card("a, Linux, Online")).toHaveTextContent(/Online$/);
});

it("counts the hosts that do not fit, with the way to the list", async () => {
    show(Array.from({ length: 300 }, (_, i) => machine(`web-${i}`)));
    expect(await card(/more hosts.*all online$/)).toHaveAttribute("href", "/projects/shop/hosts");
});

it("goes all the way that is asked for, also while it is still moving", async () => {
    show([machine("db"), machine("gw"), machine("web")]);
    await card(/^web/);
    const viewport = document.querySelector<HTMLElement>(".react-flow__viewport")!;
    const zoom = () => Number(/scale\(([\d.]+)\)/.exec(viewport.style.transform)![1]);
    const before = zoom();
    const zoomOut = screen.getByRole("button", { name: "Zoom out" });
    zoomOut.click();
    zoomOut.click();
    await waitFor(() => expect(zoom()).toBeCloseTo(before / ZOOM_STEP ** 2));
});

it("brings hosts with high usage forward, but moves no card by itself", async () => {
    let time = 0;
    const answer = (busy: string[], hosts = 300) =>
        vi.mocked(fetchTopologySnapshot).mockResolvedValue({
            generated_at: String(time++),
            machines: Array.from({ length: hosts }, (_, i) => machine(`web-${i}`, usage(busy.includes(`web-${i}`) ? 95 : 5))),
            mesh_nodes: [],
            links: [],
        } as unknown as TopologySnapshot);
    let client!: QueryClient;
    const Client = () => {
        client = useQueryClient();
        return null;
    };
    const first = () => screen.getAllByRole("link", { hidden: true })[0];
    answer(["web-250"]);
    renderWithQueryClient(
        <MemoryRouter>
            <Client />
            <HostTopology project={{ id: "p1", slug: "shop" }} />
        </MemoryRouter>,
    );
    await card("web-250, Linux, Online, CPU 95%");
    expect(first()).toHaveAccessibleName(/^web-250,/);

    // As each minute: other values, the same places.
    answer(["web-251", "web-252"]);
    await act(() => client.refetchQueries());
    await card(/more hosts.*2 with high usage$/);
    expect(first()).toHaveAccessibleName("web-250, Linux, Online, CPU 5%");

    // The refresh button, with the same values.
    answer(["web-251", "web-252"]);
    await act(() => refreshPage(client));
    await card("web-251, Linux, Online, CPU 95%");
    expect(first()).toHaveAccessibleName(/^web-251,/);

    // A host has gone.
    answer(["web-253"], 299);
    await act(() => client.refetchQueries());
    await card("web-253, Linux, Online, CPU 95%");
    expect(first()).toHaveAccessibleName(/^web-253,/);
});

it("lights a host that takes another way, or is gone, for a moment", async () => {
    let time = 0;
    const answer = (dbOnline: boolean, ...links: TopologyLink[]) =>
        vi.mocked(fetchTopologySnapshot).mockResolvedValue({
            generated_at: String(time++),
            machines: [machine("gw-01"), machine("gw-02"), machine("web"), machine("db", { online: dbOnline })],
            mesh_nodes: [{ node_id: "s", kind: "self" }, ...["gw-01", "gw-02", "web", "db"].map((id) => ({ node_id: id, kind: "agent", host_id: `id-${id}` }))],
            links: [link("s", "gw-01", 6), link("s", "gw-02", 6), ...links],
        } as unknown as TopologySnapshot);
    let client!: QueryClient;
    const Client = () => {
        client = useQueryClient();
        return null;
    };
    answer(true, link("gw-01", "web", 1), link("gw-01", "db", 1));
    renderWithQueryClient(
        <MemoryRouter>
            <Client />
            <HostTopology project={{ id: "p1", slug: "shop" }} />
        </MemoryRouter>,
    );
    await card(/^web, .*connected through gw-01$/);
    const lit = () => [...document.querySelectorAll(".border-danger, .border-text-primary")].map((e) => e.closest("[data-id]")!.getAttribute("data-id")).sort((a, b) => String(a).localeCompare(String(b)));
    expect(lit()).toEqual([]);

    answer(false, link("gw-02", "web", 1));
    await act(() => client.refetchQueries());
    await card(/^web, .*connected through gw-02$/);
    expect(lit()).toEqual(["id-db", "id-web"]);
});

it("says that there are no hosts, though the server is always there", async () => {
    show([]);
    expect(await screen.findByText("No hosts in the topology yet")).toBeVisible();
});
