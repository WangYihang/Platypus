import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, RouterProvider, Routes, createMemoryRouter } from "react-router-dom";
import { beforeAll, expect, it, vi } from "vitest";

const api = vi.hoisted(() => ({ setSecondFactor: vi.fn() }));
vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    getSecondFactor: vi.fn().mockResolvedValue({ enabled: false, recovery_codes_left: 0, required: false }),
    newSecondFactor: vi.fn().mockResolvedValue({ secret: "JBSWY3DPEHPK3PXP", uri: "otpauth://totp/x?secret=JBSWY3DPEHPK3PXP" }),
    setSecondFactor: api.setSecondFactor,
}));

import ConfirmIdentity from "@/components/ConfirmIdentity";
import { startLanguage } from "@/i18n";
import { ApiError } from "@/lib/apiError";
import { signInProof, withProof } from "@/lib/proof";
import Account from "@/pages/Account";
import LoginStep from "@/pages/onboarding/LoginStep";
import { routeTree } from "@/routes";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

beforeAll(startLanguage);

const refused = () => new ApiError(403, '{"error":"x","code":"confirmation_required"}');

it("has a page without a sign-in", async () => {
    renderWithQueryClient(<RouterProvider router={createMemoryRouter(routeTree, { initialEntries: ["/sample-return"] })} />);
    expect(await screen.findByRole("heading", { name: "The sample page" }, { timeout: 4000 })).toBeInTheDocument();
});

it("adds to the form of the first steps, until a code is asked for", () => {
    const step = (needed: boolean) => (
        <MemoryRouter>
            <LoginStep url="https://hub.example.com" username="" password="" busy={false} wrongLogin={false} code={{ needed, ready: true } as never}
                onUsername={vi.fn()} onPassword={vi.fn()} onBack={vi.fn()} onSubmit={vi.fn()} />
        </MemoryRouter>
    );
    const { rerender } = renderWithQueryClient(step(false));
    expect(screen.getByRole("link", { name: "The sample says" })).toHaveAttribute("href", expect.stringContaining("https://hub.example.com/sample"));
    rerender(step(true));
    expect(screen.queryByRole("link", { name: "The sample says" })).toBeNull();
});

it("proves who somebody is in place of the password, and again after a no", async () => {
    const user = userEvent.setup();
    renderWithQueryClient(<ConfirmIdentity />);
    const seen: (string | undefined)[] = [];
    const send = vi.fn(async (proof?: object) => {
        seen.push(signInProof());
        await Promise.resolve();
        if (!proof || seen.length < 3) throw refused();
        return "done";
    });
    const result = withProof(send);
    for (const _ of [1, 2]) {
        await user.click(await screen.findByRole("button", { name: "Prove it" }));
        expect(screen.queryByLabelText("Password of your account")).toBeNull();
        await user.click(screen.getByRole("button", { name: "Confirm" }));
    }
    expect(await result).toBe("done");
    expect(seen).toEqual([undefined, "sample", "sample"]);
    expect(signInProof()).toBeUndefined();
});

it("adds to the account, and proves it for a second factor too", async () => {
    const user = userEvent.setup();
    let sent: string | undefined;
    api.setSecondFactor.mockImplementation(async () => {
        sent = signInProof();
        await Promise.resolve();
        throw refused();
    });
    renderWithQueryClient(
        <MemoryRouter initialEntries={["/account/sign-in"]}>
            <Routes><Route path="/account/:tab" element={<Account />} /></Routes>
        </MemoryRouter>,
    );
    expect(screen.getByRole("region", { name: "Sample account" })).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Sample password" })).getByRole("button")).toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: "Set up" }));
    await user.click(await screen.findByRole("button", { name: "Prove it" }));
    await user.type(screen.getByLabelText("Enter the 6 digits that the app shows"), "492039");
    await user.click(screen.getByRole("button", { name: "Turn on" }));
    // Refused: the proof is gone, and it can be made again.
    expect(await screen.findByRole("button", { name: "Prove it" })).toBeInTheDocument();
    expect(sent).toBe("sample");
});
