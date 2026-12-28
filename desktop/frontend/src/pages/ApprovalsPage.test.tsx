import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { RouterProvider, createMemoryRouter } from "react-router-dom";
import { expect, it, vi } from "vitest";

import LeaveGuard from "@/layout/LeaveGuard";
import type { Host } from "@/lib/api";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "proj", name: "Proj" }) }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs("admin") };
});
const api = vi.hoisted(() => ({ listPendingApprovals: vi.fn(), approveHost: vi.fn() }));
vi.mock("@/lib/api", async (original) => ({ ...(await original<object>()), ...api }));

import ApprovalsPage from "./ApprovalsPage";

const host = { id: "h1", project_id: "p1", hostname: "web-1", fingerprint: "0123456789abcdef", approval_status: "pending" } as Host;

it("asks before a typed reason is lost, and not once it was sent", async () => {
    api.listPendingApprovals.mockResolvedValue([host]);
    api.approveHost.mockImplementation(async () => void api.listPendingApprovals.mockResolvedValue([]));
    const router = createMemoryRouter([{ path: "/", element: <><ApprovalsPage /><LeaveGuard /></> }, { path: "/other", element: "other" }]);
    renderWithQueryClient(<RouterProvider router={router} />);
    const reason = await screen.findByRole("textbox", { name: /web-1/ });
    await userEvent.type(reason, "our new server");
    await act(() => router.navigate("/other"));
    expect(await screen.findByText("Discard unsaved text?")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Keep editing" }));
    expect(reason).toHaveValue("our new server");

    await userEvent.click(screen.getByRole("button", { name: "Approve" }));
    expect(api.approveHost).toHaveBeenCalledWith("p1", "h1", "our new server");
    await waitFor(() => expect(screen.queryByRole("textbox", { name: /web-1/ })).toBeNull());
    await act(() => router.navigate("/other"));
    expect(await screen.findByText("other")).toBeInTheDocument();
});
