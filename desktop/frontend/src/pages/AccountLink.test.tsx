import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";

import { ApiError } from "@/lib/apiError";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const api = vi.hoisted(() => ({ lookAtLink: vi.fn(), redeemLink: vi.fn() }));
const login = vi.hoisted(() => vi.fn());
vi.mock("@/lib/api", () => api);
vi.mock("@/lib/auth", () => ({ login }));

import AccountLink from "./AccountLink";

const Address = () => <output>{useLocation().pathname + useLocation().hash}</output>;

function open(at: string) {
    renderWithQueryClient(
        <MemoryRouter initialEntries={[at]}>
            <Address />
            <Routes>
                <Route path="/link" element={<AccountLink />} />
                <Route path="*" element={null} />
            </Routes>
        </MemoryRouter>,
    );
    return userEvent.setup();
}

const invitation = { kind: "invitation", made_by: "root", role: "viewer", projects: [{ id: "p1", name: "web", role: "operator" }], expires_at: "2030-01-02T03:04:00Z" };
const refusal = (status: number, body: object) => new ApiError(status, JSON.stringify(body));

describe("<AccountLink>", () => {
    beforeEach(() => vi.resetAllMocks());

    it("creates the account and signs in, with the secret out of the address", async () => {
        api.lookAtLink.mockResolvedValue(invitation);
        api.redeemLink.mockRejectedValueOnce(refusal(409, { error: "taken" })).mockResolvedValue("ann2");
        const user = open("/link#pli_a.b");
        await user.type(await screen.findByLabelText("Username"), "ann");
        expect(screen.getByText("/link")).toBeInTheDocument();
        await user.type(screen.getByLabelText("Password"), "chosen by ann");
        const differ = "The two passwords are not the same";
        const again = screen.getByLabelText("The password again");
        await user.type(again, "chosen by an");
        expect(screen.queryByText(differ)).not.toBeInTheDocument();
        await user.tab();
        expect(screen.getByText(differ)).toBeInTheDocument();
        await user.type(again, "m");
        expect(screen.queryByText(differ)).not.toBeInTheDocument();
        await user.keyboard("{Enter}");
        expect(screen.getByText(differ)).toBeInTheDocument();
        expect(api.redeemLink).not.toHaveBeenCalled();
        await user.type(again, "{Backspace}n");
        const create = screen.getByRole("button", { name: "Create account and log in" });
        await user.click(create);
        expect(await screen.findByText("This name is taken. Choose another one.")).toBeInTheDocument();
        await user.type(screen.getByLabelText("Username"), "2");
        await user.click(create);
        await waitFor(() => expect(screen.getByText("/projects")).toBeInTheDocument());
        expect(api.redeemLink).toHaveBeenLastCalledWith(invitation, "pli_a.b", "ann2", "chosen by ann");
        expect(login).toHaveBeenCalledWith(expect.any(String), "ann2", "chosen by ann", undefined);
    });

    it("asks for the code after a new password, without using the link again", async () => {
        api.lookAtLink.mockResolvedValue({ kind: "password", username: "li", made_by: "root", projects: [], expires_at: "2030-01-02T03:04:00Z" });
        api.redeemLink.mockResolvedValue("li");
        login.mockRejectedValueOnce(refusal(401, { error: "code", code: "second_factor_required", reason: "missing" })).mockResolvedValue({});
        const user = open("/link#pli_c.d");
        await user.type(await screen.findByLabelText("New password"), "chosen by li");
        await user.type(screen.getByLabelText("The password again"), "chosen by li");
        await user.click(screen.getByRole("button", { name: "Save and log in" }));
        await user.type(await screen.findByRole("textbox"), "123456");
        await user.click(screen.getByRole("button", { name: "Log in" }));
        await waitFor(() => expect(login).toHaveBeenLastCalledWith(expect.any(String), "li", "chosen by li", "123456"));
        expect(api.redeemLink).toHaveBeenCalledTimes(1);
    });

    it("says that a link does not work", async () => {
        api.lookAtLink.mockRejectedValue(refusal(404, { error: "no" }));
        open("/link#pli_x.y");
        expect(await screen.findByRole("heading", { name: "This link does not work" })).toBeInTheDocument();
    });
});
