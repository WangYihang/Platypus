import { beforeEach, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, RouterProvider } from "react-router-dom";

import { LEVELS } from "@/pages/access/testLevels";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const api = vi.hoisted(() => ({
    getAccessLevels: vi.fn(),
    getAccess: vi.fn(),
    listMyPermissions: vi.fn(),
    listProjects: vi.fn(),
    checkAccess: vi.fn(),
    createRole: vi.fn(),
    changeRole: vi.fn(),
    getRoleDocument: vi.fn(),
}));
const user = vi.hoisted(() => ({ id: "u", role: "admin" }));
vi.mock("@/lib/api", () => api);
vi.mock("@/lib/auth", () => ({ getSessionUser: () => user }));

import RolePage from "./RolePage";

const role = (slug: string, builtin: boolean, permissions: string[]) => ({
    value: {
        slug,
        name: slug,
        is_builtin: builtin,
        permissions,
        document: { version: 1, kind: "role", slug, name: slug, is_global: true, is_project: true, permissions },
    },
    etag: '"1"',
});

beforeEach(() => {
    vi.resetAllMocks();
    user.role = "admin";
    api.getAccessLevels.mockResolvedValue(LEVELS);
    // Without a project only those for the server are held.
    api.getAccess.mockResolvedValue({
        permissions: [
            { slug: "admin:users", description: "Manage users.", held: true },
            { slug: "hosts:read", description: "See hosts.", held: false },
        ],
    });
    api.checkAccess.mockResolvedValue({ problems: [], warnings: [], added: [], removed: [], projects_added: [], projects_removed: [], addresses_added: [], addresses_removed: [], seen_address: "198.51.100.7", seen_range: "198.51.100.7" });
    api.getRoleDocument.mockImplementation((slug: string) =>
        Promise.resolve(slug === "lead" ? role("lead", false, ["admin:roles", "hosts:read"]) : role(slug, slug === "operator", ["files:read"])),
    );
});

function open(path: string) {
    const router = createMemoryRouter(
        [
            { path: "/admin/access-control", element: <div>the list</div> },
            { path: "/admin/access-control/new-role", element: <RolePage /> },
            { path: "/admin/access-control/roles/:slug", element: <RolePage /> },
        ],
        { initialEntries: [path] },
    );
    renderWithQueryClient(<RouterProvider router={router} />);
    return userEvent.setup();
}

const choice = (kind: string, name: string) => within(screen.getByRole("radiogroup", { name: kind })).getByRole("radio", { name });

it("lets an admin give everything", async () => {
    const u = open("/admin/access-control/roles/deployer");
    await screen.findByLabelText("Name");
    await u.click(choice("Hosts", "Change"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Save" })).toBeEnabled());
    await u.click(screen.getByRole("button", { name: "Save" }));
    expect(api.changeRole).toHaveBeenCalledWith("deployer", expect.stringContaining('"hosts:manage"'), '"1"');
    expect(await screen.findByText("the list")).toBeInTheDocument();
});

it("offers others only what their own role has", async () => {
    user.role = "lead";
    open("/admin/access-control/new-role");
    await screen.findByLabelText("Slug");
    expect(choice("Hosts", "View")).toBeEnabled();
    expect(choice("Hosts", "Change")).toBeDisabled();
    expect(choice("Files", "View")).toBeDisabled();
});

it("keeps the name of a built-in role, and where it can be given", async () => {
    open("/admin/access-control/roles/operator");
    expect(await screen.findByLabelText("Name")).toBeDisabled();
    expect(screen.getAllByRole("checkbox", { name: /Assignable/ }).every((c) => (c as HTMLInputElement).disabled)).toBe(true);
    expect(screen.queryByLabelText("Slug")).toBeNull();
    expect(screen.queryByLabelText("User of the hosts")).toBeNull();
    expect(choice("Files", "None")).toBeEnabled();
});

it("names the user of the hosts, only for a role in projects", async () => {
    const u = open("/admin/access-control/roles/deployer");
    const line = async (text: string) => within((await screen.findByText(text, { selector: "li div" })).closest("li")!);
    await u.type(await screen.findByLabelText("User of the hosts"), "deploy");
    expect((await line("Works on hosts as the user deploy")).getByLabelText("Added")).toBeInTheDocument();
    expect((await line("Works on hosts as the user of the agent, often root")).getByLabelText("Removed")).toBeInTheDocument();
    expect(screen.getByText(/Check the sudo rules and the groups of deploy/)).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole("button", { name: "Save" })).toBeEnabled());
    await u.click(screen.getByRole("button", { name: "Save" }));
    expect(JSON.parse(api.changeRole.mock.calls[0]![1] as string)).toMatchObject({ host_user: "deploy", permissions: ["files:read"] });
});

it("has no user of the hosts for a role that is not for projects", async () => {
    const u = open("/admin/access-control/new-role");
    await u.click(await screen.findByRole("checkbox", { name: "Assignable per-project" }));
    expect(screen.queryByLabelText("User of the hosts")).toBeNull();
});

it("says that a role gets another name or can be given elsewhere", async () => {
    const u = open("/admin/access-control/roles/deployer");
    await u.type(await screen.findByLabelText("Name"), " 2");
    await u.click(screen.getByRole("checkbox", { name: "Assignable globally" }));
    const line = async (text: string) => within((await screen.findByText(text, { selector: "li div" })).closest("li")!);
    expect((await line("Can be given on the whole server")).getByLabelText("Removed")).toBeInTheDocument();
    expect((await line("deployer")).getByLabelText("Removed")).toBeInTheDocument();
    expect((await line("deployer 2")).getByLabelText("Added")).toBeInTheDocument();
});
