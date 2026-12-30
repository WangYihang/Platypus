import { act, screen } from "@testing-library/react";
import { RouterProvider, createMemoryRouter, Outlet, MemoryRouter } from "react-router-dom";
import { beforeAll, describe, expect, it, vi } from "vitest";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

vi.mock("@/layout/RequireAuth", () => ({ default: () => <Outlet /> }));
vi.mock("@/layout/ProjectShell", () => ({ default: () => <Outlet />, useShell: () => ({ project: null, projects: [] }) }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs("admin") };
});
vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    getServerInfo: vi.fn().mockResolvedValue({ version: "v2.8.0", started_at: "2026-12-01T00:00:00Z" }),
    getServerBackup: vi.fn().mockResolvedValue({}),
    getServerStorage: vi.fn().mockResolvedValue({ disks: [], parts: [] }),
    getServerChecks: vi.fn().mockResolvedValue({
        checks: [{ name: "sample:notes", state: "warning", reason: { code: "sample:many", values: { count: 2 } }, fix: { code: "sample:fewer" }, as_of: "2026-12-01T00:00:00Z" }],
        problems: 1, unknown: 0,
    }),
    getNewVersion: vi.fn().mockResolvedValue({}),
}));

import AdminNotices from "@/components/AdminNotices";
import { setLanguage, startLanguage } from "@/i18n";
import { reasonText } from "@/lib/detailText";
import Login from "@/pages/Login";
import AdminServer from "@/pages/admin/AdminServer";
import { routeTree } from "@/routes";

const open = (path: string) => renderWithQueryClient(<RouterProvider router={createMemoryRouter(routeTree, { initialEntries: [path] })} />);

beforeAll(startLanguage); // as main.tsx

// Every place where an edition adds to the pages (edition/types.ts). In
// vitest.config.ts this folder is @edition for these tests.
describe("an edition", () => {
    it("adds to the sign-in form, and knows the server and the way back", async () => {
        renderWithQueryClient(
            <MemoryRouter initialEntries={[{ pathname: "/login", state: { from: { pathname: "/projects/web", search: "?a=1" } } }]}>
                <Login onLoggedIn={vi.fn()} initialURL="https://hub.example.com" />
            </MemoryRouter>,
        );
        const link = screen.getByRole("link", { name: "The sample says" });
        expect(screen.getByRole("tabpanel", { name: "Log in" })).toContainElement(link);
        expect(link).toHaveAttribute("href", "https://hub.example.com/sample?from=/projects/web?a=1");
    });

    it("adds to the status bar and to the page about the server", async () => {
        renderWithQueryClient(<MemoryRouter><AdminNotices /><AdminServer /></MemoryRouter>);
        expect(await screen.findByRole("note")).toHaveTextContent("The sample says");
        expect(await screen.findByRole("region", { name: "Sample card" })).toBeInTheDocument();
        const row = await screen.findByRole("listitem");
        for (const words of ["Notes", "2 notes", "Take fewer notes."]) expect(row).toHaveTextContent(words);
    });

    it("adds a page with texts of its own, and its line in the menu", async () => {
        await setLanguage("zh-CN");
        open("/admin/sample");
        expect(await screen.findByRole("link", { name: "示例" }, { timeout: 4000 })).toHaveAttribute("href", "/admin/sample");
        expect(await screen.findByRole("heading", { name: "示例页面" }, { timeout: 4000 })).toBeInTheDocument();
        expect(reasonText("the sample is late by 3 days")).toBe("示例晚了 3 天");
        expect(reasonText("permission denied")).toBe("没有权限");
        await act(() => setLanguage("en-US"));
        expect(await screen.findByRole("heading", { name: "The sample page" })).toBeInTheDocument();
    });
});
