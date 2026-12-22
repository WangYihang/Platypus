import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";

import { getSession, login } from "@/lib/auth";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const toastError = vi.hoisted(() => vi.fn());
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: toastError } }));

import Account from "./Account";

const answer = (status: number, body: unknown) =>
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify(body), { status })));

// changePassword() is real here; only the network is stubbed.
describe("<Account> wrong current password (#531)", () => {
    beforeEach(async () => {
        localStorage.clear();
        toastError.mockReset();
        answer(200, {
            session_token: "tok",
            token_id: "t1",
            expires_at: "2099-01-01T00:00:00Z",
            idle_expires_at: "2099-01-01T00:00:00Z",
            user: { id: "u1", username: "ada", role: "admin" },
        });
        await login("https://platypus.test", "ada", "pw");
    });
    afterEach(() => vi.unstubAllGlobals());

    it("says so under the field and keeps the session", async () => {
        answer(403, { error: "current password is incorrect" });
        const user = userEvent.setup();
        renderWithQueryClient(
            <MemoryRouter initialEntries={["/account"]}>
                <Routes>
                    <Route path="/account/:tab?" element={<Account />} />
                </Routes>
            </MemoryRouter>,
        );
        await user.click(screen.getByRole("tab", { name: "Password" }));
        await user.type(screen.getByLabelText("Current password"), "nope");
        await user.type(screen.getByLabelText("New password"), "new-password-1");
        await user.type(screen.getByLabelText("Confirm new password"), "new-password-1");
        await user.click(screen.getByRole("button", { name: "Update password" }));

        expect(await screen.findByText("Current password is wrong")).toBeInTheDocument();
        expect(screen.getByLabelText("Current password")).toHaveAttribute("aria-invalid", "true");
        expect(toastError).not.toHaveBeenCalled();
        expect(getSession()?.sessionToken).toBe("tok");
    });
});
