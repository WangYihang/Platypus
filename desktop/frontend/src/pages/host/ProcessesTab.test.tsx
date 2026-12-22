import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import type { HostProcess, HostProcessList } from "@/lib/api";

vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    listHostProcesses: vi.fn(),
}));

import { listHostProcesses } from "@/lib/api";
import ProcessesTab, { MAX_PROCESSES } from "./ProcessesTab";

const list = vi.mocked(listHostProcesses);

// host answers like an agent running n processes, busiest first; the
// last one is named "needle".
function host(n: number) {
    list.mockImplementation(async (_pid, _hid, opts = {}) => {
        const all = Array.from(
            { length: n },
            (_, i) => ({ pid: i + 1, name: i === n - 1 ? "needle" : `proc${i}` }) as HostProcess,
        );
        const cap = Math.min(opts.top || MAX_PROCESSES, MAX_PROCESSES);
        return { processes: all.slice(0, cap), total_count: n } as HostProcessList;
    });
    render(
        <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
            <ProcessesTab projectID="p1" hostID="h1" agentID="a1" active />
        </QueryClientProvider>,
    );
}
const search = (value: string) =>
    fireEvent.change(screen.getByPlaceholderText(/filter by pid/), { target: { value } });

// A search covers more than the "top" rows on screen (#526).
describe("<ProcessesTab> search", () => {
    beforeEach(() => list.mockReset());

    it("finds a process outside the shown top 100", async () => {
        host(300);
        expect(await screen.findByText("100 of 300")).toBeInTheDocument();
        search("needle");
        expect(await screen.findByText("1 of 300")).toBeInTheDocument();
        expect(list).toHaveBeenLastCalledWith("p1", "h1", { top: MAX_PROCESSES, sort: "cpu" });
        expect(screen.queryByRole("status")).toBeNull();
    });

    it("says so when the host runs more than an agent returns", async () => {
        host(812);
        await screen.findByText("100 of 812");
        search("needle");
        await waitFor(() =>
            expect(screen.getByRole("status")).toHaveTextContent(/first 500 of 812 processes.*other 312/),
        );
    });
});
