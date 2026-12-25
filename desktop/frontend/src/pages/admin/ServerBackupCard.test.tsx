import { screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

import AdminNotices from "@/components/AdminNotices";
import { getServerBackup } from "@/lib/api";
import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";

vi.mock("@/lib/api", () => ({ getNewVersion: vi.fn().mockResolvedValue({ version: "", security: false }), getServerBackup: vi.fn(), getServerStorage: vi.fn().mockResolvedValue({ disks: [], parts: [] }), getServerBackupFile: vi.fn().mockResolvedValue(null), linkServerBackup: vi.fn() }));
const can = vi.fn();
vi.mock("@/lib/useAccess", () => ({ useAccess: () => ({ can }) }));

import ServerBackupCard from "./ServerBackupCard";

const show = () =>
    render(
        <MemoryRouter>
            <ServerBackupCard />
            <AdminNotices />
        </MemoryRouter>,
    );

describe("ServerBackupCard", () => {
    beforeEach(() => can.mockReturnValue(true));

    it.each([
        ["none, and overdue", { last_at: null, bytes: 0, overdue: true }, /has no backup yet/],
        ["an old one", { last_at: "2026-01-01T00:00:00Z", bytes: 2048, overdue: true }, /more than 7 days old/],
        ["a fresh one", { last_at: new Date().toISOString(), bytes: 2048, overdue: false }, undefined],
    ])("shows %s", async (_, backup, warning) => {
        vi.mocked(getServerBackup).mockResolvedValue({ ...backup, warn_days: 7 });
        show();
        await screen.findByText("Last backup");
        expect(screen.queryByRole("alert")?.textContent ?? "").toMatch(warning ?? /^$/);
        expect(screen.queryByRole("link", { name: "Time for a server backup" }) !== null).toBe(!!warning);
        expect(screen.queryByText("Size") !== null).toBe(backup.last_at !== null);
    });

    it("asks nothing for who is not an administrator", () => {
        can.mockReturnValue(false);
        vi.mocked(getServerBackup).mockClear();
        render(
            <MemoryRouter>
                <AdminNotices />
            </MemoryRouter>,
        );
        expect(getServerBackup).not.toHaveBeenCalled();
    });
});
