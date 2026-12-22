import { describe, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";

import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";

vi.mock("../lib/auth", () => ({
    getSessionUser: () => ({
        id: "u-test",
        username: "ada",
        role: "admin" as const,
    }),
    changePassword: vi.fn().mockResolvedValue(undefined),
    InvalidCredentialsError: class extends Error {},
}));

const listAccountPATs = vi.fn().mockResolvedValue([]);
const issueAccountPAT = vi.fn().mockResolvedValue({
    token_id: "pat_new",
    token: "pat_new.SECRETSECRETSECRET",
    name: "ci-bot",
    scopes: ["hosts:read"],
    created_at: "2026-04-28T00:00:00Z",
    expires_at: "2026-07-27T00:00:00Z",
});
const revokeAccountPAT = vi.fn().mockResolvedValue(undefined);
const listMyPermissions = vi
    .fn()
    .mockResolvedValue(["hosts:read", "hosts:exec", "files:read"]);

vi.mock("../lib/api", () => ({
    listAccountPATs: (...args: unknown[]) => listAccountPATs(...args),
    issueAccountPAT: (...args: unknown[]) => issueAccountPAT(...args),
    revokeAccountPAT: (...args: unknown[]) => revokeAccountPAT(...args),
    listMyPermissions: (...args: unknown[]) => listMyPermissions(...args),
}));

// Only for the AI agents tab.
vi.mock("../layout/ProjectShell", () => ({ useShell: () => ({ projects: [] }) }));

import Account from "./Account";

// Account is the home of *user-level, server-side* settings. Tabs:
//   1. Identity   — read-only username / role / id card.
//   2. Password   — change-password form (ends other sessions; optionally
//                   revokes the caller's PATs).
//   3. Tokens     — manage user-self PATs (`pat_*`).
//   4. AI agents  — tested in account/agents/agents.test.tsx.
//
// The Tokens tab is a real GitHub-style PAT surface: distinct from the
// project-scoped enrollment tokens that admins mint for agent bootstrap.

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

    it("renders the tabs container with Identity / Password / Tokens", () => {
        renderInRouter(<Account />);
        expect(screen.getByTestId("account-tabs")).toBeInTheDocument();
        expect(screen.getByRole("tab", { name: /identity/i })).toBeInTheDocument();
        expect(screen.getByRole("tab", { name: /password/i })).toBeInTheDocument();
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

    it("switching to Password tab reveals the change-password form", async () => {
        const user = userEvent.setup();
        renderInRouter(<Account />);
        await user.click(screen.getByRole("tab", { name: /password/i }));
        expect(screen.getByLabelText(/current password/i)).toBeInTheDocument();
        expect(screen.getByLabelText(/^new password$/i)).toBeInTheDocument();
        expect(screen.getByLabelText(/confirm new password/i)).toBeInTheDocument();
        expect(
            screen.getByRole("button", { name: /update password/i }),
        ).toBeInTheDocument();
    });

    it("sends revoke_tokens only when the box is ticked", async () => {
        const { changePassword } = await import("../lib/auth");
        const mocked = vi.mocked(changePassword);
        mocked.mockClear();
        const user = userEvent.setup();
        renderInRouter(<Account />);
        await user.click(screen.getByRole("tab", { name: /password/i }));
        await user.type(screen.getByLabelText(/current password/i), "old-password");
        await user.type(screen.getByLabelText(/^new password$/i), "new-password-1");
        await user.type(screen.getByLabelText(/confirm new password/i), "new-password-1");
        await user.click(
            screen.getByRole("checkbox", { name: /also revoke my personal access tokens/i }),
        );
        await user.click(screen.getByRole("button", { name: /update password/i }));
        await waitFor(() => {
            expect(mocked).toHaveBeenCalledWith("old-password", "new-password-1", true);
        });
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
        expect(screen.getByText(/no personal access tokens/i)).toBeInTheDocument();
    });

    it("Tokens tab exposes an Issue button that opens a name + scopes form", async () => {
        const user = userEvent.setup();
        listAccountPATs.mockClear();
        listAccountPATs.mockResolvedValueOnce([]);
        listMyPermissions.mockClear();
        listMyPermissions.mockResolvedValueOnce(["hosts:read", "hosts:exec"]);
        renderInRouter(<Account />);
        await user.click(screen.getByRole("tab", { name: /tokens/i }));
        await user.click(screen.getByRole("button", { name: /issue token/i }));

        // Modal is open and asks for a name.
        expect(screen.getByLabelText(/name/i)).toBeInTheDocument();
        // Scope checkboxes are sourced from listMyPermissions, fetched
        // when the dialog opens.
        await waitFor(() => {
            expect(screen.getByLabelText("hosts:read")).toBeInTheDocument();
        });
        expect(screen.getByLabelText("hosts:exec")).toBeInTheDocument();
    });
});
