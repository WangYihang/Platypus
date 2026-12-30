import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

const toastError = vi.hoisted(() => vi.fn());
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: toastError } }));

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import Login from "./Login";

// login() itself is real here; only the network is stubbed.
function answer(status: number, error: string) {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ error }), { status })));
}

function renderLogin() {
    renderWithQueryClient(
        <MemoryRouter>
            <Login onLoggedIn={vi.fn()} initialURL="https://platypus.test" />
        </MemoryRouter>,
    );
}

async function submit() {
    renderLogin();
    fireEvent.change(screen.getByLabelText("Username"), { target: { value: "admin" } });
    fireEvent.change(screen.getByLabelText("Password"), { target: { value: "nope" } });
    fireEvent.click(screen.getByRole("button", { name: "Log in" }));
}

describe("<Login> refused", () => {
    beforeEach(() => {
        localStorage.clear();
        toastError.mockReset();
    });
    afterEach(() => vi.unstubAllGlobals());

    it("says inline that the username or password is wrong (#526)", async () => {
        answer(401, "invalid credentials");
        await submit();
        expect(await screen.findByText("Wrong username or password")).toBeInTheDocument();
        expect(screen.getByLabelText("Password")).toHaveAttribute("aria-invalid", "true");
        expect(toastError).not.toHaveBeenCalled();
    });

    it("says inline that the server secret is wrong (#531)", async () => {
        answer(401, "invalid secret");
        const user = userEvent.setup();
        renderLogin();
        await user.click(screen.getByRole("tab", { name: "Bootstrap admin" }));
        await user.type(screen.getByLabelText("Server secret"), "nope");
        await user.type(screen.getByLabelText("Admin password"), "a fig, a kite");
        await user.click(screen.getByRole("button", { name: /create admin/i }));
        expect(await screen.findByText("Wrong server secret")).toBeInTheDocument();
        expect(screen.getByLabelText("Server secret")).toHaveAttribute("aria-invalid", "true");
        expect(toastError).not.toHaveBeenCalled();
    });

    it("asks the server how long the password of the first admin must be, and shows its refusal at the field", async () => {
        const send = vi.fn(async (url: string) =>
            url.includes("/auth/info")
                ? new Response(JSON.stringify({ product: "platypus", min_password_length: 14 }))
                : new Response(JSON.stringify({ error: "this password is one of the most used ones, which are tried first: choose another one", code: "invalid_argument" }), { status: 400 }),
        );
        vi.stubGlobal("fetch", send);
        const user = userEvent.setup();
        renderLogin();
        expect(send).not.toHaveBeenCalled();
        await user.click(screen.getByRole("tab", { name: "Bootstrap admin" }));
        expect(await screen.findByText(/^At least 14 characters\. /)).toBeInTheDocument();
        await user.type(screen.getByLabelText("Server secret"), "s");
        await user.type(screen.getByLabelText("Admin password"), "correct horse");
        await user.click(screen.getByRole("button", { name: /create admin/i }));
        expect(await screen.findByText("At least 14 characters")).toBeInTheDocument();
        await user.type(screen.getByLabelText("Admin password"), "s");
        await user.click(screen.getByRole("button", { name: /create admin/i }));
        expect(await screen.findByText(/most used ones/)).toBeInTheDocument();
        expect(screen.getByLabelText("Admin password")).toHaveAttribute("aria-invalid", "true");
        expect(toastError).not.toHaveBeenCalled();
    });

    it("asks for the code after the password, and sends all three", async () => {
        const refuse = (reason: string) =>
            vi.stubGlobal("fetch", vi.fn(async () => new Response(
                JSON.stringify({ error: "x", code: "second_factor_required", reason, methods: ["totp"], server_time: "2026-12-24T14:03:20Z" }),
                { status: 401 },
            )));
        refuse("missing");
        await submit();
        const user = userEvent.setup();
        const code = await screen.findByLabelText("Code");
        expect(screen.queryByLabelText("Password")).toBeNull();
        expect(screen.queryByRole("alert")).toBeNull();
        refuse("wrong");
        await user.type(code, "492 039{Enter}");
        expect(await screen.findByText(/^Wrong code/)).toBeInTheDocument();
        expect(code).toHaveValue("");
        const [, init] = vi.mocked(fetch).mock.calls[0]!;
        expect(JSON.parse(init!.body as string)).toEqual({ username: "admin", password: "nope", code: "492 039" });
        await user.click(screen.getByRole("button", { name: "Back" }));
        expect(screen.getByLabelText("Username")).toHaveValue("admin");
    });

    it("still reports other failures as they are", async () => {
        answer(429, "too many login attempts");
        await submit();
        await vi.waitFor(() => expect(toastError).toHaveBeenCalledWith(expect.stringMatching(/too many requests/i)));
        expect(screen.queryByText("Wrong username or password")).toBeNull();
    });
});
