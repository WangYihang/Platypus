import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

import { ApiError } from "@/lib/apiError";
import type { Permission } from "@/lib/permissions";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const as = vi.hoisted(() => ({ role: "admin" as string | string[] }));
const api = vi.hoisted(() => ({
    listProjectMembers: vi.fn(),
    listProjectRoles: vi.fn(),
    listUsers: vi.fn(),
    addProjectMember: vi.fn(),
    removeProjectMember: vi.fn(),
}));

vi.mock("@/lib/api", () => api);
vi.mock("@/lib/auth", () => ({ getSessionUser: () => ({ id: "u-me", username: "me", role: "viewer" }) }));
vi.mock("@/layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "test", name: "Test" }),
}));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(as.role as string | Permission[]) };
});

import { ROLE_CHOICES } from "@/testing/roles";

import ProjectMembers from "./ProjectMembers";

const PROJECT_ADMIN: Permission[] = ["projects:settings"];

function open() {
    renderWithQueryClient(
        <MemoryRouter>
            <ProjectMembers />
        </MemoryRouter>,
    );
    return userEvent.setup();
}

describe("<ProjectMembers>", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        as.role = "admin";
        api.listProjectMembers.mockResolvedValue([
            { user_id: "u1", username: "ada", role: "ops" },
            { user_id: "u3", username: "eve", role: "boss" },
        ]);
        api.listProjectRoles.mockResolvedValue(ROLE_CHOICES);
        api.listUsers.mockResolvedValue([
            { id: "u1", username: "ada", role: "viewer" },
            { id: "u2", username: "bob", role: "viewer" },
        ]);
        api.addProjectMember.mockResolvedValue(undefined);
    });

    it("adds from the list for those who may see the users, and can stay open for another", async () => {
        const user = open();
        await user.click(await screen.findByRole("button", { name: /add member/i }));
        await user.click(await screen.findByRole("combobox", { name: "User" }));
        // Members are not offered again.
        expect(screen.queryByRole("option", { name: "ada" })).toBeNull();
        await user.click(await screen.findByRole("option", { name: "bob" }));
        await user.click(screen.getByRole("combobox", { name: "Project role" }));
        // A role the caller may not give is not offered.
        expect(screen.queryByRole("option", { name: "Boss" })).toBeNull();
        await user.click(screen.getByRole("option", { name: "On call" }));
        expect(screen.getByText("About On call.")).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "Add another" }));
        await waitFor(() => expect(api.addProjectMember).toHaveBeenCalledWith("p1", { user_id: "u2" }, "ops"));
        expect(screen.getByRole("dialog")).toBeInTheDocument();
    });

    it("lets a project's admin add by name, without asking for the users", async () => {
        as.role = PROJECT_ADMIN;
        api.addProjectMember.mockRejectedValueOnce(new ApiError(400, '{"error":"No user was added. Check the name with a server admin."}'));
        const user = open();
        await user.click(await screen.findByRole("button", { name: /add member/i }));
        await user.type(screen.getByRole("textbox", { name: "User name" }), "bob");
        await user.click(screen.getByRole("button", { name: "Add" }));
        expect(await screen.findByText(/No user was added/)).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "Add" }));
        await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
        expect(api.addProjectMember).toHaveBeenLastCalledWith("p1", { username: "bob" }, "viewer");
        expect(api.listUsers).not.toHaveBeenCalled();
    });

    it("shows custom roles by name, and fixes one the caller may not take away", async () => {
        open();
        expect(await screen.findByRole("combobox", { name: "Role of ada" })).toHaveTextContent("On call");
        await waitFor(() => expect(screen.getByRole("combobox", { name: "Role of ada" })).toBeEnabled());
        expect(screen.getByRole("combobox", { name: "Role of eve" })).toBeDisabled();
    });

    it("offers others nothing to change", async () => {
        as.role = "viewer";
        open();
        expect(await screen.findByText("On call")).toBeInTheDocument();
        expect(screen.queryByRole("button", { name: /add member|remove/i })).toBeNull();
        expect(screen.queryByRole("combobox")).toBeNull();
    });
});
