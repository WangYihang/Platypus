import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    listHostPlaces: vi.fn(),
    listHostPage: vi.fn(),
    fetchTopologySnapshot: vi.fn(),
    fetchTopologyTraffic: vi.fn().mockResolvedValue({ known: false, links: [] }),
}));
// It has a test of its own.
vi.mock("@/components/topology/HostGraph", () => ({
    default: ({ label }: { label: string }) => <div role="group" aria-label={label} />,
}));

import {
    fetchTopologySnapshot,
    type HostCount,
    type HostPlace,
    type HostPlaces,
    type HostSummary,
    listHostPage,
    listHostPlaces,
    type Project,
    type TopologySnapshot,
} from "@/lib/api";
import { ApiError } from "@/lib/apiError";
import { readPreference, writePreference } from "@/lib/preferences";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import type { Source } from "./attention";
import HostsCard from "./HostsCard";

const NONE = { hosts: 0, online: 0, alerts: 0 };
const place = (city: string, lon: number, over: Partial<HostPlace>): HostPlace => ({
    id: `CN|${city}`, country: "中国", country_code: "CN", city, precision: "city", lat: 31, lon, hosts: 1, online: 1, alerts: 0, ...over,
});
const PLACES: HostPlaces = {
    places: [
        place("上海市", 121, { hosts: 4, online: 4 }),
        place("苏州市", 120, { hosts: 3, online: 2, alerts: 2, worst_alert: "high" }),
        place("武汉市", 114, { online: 0 }),
    ],
    no_address: { hosts: 2, online: 1, alerts: 1, worst_alert: "low" },
    unknown: NONE,
    through_others: 0,
    database: true,
};
const GRAPH = {
    machines: [{ host_id: "h1", hostname: "web-1", sessions: [] }],
    mesh_nodes: [{ node_id: "n1", kind: "agent", host_id: "h1" }],
    links: [],
} as unknown as TopologySnapshot;

const source = (over: Partial<Source<HostSummary>>) => ({ data: undefined, error: null, refetch: vi.fn(), ...over }) as Source<HostSummary>;
const approved = (n: number) => source({ data: { approved: n } as HostSummary });

const renderCard = (hosts = approved(5)) =>
    renderWithQueryClient(
        <MemoryRouter>
            <HostsCard project={{ id: "p1", slug: "shop", name: "Shop" } as Project} hosts={hosts} />
        </MemoryRouter>,
    );
function show(hosts = approved(5)) {
    renderCard(hosts);
    return userEvent.setup();
}
const tab = (name: string) => screen.getByRole("tab", { name });
const map = () => screen.findByRole("group", { name: /^Map of the hosts/ }, { timeout: 5000 });
const graph = () => screen.findByRole("group", { name: "Topology of 1 host with 0 connections" }, { timeout: 5000 });
const places = () => within(screen.getByRole("region", { name: "Places" }));
const fullView = () => screen.getByRole("link", { name: "Open full view" });

beforeEach(() => {
    localStorage.clear();
    vi.clearAllMocks();
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(null);
    vi.spyOn(Element.prototype, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 800, 500));
    vi.stubGlobal(
        "ResizeObserver",
        class {
            observe() {}
            unobserve() {}
            disconnect() {}
        },
    );
    vi.mocked(listHostPlaces).mockResolvedValue(PLACES);
    vi.mocked(fetchTopologySnapshot).mockResolvedValue(GRAPH);
    vi.mocked(listHostPage).mockResolvedValue({ items: [{ id: "h1", hostname: "web-1", online: true }] } as never);
});

describe("<HostsCard>", () => {
    it("starts with the map of hosts in several places, and remembers what is chosen instead", async () => {
        const user = show();
        await map();
        expect(tab("Flat")).toHaveAttribute("aria-selected", "true");
        expect(fullView()).toHaveAttribute("href", "/projects/shop/hosts/map");
        expect(fetchTopologySnapshot).not.toHaveBeenCalled();

        await user.click(tab("Topology"));
        await graph();
        expect(screen.queryByRole("group", { name: /^Map/ })).not.toBeInTheDocument();
        expect(fullView()).toHaveAttribute("href", "/projects/shop/hosts/topology");
        expect(readPreference("ui.overview.hosts")).toBe("topology");
        await user.click(tab("Globe"));
        await map();
        expect(readPreference("ui.overview.hosts")).toBe("globe");
        // The view that fits the hosts is no choice, but leaves it to them again.
        await user.click(tab("Flat"));
        expect(readPreference("ui.overview.hosts")).toBe("auto");
    });

    it("starts with the topology of hosts that are mostly behind others or in one place, unless the map was chosen", async () => {
        vi.mocked(listHostPlaces).mockResolvedValue({ ...PLACES, through_others: 6 });
        const { unmount } = renderCard();
        await graph();
        expect(tab("Topology")).toHaveAttribute("aria-selected", "true");
        unmount();
        writePreference("ui.overview.hosts", "flat");
        renderCard();
        await map();
    });

    it("lists the places in numbers, those where something is wrong first", async () => {
        show();
        await map();
        const rows = places().getAllByRole("row").map((r) => [...r.children].map((c) => c.textContent));
        expect(rows).toEqual([
            ["Place", "Hosts", "Offline", "Alerts"],
            ["苏州市", "3", "1", "2"],
            ["武汉市", "1", "1", "0"],
            ["上海市", "4", "0", "0"],
            ["Unknown location", "2", "1", "1"],
        ]);
        expect(places().getByRole("button", { name: "苏州市, 中国, 3 hosts, 2 online, 2 open alerts, the worst high" })).toBeVisible();
    });

    it("has no column for alerts that an older server does not count", async () => {
        vi.mocked(listHostPlaces).mockResolvedValue({ ...PLACES, no_address: { hosts: 0, online: 0 } as HostCount });
        show();
        await map();
        expect(places().queryByRole("columnheader", { name: "Alerts" })).not.toBeInTheDocument();
    });

    it("opens the hosts of a place from the list or its marker, and goes back with the focus where it was", async () => {
        const user = show();
        await map();
        await user.click(places().getByRole("button", { name: /^苏州市/ }));
        expect(await places().findByRole("link", { name: "web-1" })).toHaveAttribute("href", "/projects/shop/hosts/h1/info");
        expect(places().getByRole("heading", { name: "苏州市" })).toHaveFocus();
        await user.click(places().getByRole("button", { name: "All places" }));
        expect(places().getByRole("button", { name: /^苏州市/ })).toHaveFocus();
        await user.click(within(await map()).getByRole("button", { name: /^武汉市/ }));
        expect(places().getByRole("heading", { name: "武汉市" })).toHaveFocus();
    });

    it("opens the hosts at no known place", async () => {
        const user = show();
        await map();
        await user.click(places().getByRole("button", { name: /^Unknown location/ }));
        expect(places().getByRole("heading", { name: "No public address" })).toHaveFocus();
        expect(vi.mocked(listHostPage).mock.lastCall?.[1]).toMatchObject({ place: "no_address" });
    });

    it("says that no host has a known place, with the topology one click away", async () => {
        writePreference("ui.overview.hosts", "flat");
        vi.mocked(listHostPlaces).mockResolvedValue({ ...PLACES, places: [], unknown: { hosts: 1, online: 1, alerts: 0 } });
        const user = show();
        expect(await screen.findByText("No host has a known place", {}, { timeout: 5000 })).toBeVisible();
        expect(
            screen.getByText("The server sees no public address of 2 hosts. The location database does not know the address of 1 host."),
        ).toBeVisible();
        await user.click(screen.getByRole("button", { name: "Show topology" }));
        await graph();
    });

    it("offers the topology without a location database, too", async () => {
        writePreference("ui.overview.hosts", "flat");
        vi.mocked(listHostPlaces).mockResolvedValue({ ...PLACES, places: [], database: false });
        show();
        expect(await screen.findByText("The location database is not installed", {}, { timeout: 5000 })).toBeVisible();
        expect(screen.getByRole("button", { name: "Show topology" })).toBeVisible();
    });

    it.each(["map", "topology"] as const)("says that the %s could not be loaded, and tries again", async (view) => {
        writePreference("ui.overview.hosts", view);
        const asked = view === "map" ? vi.mocked(listHostPlaces) : vi.mocked(fetchTopologySnapshot);
        asked.mockRejectedValue(new ApiError(500, '{"error":"boom"}'));
        const user = show();
        expect(await screen.findByRole("alert", {}, { timeout: 5000 })).toHaveTextContent("Could not load");
        vi.mocked(listHostPlaces).mockResolvedValue(PLACES);
        vi.mocked(fetchTopologySnapshot).mockResolvedValue(GRAPH);
        await user.click(screen.getByRole("button", { name: "Retry" }));
        await (view === "map" ? map() : graph());
    });

    it("is not there without hosts, and asks for nothing before it knows of any", async () => {
        show(approved(0));
        expect(screen.queryByRole("region")).not.toBeInTheDocument();
        show(source({}));
        expect(screen.getByTestId("overview-skeleton")).toBeVisible();
        await waitFor(() => expect(listHostPlaces).not.toHaveBeenCalled());
    });
});
