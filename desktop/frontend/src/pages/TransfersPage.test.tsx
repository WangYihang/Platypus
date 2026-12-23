import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

vi.mock("@/layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "proj", name: "Proj" }),
}));
vi.mock("@/lib/auth", async (orig) => ({
    ...(await orig<typeof import("@/lib/auth")>()),
    authJSON: vi.fn(),
    authFetch: vi.fn(),
}));
const notify = vi.hoisted(() => ({
    listeners: new Set<(data: unknown) => void>(),
    states: new Set<(serverId: string, state: string) => void>(),
}));
vi.mock("@/lib/notify", () => ({
    NotifyEvent: { FileTransferUpdated: "file_transfer_updated" },
    onConnectionStateChange: (fn: (serverId: string, state: string) => void) => {
        notify.states.add(fn);
        return () => notify.states.delete(fn);
    },
    onNotify: (_: string, fn: (data: unknown) => void) => {
        notify.listeners.add(fn);
        return () => notify.listeners.delete(fn);
    },
}));

import { authFetch, authJSON } from "@/lib/auth";
import { nth } from "@/lib/list";
import type { TransferItem } from "@/lib/transfers";
import TransfersPage from "./TransfersPage";

const get = vi.mocked(authJSON);

const row = (over: Partial<TransferItem> = {}): TransferItem => ({
    id: "ft-1",
    project_id: "p1",
    host_id: "h1",
    host_name: "web-1",
    user_id: "u1",
    direction: "download",
    kind: "archive",
    format: "tar.gz",
    paths: ["/etc/hosts"],
    status: "running",
    bytes_transferred: 0,
    wire_bytes: 0,
    total_bytes: 1000,
    started_at: "2025-01-01T00:00:00Z",
    ...over,
});

const emit = (data: Partial<TransferItem>) => act(() => notify.listeners.forEach((fn) => fn(data)));

async function show(rows: TransferItem[], url = "/") {
    get.mockResolvedValue({ items: rows });
    renderWithQueryClient(
        <MemoryRouter initialEntries={[url]}>
            <TransfersPage />
        </MemoryRouter>,
    );
    if (rows[0]) await screen.findAllByText(nth(rows[0].paths, 0), { exact: false });
}

const done = { status: "done", finished_at: "2025-01-01T00:01:30Z" } as const;

describe("<TransfersPage>", () => {
    beforeEach(() => {
        get.mockReset();
        vi.mocked(authFetch).mockReset();
    });

    it("says when there are no transfers", async () => {
        await show([]);
        expect(await screen.findByText("No transfers yet")).toBeInTheDocument();
    });

    it("shows a transfer's path, host, progress, size and time", async () => {
        await show([
            row({ ...done, paths: ["/var/log", "/opt"], bytes_transferred: 1000, wire_bytes: 320 }),
            row({ id: "ft-2", direction: "upload", bytes_transferred: 250, wire_bytes: 250 }),
        ]);
        expect(screen.getByText("/var/log (+1 more)")).toBeInTheDocument();
        expect(screen.getAllByText("web-1")).toHaveLength(2);
        expect(screen.getByText("1m 30s")).toBeInTheDocument();
        expect(screen.getByText("11 B/s")).toBeInTheDocument();
        expect(screen.getByText("32%")).toBeInTheDocument();
        expect(screen.getByText("25%")).toBeInTheDocument();
        expect(screen.getByRole("img", { name: "upload" })).toBeInTheDocument();
    });

    it("shows no made-up percentage while the total is unknown", async () => {
        await show([row({ total_bytes: 0, bytes_transferred: 180 })]);
        expect(screen.getByRole("progressbar")).not.toHaveAttribute("aria-valuenow");
    });

    it("writes an update into its row and asks again only for a new status", async () => {
        await show([row()]);
        const { host_name: _, ...event } = row({ bytes_transferred: 500 });
        emit(event);
        expect(await screen.findByText("50%")).toBeInTheDocument();
        expect(screen.getByText("web-1")).toBeInTheDocument();
        expect(get).toHaveBeenCalledTimes(1);
        emit({ ...event, project_id: "p2", bytes_transferred: 900 });
        expect(screen.getByText("50%")).toBeInTheDocument();
        emit({ ...event, ...done });
        await waitFor(() => expect(get).toHaveBeenCalledTimes(2));
    });

    it("asks again when the events come back after a break", async () => {
        await show([row()]);
        act(() => notify.states.forEach((fn) => fn("s1", "closed")));
        expect(get).toHaveBeenCalledTimes(1);
        act(() => notify.states.forEach((fn) => fn("s1", "connected")));
        await waitFor(() => expect(get).toHaveBeenCalledTimes(2));
    });

    it("cancels a running transfer, and offers it for no other", async () => {
        vi.mocked(authFetch).mockResolvedValue(new Response("", { status: 202 }));
        await show([row(), row({ id: "ft-2", ...done })]);
        await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
        expect(authFetch).toHaveBeenCalledWith("/api/v1/projects/p1/transfers/ft-1/cancel", { method: "POST" });
        expect(screen.getAllByRole("button", { name: "Details" })[0]).toHaveAttribute("aria-expanded", "false");
    });

    it("shows a failure in the row and every path beneath it", async () => {
        await show([row({ status: "failed", error_message: "permission denied", paths: ["/etc/a", "/etc/b"] })]);
        expect(screen.getByText("permission denied")).toBeInTheDocument();
        await userEvent.click(screen.getByText("/etc/a", { exact: false }));
        expect(screen.getByText(/\/etc\/b/)).toBeInTheDocument();
        expect(screen.getByText("Wire bytes")).toBeInTheDocument();
        expect(screen.getByText("Average speed")).toBeInTheDocument();
    });

    it("filters on the server", async () => {
        await show([row()], "/?status=running&direction=download&q=etc");
        expect(get).toHaveBeenCalledWith(
            "/api/v1/projects/p1/transfers?q=etc&status=running&direction=download",
        );
    });
});
