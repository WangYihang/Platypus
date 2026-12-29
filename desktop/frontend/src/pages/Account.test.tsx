import { describe, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";

import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";

vi.mock("../lib/auth", () => ({
    getSession: () => null,
    getSessionUser: () => ({
        id: "u-test",
        username: "ada",
        role: "admin" as const,
    }),
    changePassword: vi.fn().mockResolvedValue(undefined),
    InvalidCredentialsError: class extends Error {},
}));

const listAccountPATs = vi.fn().mockResolvedValue([]);
const revokeAccountPAT = vi.fn().mockResolvedValue(undefined);

vi.mock("../lib/api", () => ({
    listAccountPATs: (...args: unknown[]) => listAccountPATs(...args),
    revokeAccountPAT: (...args: unknown[]) => revokeAccountPAT(...args),
    getSecondFactor: () => Promise.resolve({ enabled: false, recovery_codes_left: 0, required: false }),
}));

vi.mock("../lib/api/passkeys", () => ({ listPasskeys: () => Promise.resolve({ passkeys: [], unavailable: "ip_address" }) }));

// Only for the AI agents tab.
vi.mock("../layout/ProjectShell", () => ({ useShell: () => ({ projects: [] }) }));

import Account from "./Account";

// The user's own settings on the server: identity, password, tokens (pat_…), and the tokens
// of AI agents, which have a test of their own.

function renderInRouter(ui: React.ReactElement) {
    return render(
        <MemoryRouter initialEntries={["/account"]}>
            <Routes>
                <Route path="/account/:tab?" element={ui} />
            </Routes>
        </MemoryRouter>,
    );
}

describe("<Account>", () => {
    it("renders an Account title in the page header", () => {
        renderInRouter(<Account />);
        expect(screen.getByText(/^Account$/)).toBeInTheDocument();
    });

    it("renders the tabs container with Identity / Sign-in / Tokens", () => {
        renderInRouter(<Account />);
        expect(screen.getByTestId("account-tabs")).toBeInTheDocument();
        expect(screen.getByRole("tab", { name: /identity/i })).toBeInTheDocument();
        expect(screen.getByRole("tab", { name: /sign-in/i })).toBeInTheDocument();
        expect(screen.getByRole("tab", { name: /tokens/i })).toBeInTheDocument();
    });

    it("Identity tab is the default and shows the username / role card", () => {
        renderInRouter(<Account />);
        expect(
            screen.getByRole("tab", { name: /identity/i, selected: true }),
        ).toBeInTheDocument();
        // Username appears inside the Identity card.
        expect(screen.getByText("ada")).toBeInTheDocument();
    });

    it("switching to the Sign-in tab reveals the change-password form", async () => {
        const user = userEvent.setup();
        renderInRouter(<Account />);
        await user.click(screen.getByRole("tab", { name: /sign-in/i }));
        expect(screen.getByLabelText(/current password/i)).toBeInTheDocument();
        expect(screen.getByLabelText(/^new password$/i)).toBeInTheDocument();
        expect(screen.getByLabelText(/confirm new password/i)).toBeInTheDocument();
        expect(
            screen.getByRole("button", { name: /update password/i }),
        ).toBeInTheDocument();
    });

    it("ends the tokens with a new password, and says which, unless the box is ticked", async () => {
        const { changePassword } = await import("../lib/auth");
        const mocked = vi.mocked(changePassword);
        mocked.mockClear();
        const token = { scopes: [], all_projects: true, created_at: "2026-04-28T00:00:00Z", expires_at: "2099-01-01T00:00:00Z", revoked: false };
        listAccountPATs.mockResolvedValueOnce([
            { ...token, token_id: "a", name: "deploy" },
            { ...token, token_id: "b", name: "laptop", last_used_at: "2026-04-28T00:00:00Z" },
            { ...token, token_id: "c", name: "over", expires_at: "2026-01-01T00:00:00Z" },
        ]);
        const user = userEvent.setup();
        renderInRouter(<Account />);
        await user.click(screen.getByRole("tab", { name: /sign-in/i }));
        expect(await screen.findByText(/revokes your 2 access tokens below/)).toBeInTheDocument();
        expect(screen.getByText("deploy").closest("li")).toHaveTextContent("Never used");
        expect(screen.getByText("laptop").closest("li")).toHaveTextContent(/Last used/);
        expect(screen.queryByText("over")).toBeNull();
        const change = async () => {
            await user.type(screen.getByLabelText(/current password/i), "old-password");
            await user.type(screen.getByLabelText(/^new password$/i), "new-password-1");
            await user.type(screen.getByLabelText(/confirm new password/i), "new-password-1");
            await user.click(screen.getByRole("button", { name: /update password/i }));
        };
        mocked.mockRejectedValueOnce(new Error("try again"));
        await change();
        await waitFor(() => expect(mocked).toHaveBeenLastCalledWith("old-password", "new-password-1", true));
        await user.click(screen.getByRole("checkbox", { name: "Keep these tokens and links" }));
        await user.click(screen.getByRole("button", { name: /update password/i }));
        await waitFor(() => expect(mocked).toHaveBeenLastCalledWith("old-password", "new-password-1", false));
    });

    it("switching to Tokens tab loads the PAT list", async () => {
        const user = userEvent.setup();
        listAccountPATs.mockClear();
        listAccountPATs.mockResolvedValueOnce([]);
        renderInRouter(<Account />);
        await user.click(screen.getByRole("tab", { name: /tokens/i }));
        await waitFor(() => {
            expect(listAccountPATs).toHaveBeenCalled();
        });
        // Empty state copy.
        expect(await screen.findByText(/no personal access tokens/i)).toBeInTheDocument();
    });

    it("lists where a token works, and links to change it unless it is over", async () => {
        const user = userEvent.setup();
        const token = { scopes: ["hosts:read"], all_projects: false, created_at: "2026-04-28T00:00:00Z", expires_at: "2099-01-01T00:00:00Z", revoked: false };
        listAccountPATs.mockResolvedValueOnce([
            { ...token, token_id: "pat_a", name: "deploy", projects: ["web", "shop"] },
            { ...token, token_id: "pat_b", name: "lost" },
            { ...token, token_id: "pat_c", name: "old", scopes: [], all_projects: true, revoked: true },
        ]);
        renderInRouter(<Account />);
        await user.click(screen.getByRole("tab", { name: /tokens/i }));
        const row = async (name: string) => within((await screen.findByText(name)).closest("tr")!);
        expect((await row("deploy")).getByText("web, shop")).toBeInTheDocument();
        expect((await row("deploy")).getByRole("link", { name: "Edit deploy" })).toHaveAttribute("href", "/account/tokens/pat_a");
        expect((await row("lost")).getByText("None")).toBeInTheDocument();
        expect((await row("old")).getByText("All")).toBeInTheDocument();
        expect((await row("old")).getByText(/only what every signed-in user may/)).toBeInTheDocument();
        expect((await row("old")).queryByRole("link")).toBeNull();
        expect(screen.getByRole("link", { name: /issue token/i })).toHaveAttribute("href", "/account/tokens/new");
    });
});
