import { screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";

vi.mock("@/lib/api", () => ({
    getServerStorage: vi.fn().mockResolvedValue({ disks: [], parts: [] }),
    getServerInfo: vi.fn().mockResolvedValue({
        version: "v2.6.0",
        commit: "4be19d2",
        date: "2026-12-02",
        started_at: "2026-12-01T00:00:00Z",
        started_at_unix: Math.floor(Date.now() / 1000) - 7200,
        public_addr: "hub.example.com:7332",
        goroutines: 321,
        mem_alloc_bytes: 64 * 1024 * 1024,
        cpu_percent: 7.4,
        session_count: 16,
        live_session_count: 16,
        total_session_count: 1200,
        host_count: 18,
        live_host_count: 15,
    }),
}));
vi.mock("./NewVersionAlert", () => ({ default: () => null }));
vi.mock("./ServerChecks", () => ({ default: () => null }));
vi.mock("./ServerBackupCard", () => ({ default: () => null }));
vi.stubGlobal("__APP_COMMIT__", "abc1234");

import { getServerInfo } from "@/lib/api";

import AdminServer from "./AdminServer";

describe("AdminServer", () => {
    it("shows the metrics the status bar used to have", async () => {
        render(<AdminServer />);
        expect(await screen.findByText("321")).toBeInTheDocument();
        expect(screen.getByText("7%")).toBeInTheDocument();
        expect(screen.getByText("18 in all projects")).toBeInTheDocument();
        expect(screen.getByRole("link", { name: "v2.6.0" })).toHaveAttribute(
            "href",
            "https://github.com/WangYihang/Platypus/releases/tag/v2.6.0",
        );
    });

    it("has no cards for totals that the server keeps back", async () => {
        const { live_host_count: _h, live_session_count: _s, ...info } = await getServerInfo();
        vi.mocked(getServerInfo).mockResolvedValueOnce(info);
        render(<AdminServer />);
        expect(await screen.findByText("321")).toBeInTheDocument();
        expect(screen.queryByText(/in all projects/)).not.toBeInTheDocument();
    });

    it("names an edition, which has no release to link to", async () => {
        vi.mocked(getServerInfo).mockResolvedValueOnce({ ...(await getServerInfo()), edition: "example.1" });
        render(<AdminServer />);
        expect(await screen.findByText("v2.6.0 (Example 1)")).toBeInTheDocument();
        expect(screen.queryByRole("link", { name: /v2\.6\.0/ })).not.toBeInTheDocument();
    });
});
