import { describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

let useShellMock = vi.fn();
const as = vi.hoisted(() => ({ role: "admin" }));

vi.mock("../layout/ProjectShell", () => ({
    useShell: () => useShellMock(),
}));

vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(as.role) };
});

vi.mock("@/lib/auth", () => ({ getSessionUser: () => ({ id: "u", username: "ada", role: "viewer" }) }));

const listed = vi.hoisted(() => vi.fn(() => Promise.resolve([])));
vi.mock("../lib/api", () => ({ listProjects: listed }));
vi.mock("../layout/server-switcher/hooks", () => ({ useActiveServer: () => ({ name: "ops.example" }) }));

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import ProjectsLanding from "./ProjectsLanding";

function renderInRouter(ui: React.ReactElement) {
    return renderWithQueryClient(<MemoryRouter>{ui}</MemoryRouter>);
}

// The empty state on /projects used to read "An admin creates projects
// from the sidebar." That copy is accurate for admins (who DO see a
// New project button) but unhelpful for viewers/operators — they
// don't have the button and reading "an admin creates them" leaves
// them stuck. Branch the copy on role so each audience reads
// something they can act on.

describe("<ProjectsLanding> empty state", () => {
    it("tells admins they can create projects", () => {
        useShellMock.mockReturnValue({
            projects: [],
            project: null,
            refresh: vi.fn(),
            loading: false,
        });
        as.role = "admin";
        renderInRouter(<ProjectsLanding />);
        expect(
            screen.getByText(/use new project to create one/i),
        ).toBeInTheDocument();
    });

    it("tells others whom to ask, and for which user name", () => {
        useShellMock.mockReturnValue({
            projects: [],
            project: null,
            refresh: vi.fn(),
            loading: false,
        });
        as.role = "operator";
        renderInRouter(<ProjectsLanding />);
        expect(
            screen.getByText(/ask a project.s admin or a server admin/i),
        ).toHaveTextContent(/user name: ada$/);
        expect(
            screen.queryByText(/use new project/i),
        ).toBeNull();
    });
});

describe("<ProjectsLanding>", () => {
    const project = (slug: string, counts = {}) => ({ id: slug, slug, name: slug, created_at: "2026-01-01T00:00:00Z", ...counts });
    const shell = () => ({
        projects: [project("a", { host_count: 3, online_count: 2 }), project("b", { host_count: 0, online_count: 0 }), project("c")],
        loading: false,
        createProject: vi.fn(),
    });

    it("names the server, and counts the hosts of the projects that say", () => {
        useShellMock.mockReturnValue(shell());
        as.role = "operator";
        renderInRouter(<ProjectsLanding />);
        expect(screen.getByText("Projects on ops.example")).toBeInTheDocument();
        expect(screen.getAllByText(/online$/).map((e) => e.textContent)).toEqual(["3 hosts, 2 online", "0 hosts, 0 online"]);
        expect(screen.queryByRole("button", { name: "New project" })).toBeNull();
    });

    it("opens the dialog for a new project", async () => {
        const state = shell();
        useShellMock.mockReturnValue(state);
        as.role = "admin";
        renderInRouter(<ProjectsLanding />);
        await userEvent.click(screen.getByRole("button", { name: "New project" }));
        expect(state.createProject).toHaveBeenCalledOnce();
    });
});
