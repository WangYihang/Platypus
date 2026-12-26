import { screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { expect, it, vi } from "vitest";

import { getServerBackup } from "@/lib/api";
import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";

vi.mock("@/lib/api", () => ({ getServerBackup: vi.fn(), getServerBackupFile: vi.fn().mockResolvedValue(null), linkServerBackup: vi.fn() }));

import ServerBackupCard from "./ServerBackupCard";

it.each([
    ["none", { last_at: null, bytes: 0, overdue: true }],
    ["the last one", { last_at: "2026-01-01T00:00:00Z", bytes: 2048, overdue: true }],
])("shows %s", async (_, backup) => {
    vi.mocked(getServerBackup).mockResolvedValue({ ...backup, warn_days: 7 });
    render(<MemoryRouter><ServerBackupCard /></MemoryRouter>);
    await screen.findByText("Last backup");
    expect(screen.queryByText("None yet") !== null).toBe(backup.last_at === null);
    expect(screen.queryByText("Size") !== null).toBe(backup.last_at !== null);
});
