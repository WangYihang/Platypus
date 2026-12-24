import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

vi.mock("../lib/auth", () => ({
    logout: vi.fn().mockResolvedValue(undefined),
    changePassword: vi.fn(),
    SessionUser: undefined,
}));

import { setLanguage } from "@/i18n";
import type { Permission } from "@/lib/permissions";
const as = vi.hoisted(() => ({ role: "operator" as string | Permission[] }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(as.role) };
});

import UserMenu from "./UserMenu";

const operatorUser = {
    id: "u2",
    username: "bob",
    role: "operator" as const,
};

function renderInRouter(ui: React.ReactElement) {
    return render(<MemoryRouter>{ui}</MemoryRouter>);
}

// The menu has Account, Preferences and sign-out for every role, and Admin for those
// who have its tab.

describe("<UserMenu>", () => {
    it("opens the popover and surfaces Account + Preferences links", async () => {
        const user = userEvent.setup();
        renderInRouter(<UserMenu user={operatorUser} serverURL="https://example/" />);

        await user.click(screen.getByRole("button", { name: /user menu/i }));

        const account = screen.getByRole("link", { name: /^account$/i });
        expect(account).toBeInTheDocument();
        expect(account).toHaveAttribute("href", "/account");

        const prefs = screen.getByRole("link", { name: /preferences/i });
        expect(prefs).toBeInTheDocument();
        expect(prefs).toHaveAttribute("href", "/preferences");

        expect(screen.getByRole("link", { name: "AI agents" })).toHaveAttribute("href", "/account/ai-agents");
    });

    it("links to the project in the language of the UI, without a referrer", async () => {
        const user = userEvent.setup();
        await setLanguage("zh-CN");
        renderInRouter(<UserMenu user={operatorUser} serverURL="https://example/" />);

        await user.click(screen.getByRole("button", { name: /用户菜单/ }));

        const links = screen.getAllByRole("link").filter((a) => a.getAttribute("target") === "_blank");
        expect(links.map((a) => [a.textContent, a.getAttribute("href"), a.getAttribute("rel")])).toEqual([
            ["文档", "https://platypus.execve.workers.dev/zh/docs/install/", "noreferrer"],
            ["官网", "https://platypus.execve.workers.dev/zh/", "noreferrer"],
            ["GitHub", "https://github.com/WangYihang/Platypus", "noreferrer"],
            ["反馈问题", "https://github.com/WangYihang/Platypus/issues/new/choose", "noreferrer"],
        ]);
        await setLanguage("en-US");
        expect(await screen.findByRole("link", { name: "Documentation" })).toHaveAttribute("href", "https://platypus.execve.workers.dev/docs/install/");
    });

    it.each([
        ["admin", ["Account", "Preferences", "Admin", "AI agents", "Manage servers…"]],
        [["admin:settings"] as Permission[], ["Account", "Preferences", "Admin", "AI agents", "Manage servers…"]],
        ["operator", ["Account", "Preferences", "AI agents", "Manage servers…"]],
    ])("offers the pages %s may open", async (role, pages) => {
        as.role = role;
        const user = userEvent.setup();
        renderInRouter(<UserMenu user={operatorUser} serverURL="https://example/" />);

        await user.click(screen.getByRole("button", { name: /user menu/i }));

        const links = screen.getAllByRole("link").filter((a) => !a.hasAttribute("target"));
        expect(links.map((a) => a.textContent)).toEqual(pages);
        expect(screen.queryByRole("link", { name: "Admin" })?.getAttribute("href")).toBe(pages.includes("Admin") ? "/admin" : undefined);
    });
});
