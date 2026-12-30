import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

import { ApiError } from "@/lib/apiError";
import { withProof } from "@/lib/proof";
import type { Permission } from "@/lib/permissions";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const as = vi.hoisted(() => ({ role: "admin" as string | string[] }));
const api = vi.hoisted(() => ({
    HOST_TAG_KEY_MAX: 64,
    HOST_TAG_VALUE_MAX: 256,
    listHostFilters: vi.fn(),
    listHostPage: vi.fn(),
    listProjectMembers: vi.fn(),
    listProjectRoles: vi.fn(),
    listUsers: vi.fn(),
    addProjectMember: vi.fn(),
    removeProjectMember: vi.fn(),
    listDisplays: vi.fn(),
    joinKeysMadeBy: vi.fn(),
    listProjects: vi.fn(),
}));

vi.mock("@/lib/api", () => api);
vi.mock("@/lib/auth", () => ({ getSessionUser: () => ({ id: "u-me", username: "me", role: "viewer" }), authJSON: vi.fn(), authFetch: vi.fn(), getSession: () => null }));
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
        api.listDisplays.mockResolvedValue([]);
        api.joinKeysMadeBy.mockResolvedValue([]);
        api.listProjects.mockResolvedValue([{ id: "p1", slug: "test", name: "Test" }]);
        api.listHostFilters.mockResolvedValue({ tag: [{ value: "role=web", count: 2 }] });
        api.listHostPage.mockResolvedValue({ items: [{ id: "h1", hostname: "web-1" }, { id: "h2", hostname: "web-2" }], total: 2 });
    });

    it("asks who is there when the server wants that for a member", async () => {
        as.role = PROJECT_ADMIN;
        api.addProjectMember.mockImplementation(() => withProof(() => Promise.reject(new ApiError(403, '{"error":"x","code":"confirmation_required"}'))));
        const user = open();
        await user.click(await screen.findByRole("combobox", { name: "Role of ada" }));
        await user.click(await screen.findByRole("option", { name: "Viewer" }));
        expect(await screen.findByLabelText("Password of your account")).toBeInTheDocument();
    });

    it("limits a new member to hosts with tags, and says which these are now", async () => {
        as.role = PROJECT_ADMIN;
        const user = open();
        await user.click(await screen.findByRole("button", { name: /add member/i }));
        await user.type(screen.getByRole("textbox", { name: "User name" }), "bob");
        await user.click(screen.getByRole("radio", { name: "Only hosts with these tags" }));
        const add = within(screen.getByRole("dialog")).getAllByRole("button", { name: "Add" }).at(-1)!;
        expect(add).toBeDisabled();
        const tag = screen.getByRole("combobox", { name: "Tag" });
        await user.type(tag, "no key=x");
        expect(screen.getByText(/A tag key has letters/)).toBeInTheDocument();
        await user.clear(tag);
        await user.type(tag, "role=db{Enter}role=web{Enter}");
        expect(await screen.findByText("2 hosts now: web-1, web-2")).toBeInTheDocument();
        expect(screen.queryByText("role=db")).toBeNull();
        // What is typed and not added yet counts too.
        await user.type(tag, "env");
        await user.click(add);
        await waitFor(() => expect(api.addProjectMember).toHaveBeenCalledWith("p1", { username: "bob" }, "viewer", undefined, ["role=web", "env"]));
    });

    it("shows whose hosts are limited, and takes a limit away", async () => {
        api.listProjectMembers.mockResolvedValue([
            { user_id: "u1", username: "ada", role: "ops", limited: true, host_tags: ["role=web"] },
            { user_id: "u2", username: "bob", role: "ops", limited: true },
            { user_id: "u3", username: "eve", role: "ops" },
        ]);
        const user = open();
        expect(await screen.findByText("role=web")).toBeInTheDocument();
        expect(screen.getByText("Some hosts")).toBeInTheDocument();
        expect(screen.getByText("All hosts")).toBeInTheDocument();
        await user.click(screen.getAllByRole("button", { name: "Change hosts" })[0]!);
        await user.click(await screen.findByRole("radio", { name: "All hosts" }));
        await user.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(api.addProjectMember).toHaveBeenCalledWith("p1", { user_id: "u1" }, "ops", undefined, null));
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
        await waitFor(() => expect(api.addProjectMember).toHaveBeenCalledWith("p1", { user_id: "u2" }, "ops", undefined, undefined));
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
        expect(api.addProjectMember).toHaveBeenLastCalledWith("p1", { username: "bob" }, "viewer", undefined, undefined);
        expect(api.listUsers).not.toHaveBeenCalled();
    });

    it("tells before a removal, a lesser role and a limit which displays go dark", async () => {
        as.role = PROJECT_ADMIN;
        api.listDisplays.mockResolvedValue([
            { id: "d1", name: "Hall", made_by_id: "u1" },
            { id: "d2", name: "Stairs", made_by_id: "u3" },
        ]);
        const user = open();
        await user.click((await screen.findAllByRole("button", { name: "Remove" }))[0]!);
        expect(await screen.findByText(/The display Hall goes dark/)).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "Cancel" }));

        const choose = async (role: string) => {
            await user.click(screen.getByRole("combobox", { name: "Role of ada" }));
            await user.click(await screen.findByRole("option", { name: new RegExp(`^${role}`) }));
        };
        await choose("Admin");
        await waitFor(() => expect(api.addProjectMember).toHaveBeenCalledTimes(1));
        await choose("Viewer");
        const dialog = await screen.findByRole("alertdialog", { name: "A display goes dark" });
        expect(api.addProjectMember).toHaveBeenCalledTimes(1);
        await user.click(within(dialog).getByRole("button", { name: "Change role" }));
        await waitFor(() => expect(api.addProjectMember).toHaveBeenLastCalledWith("p1", { user_id: "u1" }, "viewer", undefined, undefined));

        await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
        await user.click(screen.getAllByRole("button", { name: "Change hosts" })[0]!);
        expect(screen.queryByText(/goes dark/)).toBeNull();
        await user.click(screen.getByRole("radio", { name: "Only hosts with these tags" }));
        expect(await screen.findByText(/The display Hall goes dark/)).toBeInTheDocument();
    });

    it("tells before a removal, a lesser role and a limit which join keys stay valid", async () => {
        as.role = PROJECT_ADMIN;
        api.joinKeysMadeBy.mockImplementation((_project: string, user: string) => Promise.resolve(user === "u1" ? [{ key_id: "plt_1", description: "Web image" }, { key_id: "plt_2" }] : []));
        const user = open();
        await user.click((await screen.findAllByRole("button", { name: "Remove" }))[0]!);
        expect(await screen.findByTestId("keys-stay")).toHaveTextContent("These join keys, which ada made, stay valid, as images may need them: Web image, plt_2.");
        expect(await screen.findByRole("link", { name: "Revoke those" })).toHaveAttribute("href", "/projects/test/hosts/enrollment/join-keys");
        await user.click(screen.getByRole("button", { name: "Cancel" }));

        await user.click(screen.getByRole("combobox", { name: "Role of ada" }));
        await user.click(await screen.findByRole("option", { name: /^Viewer/ }));
        const dialog = await screen.findByRole("alertdialog", { name: "2 join keys stay valid" });
        expect(api.addProjectMember).not.toHaveBeenCalled();
        await user.click(within(dialog).getByRole("button", { name: "Cancel" }));

        await user.click(screen.getAllByRole("button", { name: "Change hosts" })[0]!);
        await user.click(screen.getByRole("radio", { name: "Only hosts with these tags" }));
        expect(await screen.findByTestId("keys-stay")).toBeInTheDocument();
    });

    it("shows custom roles by name, and fixes one the caller may not take away", async () => {
        open();
        expect(await screen.findByRole("combobox", { name: "Role of ada" })).toHaveTextContent("On call");
        await waitFor(() => expect(screen.getByRole("combobox", { name: "Role of ada" })).toBeEnabled());
        expect(screen.getByRole("combobox", { name: "Role of eve" })).toBeDisabled();
    });

    it("moves the end of a member, and takes it away", async () => {
        const ends = new Date(Date.now() + 2 * 86_400_000).toISOString();
        api.listProjectMembers.mockResolvedValue([{ user_id: "u1", username: "ada", role: "ops", ends_at: ends }]);
        const user = open();
        expect(await screen.findByText("in 2 days")).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "Change end" }));
        await user.click(screen.getByRole("combobox", { name: "Access ends" }));
        await user.click(await screen.findByRole("option", { name: "No end" }));
        await user.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(api.addProjectMember).toHaveBeenCalledWith("p1", { user_id: "u1" }, "ops", null, undefined));
    });

    it("offers somebody whose own access ends no later end", async () => {
        as.role = PROJECT_ADMIN;
        const own = new Date(Date.now() + 8 * 86_400_000).toISOString();
        api.listProjectMembers.mockResolvedValue([{ user_id: "u-me", username: "me", role: "boss", ends_at: own }]);
        const user = open();
        await user.click(await screen.findByRole("button", { name: /add member/i }));
        await user.click(screen.getByRole("combobox", { name: "Access ends" }));
        await screen.findByRole("option", { name: "In 7 days" });
        expect(screen.queryByRole("option", { name: "No end" })).toBeNull();
        expect(screen.queryByRole("option", { name: "In 30 days" })).toBeNull();
    });

    it("offers others nothing to change", async () => {
        as.role = "viewer";
        open();
        expect(await screen.findByText("On call")).toBeInTheDocument();
        expect(screen.queryByRole("button", { name: /add member|remove/i })).toBeNull();
        expect(screen.queryByRole("combobox")).toBeNull();
    });
});
