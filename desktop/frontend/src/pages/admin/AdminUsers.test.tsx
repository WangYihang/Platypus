import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";
import { ROLE_CHOICES } from "@/testing/roles";

const api = vi.hoisted(() => ({
    addProjectMember: vi.fn(),
    createUser: vi.fn(),
    deleteAccountLink: vi.fn(),
    deleteUser: vi.fn(),
    inviteUser: vi.fn(),
    listAccountLinks: vi.fn(),
    listGlobalRoles: vi.fn(),
    listHostFilters: () => Promise.resolve({ tag: [] }),
    listProjectRoles: vi.fn(),
    listProjects: vi.fn(),
    listUsers: vi.fn(),
    newPasswordLink: vi.fn(),
    removeProjectMember: vi.fn(),
    listDisplays: vi.fn(),
    removeSecondFactorOf: vi.fn(),
    updateUser: vi.fn(),
}));
vi.mock("@/lib/api", () => api);
vi.mock("@/lib/auth", () => ({
    getSession: () => ({ serverURL: "https://platypus.test" }),
    getSessionUser: () => ({ id: "u-me", username: "me", role: "admin" }),
    probeServer: () => Promise.resolve({ product: "platypus", min_password_length: 12 }),
}));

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
        api.listAccountLinks.mockResolvedValue([]);
        api.addProjectMember.mockResolvedValue(undefined);
        api.removeProjectMember.mockResolvedValue(undefined);
        api.listDisplays.mockResolvedValue([]);
    });

    it("says who joined by whose link", async () => {
        api.listUsers.mockResolvedValue([
            { ...row("ann", "viewer"), joined_by_link: { made_by: "lee" } },
            { ...row("bob", "viewer"), joined_by_link: { made_by: "" } },
        ]);
        open();
        expect(await screen.findByText("By a link of lee")).toBeInTheDocument();
        expect(screen.getByText("By a link of a deleted user")).toBeInTheDocument();
    });

    it("creates a user with a role in a project", async () => {
        const user = open();
        await user.click(await screen.findByRole("button", { name: "New user" }));
        expect(await screen.findByText("This user will see no project until you add one.")).toBeInTheDocument();
        expect(screen.getByText(/^Sees only the projects added below/)).toBeInTheDocument();
        await user.click(screen.getByRole("radio", { name: "Set a password myself" }));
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
        await user.click(await screen.findByRole("radio", { name: "Set a password myself" }));
        await choose(user, "Global role", "Admin");
        expect(screen.getByText("Sees and controls every project and the server.")).toBeInTheDocument();
        expect(screen.queryByRole("button", { name: "Add project" })).toBeNull();
    });

    it("shows each user's projects and changes them", async () => {
        const user = open();
        expect(await screen.findByRole("button", { name: "Projects of root: All" })).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "Projects of bob: None" })).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "Projects of ada: Web, 1 you cannot see" }));
        const dialog = await screen.findByRole("dialog", { name: "Projects of ada" });
        await choose(user, "Role in Web", "Viewer");
        await waitFor(() => expect(api.addProjectMember).toHaveBeenCalledWith("p1", { user_id: "ada" }, "viewer", undefined, undefined));
        await choose(user, "Project", "Database");
        await user.click(within(dialog).getByRole("button", { name: "Add" }));
        await waitFor(() => expect(api.addProjectMember).toHaveBeenCalledWith("p2", { user_id: "ada" }, "viewer", undefined, undefined));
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

    it("invites somebody, and shows the link once", async () => {
        api.inviteUser.mockResolvedValue({ id: "l", secret: "pli_a.b", expires_at: "2030-01-02T03:04:00Z" });
        const user = open();
        await user.click(await screen.findByRole("button", { name: "New user" }));
        await user.click(await screen.findByRole("combobox", { name: "Global role" }));
        expect(screen.queryByRole("option", { name: "Admin" })).toBeNull();
        await user.click(screen.getByRole("option", { name: "Operator" }));
        await user.click(screen.getByRole("button", { name: "Create link" }));
        expect(await screen.findByText("Say whom it is for")).toBeInTheDocument();
        await user.type(screen.getByLabelText("For"), "Ann, contractor");
        await user.click(screen.getByRole("button", { name: "Create link" }));
        const dialog = await screen.findByRole("dialog", { name: "The invitation is ready" });
        expect(api.inviteUser).toHaveBeenCalledWith({ recipient: "Ann, contractor", role: "operator", projects: [] });
        expect(within(dialog).getByText(/\/link#pli_a\.b$/)).toBeInTheDocument();
        await user.click(within(dialog).getByRole("button", { name: "I have saved this" }));
        expect(screen.queryByText(/\/link#pli_a\.b$/)).toBeNull();
    });

    it("sends a link for a forgotten password", async () => {
        api.newPasswordLink.mockResolvedValue({ id: "l", secret: "pli_c.d", expires_at: "2030-01-02T03:04:00Z" });
        const user = open();
        const bob = await screen.findByRole("row", { name: /bob/ });
        await user.click(within(bob).getByRole("button", { name: "Reset password" }));
        await user.click(await screen.findByRole("button", { name: "Create link" }));
        expect(await screen.findByText(/\/link#pli_c\.d$/)).toBeInTheDocument();
        expect(api.newPasswordLink).toHaveBeenCalledWith("bob", false);
        expect(api.updateUser).not.toHaveBeenCalled();
    });

    it("takes the passkeys away with the password, only if asked", async () => {
        api.listUsers.mockResolvedValue([{ id: "bob", username: "bob", role: "viewer", projects: [], other_projects: 0, passkeys: 2 }]);
        api.newPasswordLink.mockResolvedValue({ id: "l", secret: "pli_c.d", expires_at: "2030-01-02T03:04:00Z" });
        const user = open();
        await user.click(within(await screen.findByRole("row", { name: /bob/ })).getByRole("button", { name: "Reset password" }));
        const box = await screen.findByRole("checkbox", { name: "Also remove the 2 passkeys" });
        expect(box).not.toBeChecked();
        expect(box).toHaveAccessibleDescription(/removed once the new password is set/);
        await user.click(box);
        await user.click(screen.getByRole("button", { name: "Create link" }));
        await waitFor(() => expect(api.newPasswordLink).toHaveBeenCalledWith("bob", true));
    });

    it("lists open links, says why one does not work and takes one back", async () => {
        const link = { kind: "invitation", recipient: "Ann", role: "viewer", projects: [{ id: "p1", name: "Web", role: "ops" }], other_projects: 0, created_at: "2029-12-26T03:04:00Z", expires_at: "2030-01-02T03:04:00Z" };
        api.listAccountLinks.mockResolvedValue([{ ...link, id: "l1", made_by: "root" }, { ...link, id: "l2", made_by: "bob", recipient: "Cy", refused: "maker" }]);
        api.deleteAccountLink.mockResolvedValue(undefined);
        const user = open();
        const ann = await screen.findByRole("row", { name: /Ann/ });
        expect(within(ann).getByText("Web: On call")).toBeInTheDocument();
        expect(within(screen.getByRole("row", { name: /Cy/ })).getByText("Does not work: bob may no longer give this")).toBeInTheDocument();
        await user.click(within(ann).getByRole("button", { name: "Take back" }));
        await user.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Take back" }));
        await waitFor(() => expect(api.deleteAccountLink).toHaveBeenCalledWith("l1"));
    });
});
