import { ApiError } from "@/lib/apiError";
import { describe, expect, it, vi, beforeEach } from "vitest";
import { render, screen } from "@testing-library/react";
import { ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

vi.mock("@/pages/tasks/useOpenTask", () => ({ useOpenTask: () => vi.fn() }));
vi.mock("sonner", () => ({
    toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() },
}));
vi.mock("../../HostContext", async (original) => ({
    ...(await original<typeof import("../../HostContext")>()),
    useHostContext: () => ({ hostID: "hid-1" }),
}));
vi.mock("../../../../lib/api", () => ({
    getInventoryStatus: vi.fn(),
    listHostCommandHistory: vi.fn(),
    refreshHostCommandHistory: vi.fn(),
}));

import { getInventoryStatus, listHostCommandHistory } from "../../../../lib/api";
import HistoryActivity from "./HistoryActivity";

function renderActivity() {
    const client = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    function Wrapper({ children }: { children: ReactNode }) {
        return (
            <MemoryRouter>
                <QueryClientProvider client={client}>{children}</QueryClientProvider>
            </MemoryRouter>
        );
    }
    return render(
        <HistoryActivity projectID="p1" hostID="hid-1" agentID="a1" hostOS="linux" pluginID="" active />,
        { wrapper: Wrapper },
    );
}

const PAGE = { limit: 200, offset: 0, redaction: "none" as const };
const KIND = { kind: "command_history" as const, plugin_id: "com.platypus.sys-command-history-linux", interval_seconds: 86400 };

describe("<HistoryActivity>", () => {
    beforeEach(() => {
        vi.mocked(listHostCommandHistory).mockReset();
        vi.mocked(getInventoryStatus).mockReset();
        vi.mocked(getInventoryStatus).mockRejectedValue(new ApiError(404, "not found"));
    });

    it("renders recorded command history entries unredacted", async () => {
        vi.mocked(listHostCommandHistory).mockResolvedValue({
            items: [
                {
                    id: "e1",
                    host_id: "hid-1",
                    project_id: "p1",
                    username: "alice",
                    shell: "zsh",
                    source_path: "/home/alice/.zsh_history",
                    entry_index: 7,
                    line_no: 7,
                    occurred_at_unix: 1700000000,
                    command: "export TOKEN=raw-secret",
                    first_seen_at_unix: 1700000100,
                    last_seen_at_unix: 1700000100,
                },
            ],
            ...PAGE,
            total: 1,
        });

        renderActivity();
        expect(await screen.findByText("alice")).toBeInTheDocument();
        expect(screen.getByText("zsh")).toBeInTheDocument();
        expect(screen.getByText("export TOKEN=raw-secret")).toBeInTheDocument();
        expect(screen.getByText("/home/alice/.zsh_history")).toBeInTheDocument();
        expect(screen.getByText("1 command")).toBeInTheDocument();
    });

    it("shows an empty state when nothing has been recorded", async () => {
        vi.mocked(listHostCommandHistory).mockResolvedValue({
            items: [],
            ...PAGE,
            total: 0,
        });
        renderActivity();
        expect(
            await screen.findByText(/No command history recorded yet/i),
        ).toBeInTheDocument();
    });

    it("shows access denied with the missing permission", async () => {
        vi.mocked(listHostCommandHistory).mockRejectedValue(
            new ApiError(403, '{"error":"insufficient project role","permission":"inventory:history"}'),
        );
        renderActivity();
        expect(await screen.findByText(/cannot see/i)).toBeInTheDocument();
        expect(screen.getByText(/lacks the inventory:history permission/)).toBeInTheDocument();
    });

    it("says when the policy masked secrets", async () => {
        vi.mocked(listHostCommandHistory).mockResolvedValue({
            items: [],
            ...PAGE,
            total: 0,
            redaction: "policy",
            masked_values: 3,
        });
        renderActivity();
        expect(await screen.findByText(/policy masks secrets \(3 masked\)/)).toBeInTheDocument();
    });

    it("shows the collection status and the last error", async () => {
        vi.mocked(listHostCommandHistory).mockResolvedValue({
            items: [],
            ...PAGE,
            total: 0,
        });
        const now = Math.floor(Date.now() / 1000);
        vi.mocked(getInventoryStatus).mockResolvedValue({
            host_id: "hid-1",
            online: true,
            schedule_interval_seconds: 86400,
            policy_mode: "full",
            reads: [], actions: [],
            kinds: [
                {
                    ...KIND,
                    auto_collect: true,
                    last_attempt_unix: now - 60,
                    last_success_unix: now - 3600,
                    last_trigger: "schedule",
                    last_error: "plugin_not_installed",
                    consecutive_failures: 2,
                    next_run_unix: now + 600,
                },
            ],
        });
        renderActivity();
        expect(await screen.findByText(/Last collected an hour ago/)).toBeInTheDocument();
        expect(screen.getByText(/next in 10 minutes/)).toBeInTheDocument();
        expect(
            screen.getByText(/failed \(2 times in a row\): plugin_not_installed/),
        ).toBeInTheDocument();
    });

    it("lists what the last collection could not read", async () => {
        vi.mocked(listHostCommandHistory).mockResolvedValue({
            items: [],
            ...PAGE,
            total: 0,
        });
        const now = Math.floor(Date.now() / 1000);
        vi.mocked(getInventoryStatus).mockResolvedValue({
            host_id: "hid-1",
            online: true,
            schedule_interval_seconds: 86400,
            policy_mode: "full",
            reads: [], actions: [],
            kinds: [
                {
                    ...KIND,
                    auto_collect: true,
                    last_attempt_unix: now - 60,
                    last_success_unix: now - 60,
                    consecutive_failures: 0,
                    next_run_unix: now + 600,
                    warnings: [
                        "/var/lib/postgresql (user postgres): permission denied, history not collected",
                    ],
                },
            ],
        });
        renderActivity();
        const box = await screen.findByLabelText("Not collected");
        expect(box).toHaveTextContent("/var/lib/postgresql (user postgres): permission denied");
    });

    it("explains a collector held back from an old agent", async () => {
        vi.mocked(listHostCommandHistory).mockResolvedValue({
            items: [],
            ...PAGE,
            total: 0,
        });
        vi.mocked(getInventoryStatus).mockResolvedValue({
            host_id: "hid-1",
            online: true,
            schedule_interval_seconds: 86400,
            policy_mode: "full",
            reads: [], actions: [],
            kinds: [
                {
                    ...KIND,
                    auto_collect: true,
                    last_attempt_unix: 0,
                    last_success_unix: 0,
                    consecutive_failures: 0,
                    next_run_unix: 0,
                    held_back: {
                        version: "1.0.0",
                        reason: "needs agent upgrade: missing host_fs_listdir_page",
                        missing: ["host_fs_listdir_page"],
                        needs_agent_upgrade: true,
                    },
                },
            ],
        });
        renderActivity();
        expect(await screen.findByText("Command history needs a newer agent")).toBeInTheDocument();
        expect(screen.getByRole("alert")).toHaveTextContent("missing host_fs_listdir_page");
    });
});
