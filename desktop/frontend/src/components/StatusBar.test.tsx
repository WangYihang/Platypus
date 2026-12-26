import { screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const now = vi.hoisted(() => ({ role: "admin", info: {} }));
vi.mock("@/lib/useAccess", () => ({ useAccess: () => accessAs(now.role) }));
vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    getServerInfo: vi.fn(() => Promise.resolve(now.info)),
}));
vi.mock("./AdminNotices", () => ({ default: () => null }));
vi.mock("./RunningTasks", () => ({ default: () => null }));
vi.mock("./TransfersDrawer", () => ({ TransfersButton: () => null }));

import StatusBar from "./StatusBar";

const show = () => renderWithQueryClient(<MemoryRouter><StatusBar /></MemoryRouter>);
beforeEach(() => Object.assign(now, { role: "admin", info: { version: "2.8.0" } }));

it("shows the version, which leads administrators to the server", async () => {
    show();
    const link = await screen.findByRole("link", { name: "v2.8.0" });
    expect(link).toHaveAttribute("href", "/admin/server");
    expect(link).toHaveClass("max-md:hidden");
});

it("shows it to others without a link, and an edition by its name", async () => {
    Object.assign(now, { role: "viewer", info: { version: "2.8.0", edition: "example.1" } });
    show();
    expect(await screen.findByText("v2.8.0 (Example 1)")).toBeInTheDocument();
    expect(screen.queryByRole("link")).toBeNull();
});
