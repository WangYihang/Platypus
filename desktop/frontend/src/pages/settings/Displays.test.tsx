import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const as = vi.hoisted(() => ({ role: "admin" }));
const api = vi.hoisted(() => ({ listDisplays: vi.fn(), createDisplay: vi.fn(), deleteDisplay: vi.fn() }));
vi.mock("@/lib/api", () => api);
vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "test", name: "Test" }) }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(as.role) };
});

import Displays from "./Displays";

const HALL = { id: "d1", name: "Hall", names: false, addresses: [], made_by_id: "u1", made_by: "ada", created_at: "2026-01-01T00:00:00Z", ends_at: "2026-04-01T00:00:00Z" };

function open() {
    renderWithQueryClient(
        <MemoryRouter>
            <Displays />
        </MemoryRouter>,
    );
    return userEvent.setup();
}

describe("<Displays>", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        as.role = "admin";
        api.listDisplays.mockResolvedValue([HALL]);
        api.createDisplay.mockResolvedValue("pdl_new");
        api.deleteDisplay.mockResolvedValue(undefined);
    });

    it("makes a link without the names of hosts, and shows it once", async () => {
        const user = open();
        await user.click(await screen.findByRole("button", { name: "Add display" }));
        await user.type(screen.getByRole("textbox", { name: "Name" }), "Stairs");
        await user.click(screen.getByRole("button", { name: "Create link" }));
        await waitFor(() => expect(api.createDisplay).toHaveBeenCalledWith("p1", { name: "Stairs", names: false }));
        expect(await screen.findByText(/\/display#pdl_new$/)).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: /saved/i }));
        await waitFor(() => expect(screen.queryByText(/pdl_new/)).toBeNull());
    });

    it("says when the maker of a link may not change the project any more", async () => {
        api.listDisplays.mockResolvedValue([{ ...HALL, refused: true }]);
        open();
        expect((await screen.findAllByText(/ada may no longer change this project/i)).length).toBeGreaterThan(0);
    });

    it("asks nothing for those who may not change the project", async () => {
        as.role = "viewer";
        open();
        expect(await screen.findByText(/projects:settings|permission/i)).toBeInTheDocument();
        expect(api.listDisplays).not.toHaveBeenCalled();
    });
});
