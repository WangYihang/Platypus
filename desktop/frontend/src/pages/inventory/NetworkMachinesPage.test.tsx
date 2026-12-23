import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

import type { NetworkMachine, NetworkMachinesPage as MachinesPage } from "@/lib/api";

vi.mock("@/layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "test-project", name: "Test Project" }),
}));
vi.mock("@/lib/useAccess", () => ({ useAccess: () => ({ can: () => true }) }));
vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    listNetworkMachines: vi.fn(),
    markNetworkMachine: vi.fn(),
}));

import { listNetworkMachines, markNetworkMachine } from "@/lib/api";
import NetworkMachinesPage from "./NetworkMachinesPage";

const list = vi.mocked(listNetworkMachines);
const MAC = "00:00:5e:00:53:0a";

const machine = (over: Partial<NetworkMachine> = {}): NetworkMachine => ({
    mac: MAC,
    addresses: [{ address: "192.0.2.10", first_seen_unix: 1_690_000_000, last_seen_unix: 1_700_000_000 }],
    first_seen_unix: 1_690_000_000,
    last_seen_unix: 1_700_000_000,
    seen_by: [{ id: "h1", name: "web-01" }],
    seen_by_total: 1,
    state: "no_agent",
    ...over,
});

function renderPage(page: Partial<MachinesPage>, url = "/") {
    list.mockResolvedValue({ items: [], counts: {}, kept: 0, limit: 10_000, collecting: true, can_mark: true, ...page });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <MemoryRouter initialEntries={[url]}>
                <NetworkMachinesPage />
            </MemoryRouter>
        </QueryClientProvider>,
    );
}

const asked = () => list.mock.calls.at(-1)?.[1];

describe("NetworkMachinesPage", () => {
    beforeEach(() => vi.clearAllMocks());

    it("leaves out machines with an agent, says how many, and shows them on demand", async () => {
        renderPage({ items: [machine()], counts: { no_agent: 1, agent: 3 }, kept: 4 });
        expect(await screen.findByText("192.0.2.10")).toBeInTheDocument();
        expect(asked()?.state).not.toContain("agent");
        expect(screen.getByText(/3 machines that have an agent are left out/)).toBeInTheDocument();
        fireEvent.click(screen.getByRole("button", { name: "Show all" }));
        await waitFor(() => expect(asked()?.state).toContain("agent"));
        expect(screen.queryByText(/left out/)).not.toBeInTheDocument();
    });

    it("says that nothing is collected, not that there is nothing", async () => {
        renderPage({ collecting: false });
        expect(await screen.findByText("Neighbours are not collected")).toBeInTheDocument();
        expect(screen.getByRole("link", { name: "Open data collection" })).toHaveAttribute(
            "href",
            "/projects/test-project/settings/collection",
        );
        expect(screen.getByText("No machines yet")).toBeInTheDocument();
    });

    it("says so when the list is full, and when only machines with an agent were seen", async () => {
        renderPage({ kept: 10_000, counts: { agent: 10_000 } });
        expect(await screen.findByText("The list is full")).toBeInTheDocument();
        expect(screen.getByText("Every machine seen has an agent")).toBeInTheDocument();
    });

    it("explains one MAC with many addresses", async () => {
        const addresses = Array.from({ length: 100 }, (_, i) => ({ address: `192.0.2.${i + 1}`, first_seen_unix: 1_690_000_000, last_seen_unix: 1_700_000_000 }));
        renderPage({ items: [machine({ addresses, made_up: true })], counts: { no_agent: 1 }, kept: 1 });
        fireEvent.click(await screen.findByText("192.0.2.1"));
        expect(await screen.findByText(/probably answers for other machines/)).toBeInTheDocument();
        expect(screen.getByText(/Only the last 100 addresses are kept/)).toBeInTheDocument();
        expect(screen.getByText(/Software chose this MAC/)).toBeInTheDocument();
    });

    it("marks a machine with a note, and takes the mark back", async () => {
        const { unmount } = renderPage({ items: [machine()], counts: { no_agent: 1 }, kept: 1 });
        fireEvent.click(await screen.findByRole("button", { name: "Mark as expected" }));
        const dialog = within(await screen.findByRole("dialog"));
        fireEvent.change(dialog.getByLabelText("What it is"), { target: { value: " Printer " } });
        fireEvent.click(dialog.getByRole("button", { name: "Mark as expected" }));
        await waitFor(() => expect(markNetworkMachine).toHaveBeenCalledWith("p1", MAC, { expected: true, note: "Printer" }));
        unmount();

        renderPage({ items: [machine({ state: "expected", note: "Printer" })], counts: { expected: 1 }, kept: 1 });
        fireEvent.click(await screen.findByRole("button", { name: /Change the note/ }));
        const change = within(await screen.findByRole("dialog"));
        fireEvent.click(change.getByRole("button", { name: "Remove mark" }));
        expect(change.getByText(/the note is deleted/)).toBeInTheDocument();
        fireEvent.click(change.getByRole("button", { name: "Remove mark" }));
        await waitFor(() => expect(markNetworkMachine).toHaveBeenLastCalledWith("p1", MAC, { expected: false, note: "" }));
    });

    it("offers no marking to who may not", async () => {
        renderPage({ items: [machine()], counts: { no_agent: 1 }, kept: 1, can_mark: false });
        await screen.findByText("192.0.2.10");
        expect(screen.queryByRole("button", { name: "Mark as expected" })).not.toBeInTheDocument();
    });
});
