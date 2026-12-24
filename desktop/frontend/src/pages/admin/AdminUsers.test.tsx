import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";
import { ROLE_CHOICES } from "@/testing/roles";

const api = vi.hoisted(() => ({
    addProjectMember: vi.fn(),
    createUser: vi.fn(),
    deleteUser: vi.fn(),
    listGlobalRoles: vi.fn(),
    listProjectRoles: vi.fn(),
    listProjects: vi.fn(),
    listUsers: vi.fn(),
    removeProjectMember: vi.fn(),
    removeSecondFactorOf: vi.fn(),
    updateUser: vi.fn(),
}));
vi.mock("@/lib/api", () => api);
vi.mock("@/lib/auth", () => ({ getSessionUser: () => ({ id: "u-me", username: "me", role: "admin" }) }));

import AdminUsers from "./AdminUsers";

const row = (id: string, role: string, projects: { id: string; name: string; role: string }[] = [], other = 0) => ({
    id,
    username: id,
    role,
    projects,
    other_projects: other,
});

function open() {
    renderWithQueryClient(
        <MemoryRouter>
            <AdminUsers />
        </MemoryRouter>,
    );
    return userEvent.setup();
}

async function choose(user: ReturnType<typeof userEvent.setup>, box: string, option: string) {
    await waitFor(() => expect(screen.getByRole("combobox", { name: box })).toBeEnabled());
    await user.click(screen.getByRole("combobox", { name: box }));
    await user.click(await screen.findByRole("option", { name: option }));
}

describe("<AdminUsers>", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        api.listGlobalRoles.mockResolvedValue(ROLE_CHOICES);
        api.listProjectRoles.mockResolvedValue(ROLE_CHOICES);
        api.listProjects.mockResolvedValue([
            { id: "p1", name: "Web", slug: "web" },
            { id: "p2", name: "Database", slug: "db" },
        ]);
        api.listUsers.mockResolvedValue([
            row("root", "admin"),
            row("ada", "viewer", [{ id: "p1", name: "Web", role: "ops" }], 1),
            row("bob", "viewer"),
        ]);
        api.createUser.mockResolvedValue(undefined);
        api.addProjectMember.mockResolvedValue(undefined);
        api.removeProjectMember.mockResolvedValue(undefined);
    });

    it("creates a user with a role in a project", async () => {
        const user = open();
        await user.click(await screen.findByRole("button", { name: "New user" }));
        expect(screen.getByText("This user will see no project until you add one.")).toBeInTheDocument();
        expect(screen.getByText(/^Sees only the projects added below/)).toBeInTheDocument();
        await user.type(screen.getByLabelText("Username"), "eve");
        await user.type(screen.getByLabelText("Initial password"), "correct-horse");
        await waitFor(() => expect(screen.getByRole("button", { name: "Add project" })).toBeEnabled());
        await user.click(screen.getByRole("button", { name: "Add project" }));
        // A row without a project is not dropped in silence.
        await user.click(screen.getByRole("button", { name: "Create" }));
        expect(await screen.findByText(/Choose a project in every row/)).toBeInTheDocument();
        expect(api.createUser).not.toHaveBeenCalled();
        await choose(user, "Project", "Web");
        await choose(user, "Role in the project", "On call");
        await user.click(screen.getByRole("button", { name: "Create" }));
        await waitFor(() =>
            expect(api.createUser).toHaveBeenCalledWith({
                username: "eve",
                password: "correct-horse",
                role: "viewer",
                projects: [{ project_id: "p1", role: "ops" }],
            }),
        );
    });

    it("asks for no projects for a global admin", async () => {
        const user = open();
        await user.click(await screen.findByRole("button", { name: "New user" }));
        await choose(user, "Global role", "Admin");
        expect(screen.getByText("Sees and controls every project and the server.")).toBeInTheDocument();
        expect(screen.queryByRole("button", { name: "Add project" })).toBeNull();
    });

    it("shows each user's projects and changes them", async () => {
        const user = open();
        expect(await screen.findByRole("button", { name: "Projects of root: All" })).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "Projects of bob: None" })).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "Projects of ada: Web, 1 you cannot see" }));
        const dialog = screen.getByRole("dialog", { name: "Projects of ada" });
        await choose(user, "Role in Web", "Viewer");
        await waitFor(() => expect(api.addProjectMember).toHaveBeenCalledWith("p1", { user_id: "ada" }, "viewer"));
        await choose(user, "Project", "Database");
        await user.click(within(dialog).getByRole("button", { name: "Add" }));
        await waitFor(() => expect(api.addProjectMember).toHaveBeenCalledWith("p2", { user_id: "ada" }, "viewer"));
        await waitFor(() => expect(within(dialog).getByRole("button", { name: "Remove from Web" })).toBeEnabled());
        await user.click(within(dialog).getByRole("button", { name: "Remove from Web" }));
        await waitFor(() => expect(api.removeProjectMember).toHaveBeenCalledWith("p1", "ada"));
    });

    it("shows who has a second factor, and removes that of others", async () => {
        api.listUsers.mockResolvedValue([
            { ...row("u-me", "admin"), second_factor: true },
            { ...row("ada", "viewer"), second_factor: true },
            { ...row("bob", "viewer"), second_factor: false },
        ]);
        api.removeSecondFactorOf.mockResolvedValue(undefined);
        const user = open();
        // Not for oneself, and not where there is none.
        const button = await screen.findByRole("button", { name: "Remove second factor" });
        expect(within(screen.getByRole("row", { name: /bob/ })).getByText("Not set up")).toBeInTheDocument();
        await user.click(button);
        expect(screen.getByText("First make sure that it is really ada who asks, for example by calling them.")).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "Remove" }));
        await waitFor(() => expect(api.removeSecondFactorOf).toHaveBeenCalledWith("ada"));
    });
});
