import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

vi.mock("@/layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "shop", name: "Shop" }),
}));
vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    listHostPlaces: vi.fn(),
    listHostPage: vi.fn(),
}));

import { type Host, type HostPlace, type HostPlaces, listHostPage, listHostPlaces } from "@/lib/api";
import { readPreference } from "@/lib/preferences";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import MapPanel from "./MapPanel";

const place = (over: Partial<HostPlace>): HostPlace => ({
    id: `${over.country_code}|${over.province ?? ""}|${over.city ?? ""}`,
    country: "",
    country_code: "",
    precision: "city",
    lat: 0,
    lon: 0,
    hosts: 1,
    online: 1,
    alerts: 0,
    ...over,
});
const SUZHOU = place({ country: "中国", country_code: "CN", province: "江苏省", city: "苏州市", lat: 31, lon: 120, hosts: 3, online: 2, alerts: 2, worst_alert: "high" });
const NEW_YORK = place({ country: "United States", country_code: "US", province: "New York", precision: "province", lat: 42, lon: -74, online: 0 });
const NONE = { hosts: 0, online: 0, alerts: 0 };

async function show(over: Partial<HostPlaces> = {}) {
    vi.mocked(listHostPlaces).mockResolvedValue({
        places: [SUZHOU, NEW_YORK],
        no_address: { hosts: 5, online: 3, alerts: 0 },
        unknown: NONE,
        through_others: 0,
        database: true,
        ...over,
    });
    renderWithQueryClient(
        <MemoryRouter>
            <MapPanel />
        </MemoryRouter>,
    );
    await waitFor(() => expect(screen.queryByRole("status")).not.toBeInTheDocument());
    return userEvent.setup();
}
const list = () => within(screen.getByRole("region", { name: "Places" }));
const map = () => within(screen.getByRole("group", { name: /^Map of the hosts/ }));

beforeEach(() => {
    localStorage.clear();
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
    vi.mocked(listHostPage).mockResolvedValue({ items: [], next: undefined } as never);
});

describe("MapPanel", () => {
    it("names every place on the map and in the list, and counts the hosts at none", async () => {
        await show();
        expect(map().getByRole("button", { name: "苏州市, 3 hosts, 2 online, 2 open alerts, the worst high" })).toBeVisible();
        expect(map().getByRole("button", { name: "New York, city not known, 1 host, 0 online" })).toBeVisible();
        expect(list().getByRole("button", { name: "苏州市, 江苏省 · 中国, 3 hosts, 2 online, 2 open alerts, the worst high" })).toBeVisible();
        expect(list().getByRole("button", { name: "No public address, 5 hosts, 3 online" })).toBeVisible();
        expect(list().queryByText("Unknown place")).not.toBeInTheDocument();
    });

    it("lists the hosts of a place from its marker, and goes back to all", async () => {
        const web = { id: "h1", hostname: "web-1", online: true, approval_status: "approved", last_seen_at: new Date().toISOString() };
        vi.mocked(listHostPage).mockResolvedValue({ items: [web as Host] } as never);
        const user = await show();
        await user.click(map().getByRole("button", { name: /^苏州市/ }));
        expect(await list().findByRole("link", { name: "web-1" })).toBeVisible();
        expect(vi.mocked(listHostPage).mock.lastCall?.[1]).toMatchObject({ place: "CN|江苏省|苏州市" });
        expect(map().getByRole("button", { name: /^苏州市/ })).toHaveAttribute("aria-pressed", "true");
        await user.click(list().getByRole("button", { name: "All places" }));
        expect(list().getByRole("heading", { name: "2 places" })).toHaveFocus();
    });

    it("lists the hosts without a public address", async () => {
        const user = await show();
        await user.click(list().getByRole("button", { name: /^No public address/ }));
        expect(vi.mocked(listHostPage).mock.lastCall?.[1]).toMatchObject({ place: "no_address" });
    });

    it("switches to the globe, which hides its far side, and remembers it", async () => {
        const user = await show();
        expect(screen.getByRole("radio", { name: "Flat" })).toBeChecked();
        await user.click(screen.getByRole("radio", { name: "Globe" }));
        await waitFor(() => expect(map().queryByRole("button", { name: /^New York/ })).not.toBeInTheDocument());
        expect(map().getByRole("button", { name: /^苏州市/ })).toBeVisible();
        expect(list().getByRole("button", { name: /^New York/ })).toBeVisible();
        expect(readPreference("ui.hosts.map")).toBe("globe");
        // Picking a place in the list turns the globe to it.
        await user.click(list().getByRole("button", { name: /^New York/ }));
        await waitFor(() => expect(map().queryByRole("button", { name: /^苏州市/ })).not.toBeInTheDocument());
        expect(map().getByRole("button", { name: /^New York/ })).toBeVisible();
    });

    it("says that there is no location database instead of showing an empty map", async () => {
        await show({ places: [], database: false });
        expect(screen.getByText("The location database is not installed")).toBeVisible();
        expect(screen.queryByRole("group")).not.toBeInTheDocument();
    });

    it("says that no place is known, with the hosts still counted", async () => {
        await show({ places: [], unknown: { hosts: 2, online: 0, alerts: 0 } });
        expect(screen.getByText("No host has an address with a known place.")).toBeVisible();
        expect(list().getByRole("button", { name: "Unknown place, 2 hosts, 0 online" })).toBeVisible();
    });
});
