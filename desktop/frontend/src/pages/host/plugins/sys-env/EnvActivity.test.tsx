import { ApiError } from "@/lib/apiError";
import { nth } from "@/lib/list";
import { describe, expect, it, vi, beforeEach } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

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

const openRow = async (n = 0) => fireEvent.click(nth(await screen.findAllByRole("button", { name: "Details" }), n));

function renderActivity(at = "/") {
    const client = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    function Wrapper({ children }: { children: ReactNode }) {
        return (
            <MemoryRouter initialEntries={[at]}>
                <QueryClientProvider client={client}>{children}</QueryClientProvider>
            </MemoryRouter>
        );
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
        vi.mocked(getInventoryStatus).mockRejectedValue(new ApiError(404, "not found"));
    });

    it("does not call it complete when the plugin lacks a permission", async () => {
        vi.mocked(getHostEnvironment).mockResolvedValue({
            host_id: "hid-1",
            project_id: "p1",
            policy_mode: "full",
            redaction: "none",
            collected_at_unix: 1700000000,
            snapshot: { collected_at_unix: 1700000000, truncated: false, process_count: 0, file_count: 0, variable_count: 0, processes: [], files: [] },
        });
        vi.mocked(getInventoryStatus).mockResolvedValue({
            host_id: "hid-1",
            online: true,
            schedule_interval_seconds: 0,
            policy_mode: "full",
            reads: [], actions: [],
            kinds: [
                {
                    kind: "environment",
                    plugin_id: "com.platypus.sys-env-linux",
                    interval_seconds: 0,
                    auto_collect: true,
                    last_attempt_unix: 1700000000,
                    last_success_unix: 1700000000,
                    consecutive_failures: 0,
                    next_run_unix: 0,
                    missing_permissions: ["fs.read"],
                },
            ],
        });
        renderActivity();
        expect(await screen.findByText("The plugin lacks a permission")).toBeInTheDocument();
        expect(screen.getByText(/com\.platypus\.sys-env-linux is not allowed on this host: Filesystem read \(fs\.read\)/)).toBeInTheDocument();
        expect(screen.getByText("incomplete")).toBeInTheDocument();
        expect(screen.queryByText("complete")).toBeNull();
    });

    it("renders processes, variables and environment files", async () => {
        vi.mocked(getHostEnvironment).mockResolvedValue({
            host_id: "hid-1",
            project_id: "p1",
            policy_mode: "full",
            redaction: "none",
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
        expect(await screen.findByText("worker")).toBeInTheDocument();
        await openRow();
        expect(screen.getByText("TOKEN")).toBeInTheDocument();
        expect(screen.getByText("raw-secret-value")).toBeInTheDocument();

        fireEvent.mouseDown(screen.getByRole("tab", { name: /Files \(1\)/ }));
        expect(await screen.findByText("/etc/environment")).toBeInTheDocument();
        await openRow();
        expect((await screen.findAllByText("PATH")).length).toBeGreaterThan(0);
        expect((await screen.findAllByText("/usr/bin")).length).toBeGreaterThan(0);
    });

    it("opens the files for a link to one", async () => {
        vi.mocked(getHostEnvironment).mockResolvedValue({
            host_id: "hid-1",
            project_id: "p1",
            policy_mode: "full",
            redaction: "none",
            collected_at_unix: 1700000000,
            snapshot: {
                collected_at_unix: 1700000000,
                processes: [{ pid: 42, name: "worker", environment: {} }],
                files: [{ path: "/etc/environment", kind: "environment", variables: {} }],
            },
        } as unknown as Awaited<ReturnType<typeof getHostEnvironment>>);
        renderActivity("/?q=%2Fetc%2Fenvironment");
        expect(await screen.findByRole("tab", { name: /Files/ })).toHaveAttribute("data-state", "active");
        expect(await screen.findByText("/etc/environment")).toBeInTheDocument();
    });

    it("has a dash for what Windows does not tell, not 0 or root", async () => {
        vi.mocked(getHostEnvironment).mockResolvedValue({
            host_id: "hid-1",
            project_id: "p1",
            policy_mode: "full",
            redaction: "none",
            collected_at_unix: 1700000000,
            snapshot: {
                collected_at_unix: 1700000000,
                process_count: 1,
                file_count: 0,
                variable_count: 0,
                processes: [
                    { pid: 42, ppid: 0, uid: 0, gid: 0, user: "", name: "agent", cmdline: [], executable: "C:\\agent.exe", cwd: "", started_at_unix: 0, environment: {} },
                ],
                files: [],
            },
        });
        renderActivity();
        await openRow();
        for (const label of ["Parent PID", "User", "Command line", "Working directory", "Started"]) {
            const names = screen.getAllByText(label);
            expect(names[names.length - 1]?.nextElementSibling).toHaveTextContent(/^—$/);
        }
    });

    it("says when the collector could not collect a command line in full", async () => {
        const note =
            "pid 42: exited or its pid was reused between pages; kept what earlier pages collected";
        vi.mocked(getHostEnvironment).mockResolvedValue({
            host_id: "hid-1",
            project_id: "p1",
            policy_mode: "full",
            redaction: "none",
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
        await openRow();
        expect(await screen.findByText("Command line not collected in full.")).toBeInTheDocument();
        expect(screen.getByText(note)).toBeInTheDocument();
    });

    it("shows an empty state before the first collection", async () => {
        vi.mocked(getHostEnvironment).mockResolvedValue({
            host_id: "hid-1",
            project_id: "p1",
            policy_mode: "full",
            redaction: "none",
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
        await openRow();
        expect(screen.getByText("[redacted]")).toBeInTheDocument();
    });

    it("names the missing permission when the server refuses", async () => {
        vi.mocked(getHostEnvironment).mockRejectedValue(
            new ApiError(403, '{"error":"insufficient project role","permission":"inventory:read"}'),
        );
        renderActivity();
        expect(await screen.findByText(/cannot see/i)).toBeInTheDocument();
        expect(screen.getByText(/lacks the inventory:read permission/)).toBeInTheDocument();
    });
});
