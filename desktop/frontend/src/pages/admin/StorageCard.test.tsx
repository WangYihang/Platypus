import { screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { getServerStorage } from "@/lib/api";
import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";

vi.mock("@/lib/api", () => ({ getServerStorage: vi.fn() }));

import StorageCard from "./StorageCard";

const GiB = 2 ** 30;

it("shows the room on the disk and what takes the space", async () => {
    vi.mocked(getServerStorage).mockResolvedValue({
        disks: [{ path: "/data", holds: ["data"], free_bytes: 3 * GiB, total_bytes: 40 * GiB, warn_below_bytes: 4 * GiB, level: "low" }],
        parts: [{ name: "recordings", bytes: 12 * GiB }, { name: "database", bytes: GiB }],
    });
    render(<StorageCard />);
    expect(await screen.findByText("12.0 GiB")).toBeInTheDocument();
    expect(screen.getByText("3.0 GiB free of 40.0 GiB")).toBeInTheDocument();
});
