import { beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ReactNode } from "react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

vi.mock("../../lib/api", async (importOriginal) => {
    const real = await importOriginal<typeof import("../../lib/api")>();
    return { ...real, approveHost: vi.fn(), getHost: vi.fn(), replaceHost: vi.fn() };
});

vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "p1" }) }));

import { approveHost, getHost, replaceHost } from "../../lib/api";
import type { Host } from "../../lib/api";
import { ApproveButton, MachineIDHolder, PendingConflict, Reinstalled } from "./HostConflict";

// A pending host whose agent claims another host's machine id is shown
// as a conflict, and Approve makes the admin choose: a new host, or
// replace the existing one.

function host(extra: Partial<Host> = {}): Host {
    return {
        id: "h-new",
        project_id: "p1",
        fingerprint: "fp-conflict-1",
        fingerprint_fallback: true,
        forwards_ports: false,
        serves_ssh: false,
        takes_files: false,
        look_only: false,
        hostname: "newcomer",
        first_seen_at: new Date().toISOString(),
        last_seen_at: new Date().toISOString(),
        approval_status: "pending",
        online: false,
        ...extra,
    };
}

const victim: Host = {
    id: "h-victim",
    project_id: "p1",
    machine_id: "m-victim",
    fingerprint: "m-victim",
    fingerprint_fallback: false,
    forwards_ports: false,
    serves_ssh: false,
    takes_files: false,
    look_only: false,
    hostname: "db-01",
    first_seen_at: new Date().toISOString(),
    last_seen_at: new Date().toISOString(),
    approval_status: "approved",
    online: true,
};

function renderPending(h: Host, onApprove = vi.fn()) {
    show(
        <>
            <PendingConflict host={h} />
            <ApproveButton host={h} disabled={false} approving={false} onApprove={onApprove} data-testid="approve" />
        </>,
    );
    return { onApprove };
}

const Where = () => <output>{useLocation().pathname}</output>;

function show(ui: ReactNode) {
    const client = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    function Wrapper({ children }: { children: ReactNode }) {
        return (
            <QueryClientProvider client={client}>
                <MemoryRouter>{children}</MemoryRouter>
            </QueryClientProvider>
        );
    }
    render(ui, { wrapper: Wrapper });
}

beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(getHost).mockResolvedValue(victim);
    vi.mocked(replaceHost).mockResolvedValue(undefined);
});

describe("host identity conflict", () => {
    it("shows which host the pending host conflicts with", async () => {
        renderPending(host({ conflict_host_id: "h-victim", conflict_field: "machine_id" }));
        const badge = await screen.findByTestId("host-conflict-badge");
        await waitFor(() => expect(badge).toHaveTextContent("machine id matches host db-01"));
        expect(getHost).toHaveBeenCalledWith("p1", "h-victim");
    });

    it("asks before approving, and approves as a new host", async () => {
        const user = userEvent.setup();
        const { onApprove } = renderPending(host({ conflict_host_id: "h-victim", conflict_field: "machine_id" }));
        await user.click(screen.getByTestId("approve"));
        expect(onApprove).not.toHaveBeenCalled();
        await screen.findByTestId("host-conflict-dialog");
        await user.click(screen.getByTestId("host-conflict-approve-new"));
        expect(onApprove).toHaveBeenCalledTimes(1);
        expect(replaceHost).not.toHaveBeenCalled();
    });

    it("replaces the existing host when chosen", async () => {
        const user = userEvent.setup();
        const { onApprove } = renderPending(host({ conflict_host_id: "h-victim", conflict_field: "machine_id" }));
        await user.click(screen.getByTestId("approve"));
        const replace = await screen.findByTestId("host-conflict-replace");
        await waitFor(() => expect(replace).toHaveTextContent("Replace db-01"));
        await user.click(replace);
        await waitFor(() => expect(replaceHost).toHaveBeenCalledWith("p1", "h-new", "h-victim", ""));
        expect(onApprove).not.toHaveBeenCalled();
    });

    it.each([[true, "/projects/p1/hosts/h-victim/info"], [false, "/"]])("opens the host that stays, on the page of the other: %s", async (opensReplaced, path) => {
        const user = userEvent.setup();
        const pending = host({ conflict_host_id: "h-victim", conflict_field: "hardware_id" });
        show(<><ApproveButton host={pending} disabled={false} approving={false} onApprove={vi.fn()} opensReplaced={opensReplaced} /><Where /></>);
        await user.click(screen.getByRole("button", { name: "Approve…" }));
        await user.click(await screen.findByTestId("host-conflict-replace"));
        await waitFor(() => expect(screen.queryByTestId("host-conflict-dialog")).not.toBeInTheDocument());
        expect(screen.getByRole("status").textContent).toBe(path);
    });

    it("approves a host without a conflict directly", async () => {
        const user = userEvent.setup();
        const { onApprove } = renderPending(host({ machine_id: "m-new" }));
        expect(screen.queryByTestId("host-conflict-badge")).not.toBeInTheDocument();
        await user.click(screen.getByTestId("approve"));
        expect(onApprove).toHaveBeenCalledTimes(1);
        expect(screen.queryByTestId("host-conflict-dialog")).not.toBeInTheDocument();
        expect(getHost).not.toHaveBeenCalled();
    });
});

// A host that works already and has the machine id of one that is offline.
describe("a host that was installed again", () => {
    const working = host({ approval_status: "approved", online: true, conflict_host_id: "h-victim", conflict_field: "machine_id" });

    it("replaces the old host and opens it", async () => {
        const user = userEvent.setup();
        show(<><Reinstalled host={working} canDecide /><Where /></>);
        await user.click(await screen.findByRole("button", { name: "Choose…" }));
        await user.click(screen.getByRole("button", { name: "Replace the old host" }));
        await waitFor(() => expect(replaceHost).toHaveBeenCalledWith("p1", "h-new", "h-victim", ""));
        await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("/hosts/h-victim"));
    });

    it.each([
        ["hardware_id", "Same hardware ID, new system."],
        ["serial_number", "Same model and serial number, new system."],
    ] as const)("says why it asks: %s", async (conflict_field, why) => {
        show(<Reinstalled host={{ ...working, conflict_field }} canDecide />);
        expect(await screen.findByTestId("host-reinstalled")).toHaveTextContent(`${why} The old host db-01 was last seen`);
    });

    it("keeps both", async () => {
        const user = userEvent.setup();
        show(<Reinstalled host={working} canDecide />);
        await user.click(await screen.findByRole("button", { name: "Choose…" }));
        await user.click(screen.getByRole("button", { name: "Keep both" }));
        await waitFor(() => expect(approveHost).toHaveBeenCalledWith("p1", "h-new", ""));
        expect(replaceHost).not.toHaveBeenCalled();
    });

    it("offers no choice without the permission", async () => {
        show(<Reinstalled host={working} canDecide={false} />);
        expect(await screen.findByText(/Someone who manages hosts/)).toBeInTheDocument();
        expect(screen.queryByRole("button")).not.toBeInTheDocument();
    });
});

describe("a machine id that another host has", () => {
    it("names that host, or none the reader may not see", async () => {
        show(<MachineIDHolder host={host({ machine_id_holder: "h-victim" })} />);
        expect(screen.getByText("Reported, but it is that of another host")).toBeInTheDocument();
        expect(await screen.findByRole("link", { name: "db-01" })).toHaveAttribute("href", expect.stringContaining("h-victim"));
    });

    it("says that a host on other hardware is a clone, and how it gets its own", async () => {
        show(<MachineIDHolder host={host({ machine_id_holder: "h-victim", machine: { clone: true }, os: "linux" })} />);
        expect(await screen.findByRole("link", { name: "db-01" })).toBeInTheDocument();
        expect(screen.getByText(/other hardware: a clone/)).toBeInTheDocument();
        expect(screen.getByText("systemd-machine-id-setup")).toBeInTheDocument();
    });
});
