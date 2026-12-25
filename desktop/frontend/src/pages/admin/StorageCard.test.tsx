import { screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { expect, it, vi } from "vitest";

import AdminNotices from "@/components/AdminNotices";
import { getServerStorage } from "@/lib/api";
import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";

vi.mock("@/lib/api", () => ({ getNewVersion: vi.fn().mockResolvedValue({ version: "", security: false }), getServerBackup: vi.fn().mockResolvedValue({ overdue: false }), getServerStorage: vi.fn() }));
vi.mock("@/lib/useAccess", () => ({ useAccess: () => ({ can: () => true }) }));

import StorageCard from "./StorageCard";

const GiB = 2 ** 30;

it.each([
    ["", 20 * GiB, null],
    ["low", 3 * GiB, /disk of \/data has only 3\.0 GiB free/],
] as const)("shows what takes the space, and warns at the level %j", async (level, free, warning) => {
    vi.mocked(getServerStorage).mockResolvedValue({
        disks: [{ path: "/data", holds: ["data"], free_bytes: free, total_bytes: 40 * GiB, warn_below_bytes: 4 * GiB, level }],
        parts: [{ name: "recordings", bytes: 12 * GiB }, { name: "database", bytes: GiB }],
    });
    render(<MemoryRouter><StorageCard /><AdminNotices /></MemoryRouter>);
    expect(await screen.findByText("12.0 GiB")).toBeInTheDocument();
    expect(screen.queryByRole("alert")?.textContent ?? null).toEqual(warning && expect.stringMatching(warning));
    expect(screen.queryByRole("link", { name: "Disk of the server: 3.0 GiB free" }) !== null).toBe(!!warning);
});
