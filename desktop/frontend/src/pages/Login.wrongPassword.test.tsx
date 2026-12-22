import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";

const toastError = vi.hoisted(() => vi.fn());
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: toastError } }));

import Login from "./Login";

// login() itself is real here; only the network is stubbed.
function answer(status: number, error: string) {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ error }), { status })));
}

async function submit() {
    render(
        <MemoryRouter>
            <Login onLoggedIn={vi.fn()} initialURL="https://platypus.test" />
        </MemoryRouter>,
    );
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

    it("still reports other failures as they are", async () => {
        answer(429, "too many login attempts");
        await submit();
        await vi.waitFor(() => expect(toastError).toHaveBeenCalledWith(expect.stringMatching(/too many requests/i)));
        expect(screen.queryByText("Wrong username or password")).toBeNull();
    });
});
