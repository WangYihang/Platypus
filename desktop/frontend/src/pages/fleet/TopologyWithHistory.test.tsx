import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    fetchTopologySnapshot: vi.fn(),
    fetchTopologyTraffic: vi.fn(),
    fetchTopologyHistory: vi.fn(),
}));

import { machinesOf, NIGHT, outage } from "@/components/topology/past/testdata/links";
import { fetchTopologyHistory, fetchTopologySnapshot, fetchTopologyTraffic, type TopologyHistory, type TopologySnapshot } from "@/lib/api";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import TopologyWithHistory from "./TopologyWithHistory";

const HOUR = 3_600_000;
/** The morning after. */
const NOW = NIGHT + 6 * HOUR;
const media = (...matching: string[]) => vi.spyOn(window, "matchMedia").mockImplementation((query) => ({ matches: matching.includes(query), addEventListener() {}, removeEventListener() {} }) as unknown as MediaQueryList);

function show(more: Partial<TopologyHistory> = {}) {
    vi.mocked(fetchTopologyTraffic).mockResolvedValue({ known: false, links: [] });
    vi.mocked(fetchTopologySnapshot).mockResolvedValue({
        generated_at: new Date(NOW).toISOString(), machines: [...machinesOf(outage()).values()], mesh_nodes: [{ node_id: "server", kind: "self" }], links: [],
    } as unknown as TopologySnapshot);
    vi.mocked(fetchTopologyHistory).mockImplementation((_, from, to) => Promise.resolve({ from: new Date(from).toISOString(), to: new Date(to).toISOString(), networks: {}, ...outage(), ...more }));
    renderWithQueryClient(
        <MemoryRouter>
            <TopologyWithHistory project={{ id: "p1", slug: "shop" }} />
        </MemoryRouter>,
    );
    return userEvent.setup();
}
const bar = () => screen.findByRole("slider", { name: "Time" });
const at = async () => (await bar()).getAttribute("aria-valuetext");

beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"], now: NOW });
    media("(prefers-reduced-motion: reduce)");
    vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(1000);
    vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(480);
    Object.assign(Element.prototype, { setPointerCapture() {} });
});

it("goes with the arrow keys from change to change, and back to now", async () => {
    const user = show();
    expect(await at()).toBe("Now");
    expect(screen.queryByText("Looking at the past")).toBeNull();
    (await bar()).focus();
    await user.keyboard("{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}");
    expect(await at()).toBe("25 Dec 03:10:00");
    expect(screen.getByText("Looking at the past")).toBeVisible();
    expect(within(screen.getByRole("region", { name: "Changes in 24 hours" })).getByRole("button", { current: true })).toHaveTextContent("gw-01 went offline, and with it 15 hosts connected through it");
    expect(screen.getByRole("group", { name: "Topology of 18 hosts with 2 connections" })).toHaveTextContent("Server2 of 18 online");
    await user.keyboard("{ArrowRight}");
    expect(await at()).toBe("25 Dec 03:10:09");
    await user.keyboard("{Shift>}{ArrowRight}{/Shift}");
    expect(await at()).toBe("25 Dec 03:20:09");
    await user.keyboard("{Escape}");
    expect(await at()).toBe("Now");
});

it("goes to the time and host that one clicks in the list, and marks its way", async () => {
    const user = show();
    await user.click(await screen.findByRole("button", { name: "Changes 4" }));
    await user.click(screen.getByRole("button", { name: /14 hosts changed to a connection through gw-02/ }));
    await user.click(screen.getByRole("button", { name: /^03:10:06web-07/ }));
    expect(await at()).toBe("25 Dec 03:10:06");
    const card = (name: string) => screen.getByRole("link", { name: new RegExp(`^${name},`), hidden: true });
    expect([card("web-07"), card("gw-02"), card("web-08")].map((c) => c.classList.contains("opacity-40"))).toEqual([false, false, true]);
    expect(card("web-07")).toHaveAccessibleName(/Online, 42 ms, connected through gw-02$/);
});

it("plays to the end, step by step where motion is not wanted", async () => {
    let frame: FrameRequestCallback = () => {};
    vi.spyOn(window, "requestAnimationFrame").mockImplementation((next) => ((frame = next), 1));
    const user = show();
    await user.click(await screen.findByRole("button", { name: "Play" }));
    const seen = new Set<string | null>();
    for (let ms = 0; screen.queryByRole("button", { name: "Pause" }) && ms < 60_000; ms += 250) {
        fireEvent(window, new Event("x"));
        const next = frame;
        await waitFor(() => next(ms));
        seen.add(await at());
    }
    expect([...seen]).toEqual(["25 Dec 03:05:00", "25 Dec 03:10:00", "25 Dec 03:10:05", "25 Dec 03:10:09", "25 Dec 03:40:00", "25 Dec 03:40:03", "25 Dec 03:41:00", "25 Dec 03:45:20"]);
});

it("says when something last changed, if that was long ago", async () => {
    const quiet = outage().links.map((l) => ({ ...l, start: new Date(NIGHT - 200 * HOUR).toISOString(), end: undefined }));
    const user = show({ links: quiet.filter((l, i) => quiet.findIndex((x) => x.host_id === l.host_id) === i) });
    await user.click(await screen.findByRole("button", { name: "The last one: 16 Dec 19:00" }));
    expect(await at()).toBe("16 Dec 19:00:00");
    // The bar goes there, too.
    await waitFor(() => expect(vi.mocked(fetchTopologyHistory).mock.lastCall![1]).toBeLessThan(NIGHT - 200 * HOUR));
});

it("says of whom only the latest is listed", async () => {
    const user = show({ cut: ["web-07"] });
    await user.click(await screen.findByRole("button", { name: /^Changes/ }));
    expect(screen.getByRole("region", { name: "Changes in 24 hours" })).toHaveTextContent("web-07 connected more than 200 times. Of each host, only the latest 200 connections are listed.");
});

it("shows the topology of now where the history cannot be drawn, and tries again", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    const user = show({ links: [null] as unknown as TopologyHistory["links"] });
    expect(await screen.findByText("The history could not be shown")).toBeVisible();
    expect(await screen.findByRole("link", { name: /^gw-01,/, hidden: true })).toBeInTheDocument();
    vi.mocked(fetchTopologyHistory).mockImplementation((_, from, to) => Promise.resolve({ from: new Date(from).toISOString(), to: new Date(to).toISOString(), networks: {}, ...outage() }));
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(await at()).toBe("Now");
});

it("shows a shorter time where there are too many changes to list them", async () => {
    show({ counts: Array.from({ length: 300 }, () => 20), links: [outage().links[0]!] });
    const track = await bar();
    vi.spyOn(track, "getBoundingClientRect").mockReturnValue({ left: 0, width: 240 } as DOMRect);
    fireEvent.pointerDown(track, { clientX: 120, pointerId: 1 });
    expect(await at()).toBe("24 Dec 21:00:00");
    expect(screen.getByRole("combobox", { name: "Time range" })).toHaveTextContent("1 hour");
    expect(screen.getByRole("region", { name: "Changes in 1 hour" })).toHaveTextContent("There are too many changes to list them.");
});

it("has the bar above the picture on a phone, and rows in place of cards", async () => {
    media("(max-width: 767px)", "(prefers-reduced-motion: reduce)");
    const user = show();
    (await bar()).focus();
    await user.keyboard("{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}");
    const gateway = screen.getByRole("button", { name: /^gw-01/ });
    expect((await bar()).compareDocumentPosition(gateway) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.getByText(/^15 hosts behind it/)).toHaveTextContent("15 hosts behind it · 15 offline");
    expect(screen.getByRole("button", { name: "web-01 · Offline" })).toBeInTheDocument();
});
