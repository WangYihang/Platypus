import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Outlet, RouterProvider, createMemoryRouter } from "react-router-dom";

import { renderWithQueryClient } from "../testing/renderWithQueryClient";

vi.mock("../layout/ProjectShell", () => {
    const project = { id: "p1", slug: "test-project", name: "Test Project" };
    return {
        default: () => <Outlet />,
        useCurrentProject: () => project,
        useShell: () => ({ project, projects: [project] }),
    };
});
vi.mock("../layout/RequireAuth", () => ({ default: () => <Outlet /> }));

const user = vi.hoisted(() => ({ role: "admin" }));
vi.mock("@/lib/auth", async (original) => ({
    ...(await original<typeof import("@/lib/auth")>()),
    getSessionUser: () => ({ id: "u1", username: "ada", role: user.role }),
}));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(user.role) };
});
vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    listHosts: vi.fn().mockResolvedValue([]),
    listInstallArtifacts: vi.fn().mockResolvedValue({ items: [] }),
    listInstallPlatforms: vi.fn().mockResolvedValue({ channel: "stable", platforms: [{ os: "linux", arch: "amd64" }] }),
    listEnrollmentTokens: vi.fn().mockResolvedValue({ items: [] }),
    listPendingApprovals: vi.fn().mockResolvedValue([]),
    pendingApprovalCount: vi.fn().mockResolvedValue(2),
    listProjectMembers: vi.fn(() => Promise.resolve([{ user_id: "u1", username: "ada", role: user.role }])),
}));

import { routeTree } from "../routes";

// Pages are lazy: the first one in a file waits for a real import, which a
// busy machine stretches past the default second.
const patient = { timeout: 4000 };

function renderAt(path: string) {
    const router = createMemoryRouter(routeTree, { initialEntries: [path] });
    renderWithQueryClient(<RouterProvider router={router} />);
    return () => router.state.location.pathname + router.state.location.search + router.state.location.hash;
}

beforeEach(() => {
    user.role = "admin";
});

describe("addresses", () => {
    it.each([
        ["/projects/x/enrollment", "/projects/x/hosts/enrollment/approvals"],
        ["/projects/x/enrollment/tokens?a=1#b", "/projects/x/hosts/enrollment/tokens?a=1#b"],
        ["/projects/x/members?q=ada", "/projects/x/settings/members?q=ada"],
        ["/projects/x/settings", "/projects/x/settings/general"],
        ["/projects/x?enroll=1", "/projects/x/overview?enroll=1"],
        ["/projects/x/hosts/h1?tab=2", "/projects/x/hosts/h1/info?tab=2"],
        ["/projects/x/activity", "/projects/x/activity/sessions"],
        ["/admin", "/admin/users"],
        ["/nonsense", "/projects"],
    ])("%s opens %s", async (from, to) => {
        const at = renderAt(from);
        await waitFor(() => expect(at()).toBe(to), patient);
    });
});

describe("enrollment", () => {
    it("starts with the hosts waiting for approval, and counts them", async () => {
        renderAt("/projects/x/enrollment");
        const nav = await screen.findByRole("navigation", { name: "Enrollment pages" }, patient);
        await waitFor(() =>
            expect([...nav.querySelectorAll("a")].map((a) => a.textContent)).toEqual([
                "Approvals2",
                "Install commands",
                "Join keys",
                "Enrollment tokens",
            ]),
        );
        expect(await screen.findByText("No pending hosts", undefined, patient)).toBeInTheDocument();
    });

    // These tokens only let an agent join: they are not account API tokens,
    // and the page must not call them access tokens or PATs.
    it("speaks of enrollment tokens", async () => {
        renderAt("/projects/x/hosts/enrollment/tokens");
        await userEvent.click(await screen.findByRole("button", { name: /issue (an? )?enrollment token/i }, patient));
        expect(await screen.findByRole("heading", { name: /enrollment token/i })).toBeInTheDocument();
        expect(document.body.textContent).not.toMatch(/access token|\bPATs?\b/i);
    });

    it("offers an operator what they may use", async () => {
        user.role = "operator";
        renderAt("/projects/x/hosts/enrollment/tokens");
        expect(await screen.findByText("You need permission to use hosts:enroll", undefined, patient)).toBeInTheDocument();
        expect(screen.getByRole("link", { name: /Approvals/ })).toBeInTheDocument();
        expect(screen.queryByRole("link", { name: "Enrollment tokens" })).toBeNull();
    });
});

describe("settings", () => {
    it.each(["viewer", "operator"])("a %s sees the members but not the administration", async (role) => {
        user.role = role;
        renderAt("/projects/x/members");
        expect(await screen.findByText("ada", undefined, patient)).toBeInTheDocument();
        expect(screen.getByRole("link", { name: "Members" })).toHaveAttribute("aria-current", "page");
        expect(screen.queryByRole("link", { name: "Data collection" })).toBeNull();
        expect(screen.queryByRole("button", { name: "Remove" })).toBeNull();
    });
});
