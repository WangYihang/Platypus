import { describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

import { renderWithQueryClient } from "../../testing/renderWithQueryClient";

vi.mock("../../lib/auth", () => ({
    getSessionUser: () => ({
        id: "u-test",
        username: "ada",
        role: "admin" as const,
    }),
}));

const listRBACRoles = vi.fn();
const listRBACPermissions = vi.fn();
const deleteRBACRole = vi.fn();

vi.mock("../../lib/api", () => ({
    listRBACRoles: (...args: unknown[]) => listRBACRoles(...args),
    listRBACPermissions: (...args: unknown[]) => listRBACPermissions(...args),
    deleteRBACRole: (...args: unknown[]) => deleteRBACRole(...args),
}));

import AdminAccessControl from "./AdminAccessControl";

function renderInRouter(ui: React.ReactElement) {
    return renderWithQueryClient(<MemoryRouter>{ui}</MemoryRouter>);
}

describe("<AdminAccessControl>", () => {
    it("renders Roles / Permissions tabs", () => {
        listRBACRoles.mockResolvedValue([]);
        listRBACPermissions.mockResolvedValue([]);
        renderInRouter(<AdminAccessControl />);
        expect(screen.getByTestId("access-control-tabs")).toBeInTheDocument();
        expect(screen.getByRole("tab", { name: /roles/i })).toBeInTheDocument();
        expect(screen.getByRole("tab", { name: /permissions/i })).toBeInTheDocument();
    });

    it("Roles tab loads roles on mount and shows builtins", async () => {
        listRBACRoles.mockResolvedValue([
            {
                slug: "viewer", name: "Viewer", is_builtin: true,
                is_global: true, is_project: true,
                created_at: "", updated_at: "",
            },
            {
                slug: "operator", name: "Operator", is_builtin: true,
                is_global: true, is_project: true,
                created_at: "", updated_at: "",
            },
        ]);
        listRBACPermissions.mockResolvedValue([]);
        renderInRouter(<AdminAccessControl />);
        // useQuery resolves asynchronously even after the queryFn
        // returns; assert via findByText so we await the rerender.
        expect(await screen.findByText(/^Viewer$/)).toBeInTheDocument();
        expect(screen.getByText(/^Operator$/)).toBeInTheDocument();
    });

    it("switching to Permissions tab loads catalogue", async () => {
        const user = userEvent.setup();
        listRBACRoles.mockResolvedValue([]);
        listRBACPermissions.mockResolvedValue([
            { slug: "hosts:read", resource: "hosts", description: "List hosts." },
            { slug: "hosts:exec", resource: "hosts", description: "Run commands." },
        ]);
        renderInRouter(<AdminAccessControl />);
        await user.click(screen.getByRole("tab", { name: /permissions/i }));
        expect(await screen.findByText("hosts:read")).toBeInTheDocument();
        expect(screen.getByText("hosts:exec")).toBeInTheDocument();
    });

    it("links to the pages of a role", async () => {
        listRBACRoles.mockResolvedValue([
            { slug: "on-call", name: "On call", is_builtin: false, is_global: true, is_project: true, created_at: "", updated_at: "" },
        ]);
        renderInRouter(<AdminAccessControl />);
        expect(await screen.findByRole("link", { name: "On call" })).toHaveAttribute("href", "/admin/access-control/roles/on-call");
        expect(screen.getByRole("link", { name: /new role/i })).toHaveAttribute("href", "/admin/access-control/new-role");
    });
});
