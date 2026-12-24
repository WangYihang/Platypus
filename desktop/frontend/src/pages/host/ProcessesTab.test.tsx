import { beforeEach, describe, expect, it, vi } from "vitest";
import { configure, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

import type { HostProcess, HostProcessList } from "@/lib/api";

vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    listHostProcesses: vi.fn(),
}));

import { listHostProcesses } from "@/lib/api";
import { SHOW_MORE_STEP } from "@/lib/queries/showMore";
import ProcessesTab, { MAX_PROCESSES } from "./ProcessesTab";

const list = vi.mocked(listHostProcesses);

// Drawing 100 rows takes jsdom longer than the usual second on a busy machine.
configure({ asyncUtilTimeout: 20_000 });
vi.setConfig({ testTimeout: 60_000 });

// host answers like an agent running n processes, busiest first; the
// last one is named "needle".
function host(n: number, os = "linux") {
    list.mockImplementation(async (_pid, _hid, opts = {}) => {
        const all = Array.from(
            { length: n },
            (_, i) => ({ pid: i + 1, name: i === n - 1 ? "needle" : `proc${i}` }) as HostProcess,
        );
        const cap = Math.min(opts.top || MAX_PROCESSES, MAX_PROCESSES);
        return { processes: all.slice(0, cap), total_count: n } as HostProcessList;
    });
    render(
        <MemoryRouter>
            <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
                <ProcessesTab projectID="p1" hostID="h1" agentID="a1" hostOS={os} active />
            </QueryClientProvider>
        </MemoryRouter>,
    );
}
const search = (value: string) => fireEvent.change(screen.getByRole("searchbox"), { target: { value } });

// A search covers more than the rows on screen (#526).
describe("<ProcessesTab> search", () => {
    beforeEach(() => {
        list.mockReset();
        // Off, or a slow test would see more requests than its own.
        localStorage.setItem("rpc-refresh:builtin-processes:a1", "0");
    });

    it("finds a process outside the shown 100", async () => {
        host(SHOW_MORE_STEP + 1);
        expect(await screen.findByText("101 processes")).toBeInTheDocument();
        expect(screen.queryByText("needle")).toBeNull();
        search("needle");
        expect(await screen.findByText("needle")).toBeInTheDocument();
        expect(screen.getByText("1 of 101 processes")).toBeInTheDocument();
        expect(list.mock.calls).toEqual([["p1", "h1", { top: MAX_PROCESSES, sort: "cpu" }]]);
        expect(screen.queryByRole("status")).toBeNull();
    });

    it("says so when the host runs more than an agent returns", async () => {
        host(812);
        await screen.findByText("812 processes");
        expect(screen.getByRole("status")).toHaveTextContent(/first 500 of 812 processes/);
        search("needle");
        await waitFor(() =>
            expect(screen.getByRole("status")).toHaveTextContent(/first 500 of 812 processes.*other 312/),
        );
        expect(screen.getByText(/No processes match/)).toBeInTheDocument();
    });

    it("lets the agent sort what it cannot return whole", async () => {
        host(812);
        await screen.findByText("812 processes");
        expect(screen.queryByRole("button", { name: "Name" })).toBeNull();
        fireEvent.click(screen.getByRole("button", { name: "RSS" }));
        await waitFor(() => expect(list).toHaveBeenLastCalledWith("p1", "h1", { top: MAX_PROCESSES, sort: "rss" }));
    });

    it("starts with the largest on Windows, where the agent knows no more", async () => {
        host(3, "windows");
        await screen.findByText("3 processes");
        expect(list).toHaveBeenCalledWith("p1", "h1", { top: MAX_PROCESSES, sort: "rss" });
        expect(screen.getByRole("button", { name: "Working set" })).toBeInTheDocument();
        expect(screen.queryByText("CPU %")).toBeNull();
    });
});
