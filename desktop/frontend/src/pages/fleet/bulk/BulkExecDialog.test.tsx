import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";

const toastMocks = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() }));
vi.mock("sonner", () => ({ toast: toastMocks }));
vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    bulkExec: vi.fn(),
}));

import { bulkExec, type Host } from "@/lib/api";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import BulkExecDialog from "./BulkExecDialog";

const execMock = vi.mocked(bulkExec);

const mk = (id: string, agent_id: string | undefined, online: boolean) =>
    ({ id, agent_id, hostname: id, online, last_seen_at: "2026-01-01T00:00:00Z", build_version: "1.6.0", tags: [{ key: "env", value: "prod" }] }) as Host;
const hosts = [mk("alpha", "a1", true), mk("bravo", "a2", true), mk("charlie", "a3", false), mk("delta", undefined, true)];

function renderDialog() {
    return renderWithQueryClient(
        <BulkExecDialog projectID="p1" hosts={hosts} selector="tag:env=prod" open onOpenChange={vi.fn()} />,
    );
}

beforeEach(() => vi.clearAllMocks());

describe("<BulkExecDialog>", () => {
    it("previews the hosts, with offline and agentless ones marked", () => {
        renderDialog();
        expect(screen.getByTestId("bulk-target-counts").textContent).toContain("3 of 4 hosts selected · 1 offline · 1 without an agent");
        expect(screen.getByTestId("bulk-target-charlie").textContent).toContain("will be reported offline");
        expect(screen.getByRole("checkbox", { name: "Include delta" })).toBeDisabled();
    });

    it("runs only after the host count is typed, on exactly the ticked agents", async () => {
        execMock.mockResolvedValue({
            results: [
                { agent_id: "a1", ok: true, exit_code: 0, stdout: btoa("up 3 days\n") },
                { agent_id: "a3", ok: false, error: "agent_offline: a3" },
            ],
        });
        renderDialog();
        fireEvent.change(screen.getByLabelText("Command"), { target: { value: "uptime" } });
        fireEvent.click(screen.getByRole("checkbox", { name: "Include bravo" }));
        const run = screen.getByTestId("bulk-exec-run");
        expect(run.textContent).toBe("Run on 2 hosts");
        expect(run).toBeDisabled();

        const confirm = screen.getByLabelText(/Type 2 to confirm/);
        fireEvent.change(confirm, { target: { value: "3" } });
        expect(run).toBeDisabled();
        fireEvent.change(confirm, { target: { value: "2" } });
        expect(run).toBeEnabled();
        fireEvent.click(run);

        await waitFor(() =>
            expect(execMock).toHaveBeenCalledWith("p1", {
                agent_ids: ["a1", "a3"],
                command: "sh",
                args: ["-c", "uptime"],
                timeout_ms: 30_000,
                selector: "tag:env=prod",
            }),
        );
        const summary = await screen.findByTestId("bulk-exec-summary");
        expect(summary.textContent).toContain("1 succeeded");
        expect(summary.textContent).toContain("1 offline");
        expect(screen.getByTestId("bulk-exec-row-a1").dataset.outcome).toBe("succeeded");
        expect(screen.getByTestId("bulk-exec-row-a1").textContent).toContain("up 3 days");
        expect(screen.getByTestId("bulk-exec-row-a3").dataset.outcome).toBe("offline");
        expect(screen.getByTestId("bulk-exec-row-a3").textContent).toContain("charlie");
        expect(toastMocks.warning).toHaveBeenCalledWith("Command run: 1 succeeded, 1 offline");

        fireEvent.click(screen.getByRole("button", { name: "Show output of alpha" }));
        expect(screen.getByText("up 3 days", { selector: "pre" })).toBeInTheDocument();
    });

    it("needs no typed count for one host, and marks clipped output", async () => {
        execMock.mockResolvedValue({
            results: [{ agent_id: "a1", ok: true, exit_code: 3, stdout: btoa("x"), stdout_truncated: true, stdout_bytes: 20000 }],
        });
        renderDialog();
        for (const name of ["bravo", "charlie"]) fireEvent.click(screen.getByRole("checkbox", { name: `Include ${name}` }));
        fireEvent.change(screen.getByLabelText("Command"), { target: { value: "false" } });
        expect(screen.queryByLabelText(/to confirm/)).toBeNull();
        fireEvent.click(screen.getByTestId("bulk-exec-run"));
        const row = await screen.findByTestId("bulk-exec-row-a1");
        expect(row.dataset.outcome).toBe("command_failed");
        expect(row.textContent).toContain("truncated");
    });
});
