import { screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { expect, it, vi } from "vitest";

vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "shop", name: "Shop" }) }));
vi.mock("@/layout/useRouteHost", () => ({ useRouteHost: () => ({}) }));
vi.mock("@/layout/SubNav", () => ({ default: () => null }));
vi.mock("@/components/EnrollmentWaitBanner", () => ({ default: () => null }));
vi.mock("./fleet/enroll/EnrollAgentWizard", () => ({ default: () => null }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs("viewer") };
});
vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    getHostSummary: vi.fn(async () => ({ approved: 20, online: 3, waiting: 16, offline: 1 })),
    listHostFilters: vi.fn(async () => ({ status: [{ value: "online", count: 3 }] })),
}));

import { TooltipProvider } from "@/components/ui/tooltip";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";
import HostsShell from "./HostsShell";

it("tells the hosts that wait for the server from those that are offline", async () => {
    renderWithQueryClient(
        <TooltipProvider>
            <MemoryRouter initialEntries={["/projects/shop/hosts"]}>
                <HostsShell />
            </MemoryRouter>
        </TooltipProvider>,
    );
    expect(await screen.findByText("16 reconnecting")).toBeInTheDocument();
    expect(screen.getByText("1 offline")).toBeInTheDocument();
});
