import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

import AdminNotices from "@/components/AdminNotices";
import { getNewVersion, getServerBackup, hideNewVersion } from "@/lib/api";
import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";

vi.mock("@/lib/api", () => ({ getNewVersion: vi.fn(), getServerBackup: vi.fn(), getServerStorage: vi.fn().mockResolvedValue({ disks: [], parts: [] }), hideNewVersion: vi.fn() }));
vi.mock("@/lib/useAccess", () => ({ useAccess: () => ({ can: () => true }) }));

import NewVersionAlert from "./NewVersionAlert";

const show = () =>
    render(
        <MemoryRouter>
            <NewVersionAlert />
            <AdminNotices />
        </MemoryRouter>,
    );

describe("NewVersionAlert", () => {
    beforeEach(() => {
        vi.mocked(getServerBackup).mockResolvedValue({ last_at: null, bytes: 0, overdue: false, warn_days: 7 });
        vi.mocked(hideNewVersion).mockResolvedValue();
    });

    it("tells of a new version until it is hidden", async () => {
        vi.mocked(getNewVersion).mockResolvedValue({ version: "v2.2.0", security: false });
        show();
        expect(await screen.findByRole("link", { name: "What is new" })).toHaveAttribute("href", expect.stringMatching(/tag\/v2\.2\.0$/));
        expect(screen.getByRole("link", { name: "v2.2.0 is out" })).toHaveAttribute("href", "/admin/server");
        expect(screen.queryByRole("alert")).toBeNull();

        vi.mocked(getNewVersion).mockResolvedValue({ version: "", security: false });
        await userEvent.click(screen.getByRole("button", { name: "Hide for this version" }));
        expect(vi.mocked(hideNewVersion).mock.calls[0]?.[0]).toBe("v2.2.0");
        await waitFor(() => expect(screen.queryByText("v2.2.0 is out")).toBeNull());
    });

    it("warns of a security problem", async () => {
        vi.mocked(getNewVersion).mockResolvedValue({ version: "v2.2.0", security: true });
        show();
        expect(await screen.findByRole("alert")).toHaveTextContent("known security problem");
        expect(screen.getByRole("link", { name: "v2.2.0: security update" })).toBeInTheDocument();
    });
});
