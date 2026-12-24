import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";

import { authFetch, login } from "@/lib/auth";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import RequireAuth from "./RequireAuth";

const SESSION = {
    session_token: "tok",
    token_id: "t1",
    expires_at: "2099-01-01T00:00:00Z",
    idle_expires_at: "2099-01-01T00:00:00Z",
    user: { id: "u1", username: "ada", role: "viewer" },
};
const CODES = ["k7qm-2xwd-pfra-t4hc"];

// The answers by the end of the path; everything here but the network is real.
let answers: Record<string, [number, unknown]>;
const sent: Record<string, unknown> = {};

const open = () =>
    renderWithQueryClient(
        <MemoryRouter initialEntries={["/wanted"]}>
            <Routes>
                <Route element={<RequireAuth />}>
                    <Route path="/wanted" element={<p>The page they wanted</p>} />
                </Route>
            </Routes>
        </MemoryRouter>,
    );

describe("a server that requires a second factor", () => {
    beforeEach(() => {
        localStorage.clear();
        answers = {
            "/auth/login": [200, { ...SESSION, must_set_up_second_factor: true }],
            "/second-factor/new": [200, { secret: "JBSWY3DPEHPK3PXP", uri: "otpauth://totp/x" }],
            "/second-factor": [200, { recovery_codes: CODES }],
            "/hosts": [403, { error: "set one up", code: "second_factor_setup_required" }],
        };
        vi.stubGlobal(
            "fetch",
            vi.fn((url: string, init?: RequestInit) => {
                const path = Object.keys(answers).find((p) => url.endsWith(p))!;
                sent[path] = init?.body && JSON.parse(init.body as string);
                const [status, body] = answers[path]!;
                return Promise.resolve(new Response(JSON.stringify(body), { status }));
            }),
        );
    });
    afterEach(() => vi.unstubAllGlobals());

    it("shows only the setup, does not ask for the password again, and then the page", async () => {
        await login("https://platypus.test", "ada", "pw-just-typed");
        const user = userEvent.setup();
        open();
        expect(await screen.findByRole("heading", { name: "Set up a second factor first" })).toBeInTheDocument();
        expect(screen.queryByText("The page they wanted")).toBeNull();
        expect(await screen.findByText("Password confirmed")).toBeInTheDocument();
        await user.type(screen.getByLabelText("Enter the 6 digits that the app shows"), "492039");
        await user.click(screen.getByRole("button", { name: "Turn on" }));
        expect(sent["/second-factor"]).toEqual({ secret: "JBSWY3DPEHPK3PXP", code: "492039", account_password: "pw-just-typed" });
        expect(await screen.findByText(CODES[0]!)).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "I have saved this" }));
        expect(await screen.findByText("The page they wanted")).toBeInTheDocument();
        expect(localStorage.getItem("platypus.sessions")).not.toContain("pw-just-typed");
    });

    it("leads somebody who is signed in to the setup at the next refusal", async () => {
        answers["/auth/login"] = [200, SESSION];
        await login("https://platypus.test", "ada", "pw");
        open();
        expect(await screen.findByText("The page they wanted")).toBeInTheDocument();
        await act(() => authFetch("/hosts").catch(() => undefined));
        expect(await screen.findByRole("heading", { name: "Set up a second factor first" })).toBeInTheDocument();
        // Their password was typed long ago.
        expect(await screen.findByLabelText("Enter your current password")).toBeInTheDocument();
    });
});
