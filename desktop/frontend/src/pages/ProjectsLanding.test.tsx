import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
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

import ProjectsLanding from "./ProjectsLanding";

function renderInRouter(ui: React.ReactElement) {
    return render(<MemoryRouter>{ui}</MemoryRouter>);
}

// The empty state on /projects used to read "An admin creates projects
// from the sidebar." That copy is accurate for admins (who DO see a
// New project button) but unhelpful for viewers/operators — they
// don't have the button and reading "an admin creates them" leaves
// them stuck. Branch the copy on role so each audience reads
// something they can act on.

describe("<ProjectsLanding> empty state", () => {
    it("tells admins they can create projects from the project menu", () => {
        useShellMock.mockReturnValue({
            projects: [],
            project: null,
            refresh: vi.fn(),
            loading: false,
        });
        as.role = "admin";
        renderInRouter(<ProjectsLanding />);
        expect(
            screen.getByText(/use new project in the project menu/i),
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
