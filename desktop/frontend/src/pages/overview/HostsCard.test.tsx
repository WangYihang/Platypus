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

const NONE = { hosts: 0, online: 0 };
const PLACES: HostPlaces = {
    places: [
        { id: "CN|江苏省|苏州市", country: "中国", country_code: "CN", province: "江苏省", city: "苏州市", precision: "city", lat: 31, lon: 120, hosts: 3, online: 2 },
    ],
    no_address: { hosts: 2, online: 1 },
    unknown: NONE,
    database: true,
};
const GRAPH = {
    machines: [{ host_id: "h1", hostname: "web-1", sessions: [] }],
    mesh_nodes: [{ node_id: "n1", kind: "agent", host_id: "h1" }],
    links: [],
} as unknown as TopologySnapshot;

const source = (over: Partial<Source<HostSummary>>) => ({ data: undefined, error: null, refetch: vi.fn(), ...over }) as Source<HostSummary>;
const approved = (n: number) => source({ data: { approved: n } as HostSummary });

function show(hosts = approved(5)) {
    renderWithQueryClient(
        <MemoryRouter>
            <HostsCard project={{ id: "p1", slug: "shop", name: "Shop" } as Project} hosts={hosts} />
        </MemoryRouter>,
    );
    return userEvent.setup();
}
const tab = (name: string) => screen.getByRole("tab", { name });
const map = () => screen.findByRole("group", { name: /^Map of the hosts/ }, { timeout: 5000 });
const graph = () => screen.findByRole("group", { name: "Topology of 1 host with 0 connections" }, { timeout: 5000 });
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
    it("starts with the map, switches to the topology and remembers it, loading only what is shown", async () => {
        const user = show();
        await map();
        expect(fullView()).toHaveAttribute("href", "/projects/shop/hosts/map");
        expect(fetchTopologySnapshot).not.toHaveBeenCalled();

        await user.click(tab("Topology"));
        await graph();
        expect(screen.queryByRole("group", { name: /^Map/ })).not.toBeInTheDocument();
        expect(fullView()).toHaveAttribute("href", "/projects/shop/hosts/topology");
        expect(readPreference("ui.overview.hosts")).toBe("topology");
        expect(listHostPlaces).toHaveBeenCalledTimes(1);
    });

    it("opens on the remembered topology without asking for the places", async () => {
        writePreference("ui.overview.hosts", "topology");
        show();
        await graph();
        expect(tab("Topology")).toHaveAttribute("aria-selected", "true");
        expect(listHostPlaces).not.toHaveBeenCalled();
    });

    it("opens the hosts of a marker, and closes them with the focus back on the map", async () => {
        const user = show();
        await user.click(within(await map()).getByRole("button", { name: /^苏州市/ }));
        const places = screen.getByRole("region", { name: "Places" });
        expect(await within(places).findByRole("link", { name: "web-1" })).toHaveAttribute("href", "/projects/shop/hosts/h1/info");
        expect(within(places).getByRole("heading", { name: "苏州市" })).toHaveFocus();
        await user.click(within(places).getByRole("button", { name: "Close places" }));
        expect(places).not.toBeInTheDocument();
        expect(await map()).toHaveFocus();
    });

    it("lists every place, and the hosts that are at none", async () => {
        const user = show();
        await user.click(await screen.findByRole("button", { name: "1 place, 2 hosts not on the map" }, { timeout: 5000 }));
        expect(screen.getByRole("button", { name: "No public address, 2 hosts, 1 online" })).toBeVisible();
    });

    it("says that no host has a known place, with the topology one click away", async () => {
        vi.mocked(listHostPlaces).mockResolvedValue({ ...PLACES, places: [], unknown: { hosts: 1, online: 1 } });
        const user = show();
        expect(await screen.findByText("No host has a known place", {}, { timeout: 5000 })).toBeVisible();
        expect(
            screen.getByText("The server sees no public address of 2 hosts. The location database does not know the address of 1 host."),
        ).toBeVisible();
        await user.click(screen.getByRole("button", { name: "Show topology" }));
        await graph();
    });

    it("offers the topology without a location database, too", async () => {
        vi.mocked(listHostPlaces).mockResolvedValue({ ...PLACES, places: [], database: false });
        show();
        expect(await screen.findByText("The location database is not installed", {}, { timeout: 5000 })).toBeVisible();
        expect(screen.getByRole("button", { name: "Show topology" })).toBeVisible();
    });

    it.each(["map", "topology"] as const)("says that the %s could not be loaded, and tries again", async (view) => {
        writePreference("ui.overview.hosts", view);
        const asked = view === "map" ? vi.mocked(listHostPlaces) : vi.mocked(fetchTopologySnapshot);
        asked.mockRejectedValueOnce(new ApiError(500, '{"error":"boom"}'));
        const user = show();
        expect(await screen.findByRole("alert", {}, { timeout: 5000 })).toHaveTextContent("Could not load");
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
