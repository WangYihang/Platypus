import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    fetchTopologySnapshot: vi.fn(),
    fetchTopologyTraffic: vi.fn(),
}));

import { fetchTopologySnapshot, fetchTopologyTraffic, type TopologyLink, type TopologyMachine, type TopologySnapshot } from "@/lib/api";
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
const link = (a: string, b: string, ms: number) => ({ a, b, up: true, rtt_ns: ms * 1e6, bytes_in: 0, bytes_out: 0, msgs_in: 0, msgs_out: 0 }) as TopologyLink;

function show(machines: TopologyMachine[], links: TopologyLink[] = []) {
    vi.mocked(fetchTopologySnapshot).mockResolvedValue({
        machines,
        mesh_nodes: [{ node_id: "s", kind: "self" }, ...machines.map((m) => ({ node_id: m.hostname, kind: "agent", host_id: m.host_id }))],
        links,
    } as TopologySnapshot);
    renderWithQueryClient(
        <MemoryRouter>
            <HostTopology project={{ id: "p1", slug: "shop" }} />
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

it("opens the details of a host, and from there those of its links", async () => {
    const user = show([machine("gw"), machine("db")], [link("s", "gw", 6), link("gw", "db", 2)]);
    (await card(/^gw/)).focus();
    await user.keyboard("{Enter}");
    const host = screen.getByRole("dialog", { name: "gw" });
    expect(within(host).getByRole("link", { name: "Open host" })).toHaveAttribute("href", "/projects/shop/hosts/id-gw/info");
    await user.click(within(host).getByRole("button", { name: /^db/ }));
    expect(screen.getByRole("dialog", { name: "gw ↔ db" })).toHaveTextContent("connected · 2 ms round trip");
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

it("counts the hosts that do not fit, with the way to the list", async () => {
    show(Array.from({ length: 300 }, (_, i) => machine(`web-${i}`)));
    expect(await card(/more hosts.*all online$/)).toHaveAttribute("href", "/projects/shop/hosts");
});

it("says that there are no hosts, though the server is always there", async () => {
    show([]);
    expect(await screen.findByText("No hosts in the topology yet")).toBeVisible();
});
