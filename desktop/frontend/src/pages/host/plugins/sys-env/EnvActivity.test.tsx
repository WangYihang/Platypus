import { describe, expect, it, vi, beforeEach } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

vi.mock("sonner", () => ({
    toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() },
}));
vi.mock("../../HostContext", async (original) => ({
    ...(await original<typeof import("../../HostContext")>()),
    useHostContext: () => ({ hostID: "hid-1" }),
}));
vi.mock("../../../../lib/api", () => ({
    getInventoryStatus: vi.fn(),
    getHostEnvironment: vi.fn(),
    refreshHostEnvironment: vi.fn(),
}));

import { getInventoryStatus, getHostEnvironment } from "../../../../lib/api";
import EnvActivity from "./EnvActivity";

function renderActivity() {
    const client = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    function Wrapper({ children }: { children: ReactNode }) {
        return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    }
    return render(
        <EnvActivity projectID="p1" hostID="hid-1" agentID="a1" hostOS="linux" pluginID="" active />,
        { wrapper: Wrapper },
    );
}

describe("<EnvActivity>", () => {
    beforeEach(() => {
        vi.mocked(getHostEnvironment).mockReset();
        vi.mocked(getInventoryStatus).mockReset();
        vi.mocked(getInventoryStatus).mockRejectedValue(new Error("404: not found"));
    });

    it("renders processes, variables and environment files", async () => {
        vi.mocked(getHostEnvironment).mockResolvedValue({
            host_id: "hid-1",
            project_id: "p1",
            collected_at_unix: 1700000000,
            snapshot: {
                collected_at_unix: 1700000000,
                process_count: 1,
                file_count: 1,
                variable_count: 2,
                processes: [
                    {
                        pid: 42,
                        ppid: 1,
                        uid: 0,
                        gid: 0,
                        user: "root",
                        name: "worker",
                        cmdline: ["/usr/bin/worker", "--flag"],
                        environment: { TOKEN: "raw-secret-value" },
                    },
                ],
                files: [
                    {
                        path: "/etc/environment",
                        kind: "environment",
                        variables: { PATH: "/usr/bin" },
                    },
                ],
            },
        });

        renderActivity();
        expect((await screen.findAllByText("worker")).length).toBeGreaterThan(0);
        expect(screen.getByText("TOKEN")).toBeInTheDocument();
        expect(screen.getByText("raw-secret-value")).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: /Files \(1\)/ }));
        const files = await screen.findAllByText("/etc/environment");
        fireEvent.click(files[0]);
        expect((await screen.findAllByText("PATH")).length).toBeGreaterThan(0);
        expect((await screen.findAllByText("/usr/bin")).length).toBeGreaterThan(0);
    });

    it("says when the collector could not collect a command line in full", async () => {
        const note =
            "pid 42: exited or its pid was reused between pages; kept what earlier pages collected";
        vi.mocked(getHostEnvironment).mockResolvedValue({
            host_id: "hid-1",
            project_id: "p1",
            collected_at_unix: 1700000000,
            snapshot: {
                collected_at_unix: 1700000000,
                truncated: true,
                errors: [note],
                processes: [
                    {
                        pid: 42,
                        name: "worker",
                        cmdline: ["/usr/bin/worker", "aaaa"],
                        cmdline_truncated: true,
                        environment: {},
                    },
                ],
                files: [],
            },
        });
        renderActivity();
        expect(await screen.findByText("Command line not collected in full.")).toBeInTheDocument();
        expect(screen.getByText(note)).toBeInTheDocument();
    });

    it("shows an empty state before the first collection", async () => {
        vi.mocked(getHostEnvironment).mockResolvedValue({
            host_id: "hid-1",
            project_id: "p1",
            snapshot: null,
        });
        renderActivity();
        expect(
            await screen.findByText(/No environment snapshot yet/i),
        ).toBeInTheDocument();
    });

    it("explains masked values and a disabled policy", async () => {
        vi.mocked(getHostEnvironment).mockResolvedValue({
            host_id: "hid-1",
            project_id: "p1",
            collected_at_unix: 1700000000,
            redaction: "all",
            masked_values: 1,
            policy_mode: "disabled",
            snapshot: {
                collected_at_unix: 1700000000,
                processes: [{ pid: 42, name: "worker", environment: { TOKEN: "[redacted]" } }],
                files: [],
            },
        });
        renderActivity();
        expect(await screen.findByText(/lacks inventory:secrets/)).toBeInTheDocument();
        expect(screen.getByText(/Collection is disabled/)).toBeInTheDocument();
        expect(screen.getByText("[redacted]")).toBeInTheDocument();
    });

    it("names the missing permission when the server refuses", async () => {
        vi.mocked(getHostEnvironment).mockRejectedValue(
            new Error('403: {"error":"insufficient project role","permission":"inventory:read"}'),
        );
        renderActivity();
        expect(await screen.findByText(/cannot see/i)).toBeInTheDocument();
        expect(screen.getByText(/lacks the inventory:read permission/)).toBeInTheDocument();
    });
});
