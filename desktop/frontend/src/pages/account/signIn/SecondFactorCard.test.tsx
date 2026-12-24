import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

import { ApiError } from "@/lib/apiError";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const api = vi.hoisted(() => ({
    getSecondFactor: vi.fn(),
    newRecoveryCodes: vi.fn(),
    newSecondFactor: vi.fn(),
    setSecondFactor: vi.fn(),
    turnOffSecondFactor: vi.fn(),
}));
vi.mock("@/lib/api", () => api);

import SecondFactorCard from "./SecondFactorCard";

const CODES = ["k7qm-2xwd-pfra-t4hc", "m3fd-bwtz-c6ne-r2kp"];
const refused = (status: number, reason: string) =>
    new ApiError(status, JSON.stringify({ error: "wrong code", code: "x", reason, methods: [], server_time: "2026-12-24T14:03:20Z" }));

function show() {
    renderWithQueryClient(
        <MemoryRouter>
            <SecondFactorCard />
        </MemoryRouter>,
    );
    return userEvent.setup();
}

describe("<SecondFactorCard>", () => {
    beforeEach(() => {
        vi.resetAllMocks();
        api.getSecondFactor.mockResolvedValue({ enabled: false, recovery_codes_left: 0, required: false });
        api.newSecondFactor.mockResolvedValue({ secret: "JBSWY3DPEHPK3PXP", uri: "otpauth://totp/x?secret=JBSWY3DPEHPK3PXP" });
        api.setSecondFactor.mockResolvedValue(CODES);
    });

    async function fillSetup(user: ReturnType<typeof userEvent.setup>) {
        await user.click(await screen.findByRole("button", { name: "Set up" }));
        await user.type(await screen.findByLabelText("Enter your current password"), "secret-1");
        await user.type(screen.getByLabelText("Enter the 6 digits that the app shows"), "492039");
        await user.click(screen.getByRole("button", { name: "Turn on" }));
    }

    it("sets one up and shows the recovery codes until they are saved", async () => {
        const user = show();
        await fillSetup(user);
        expect(api.setSecondFactor).toHaveBeenCalledWith({ secret: "JBSWY3DPEHPK3PXP", code: "492039", account_password: "secret-1" });
        expect(await screen.findByText(CODES[0]!)).toBeInTheDocument();
        await user.keyboard("{Escape}");
        expect(screen.getByText(CODES[0]!)).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "I have saved this" }));
        expect(screen.queryByText(CODES[0]!)).toBeNull();
    });

    it("shows the key in groups of four, and a link for the phone it is on", async () => {
        const user = show();
        await user.click(await screen.findByRole("button", { name: "Set up" }));
        expect(await screen.findByText("JBSW Y3DP EHPK 3PXP")).toBeInTheDocument();
        // Scanners need dark on light, whatever the theme.
        expect(screen.getByRole("img", { name: "QR code for the authenticator app" }).querySelector("rect")).toHaveClass("fill-qr-light");
        expect(screen.getByRole("link", { name: "Open in an app on this phone" })).toHaveAttribute(
            "href",
            "otpauth://totp/x?secret=JBSWY3DPEHPK3PXP",
        );
    });

    it.each([
        ["Enter your current password", new ApiError(403, `{"error":"current password is incorrect","code":"confirmation_required"}`), "Current password is wrong"],
        ["Enter the 6 digits that the app shows", refused(400, "new_code_wrong"), /Is it from the entry you just added/],
    ])("reports an error at the field %s and keeps the key", async (label, error, text) => {
        api.setSecondFactor.mockRejectedValue(error);
        const user = show();
        await fillSetup(user);
        expect(await screen.findByText(text)).toBeInTheDocument();
        expect(screen.getByLabelText(label)).toHaveAttribute("aria-invalid", "true");
        expect(api.newSecondFactor).toHaveBeenCalledTimes(1);
    });

    it("asks for the password and a code of the old phone to change it", async () => {
        api.getSecondFactor.mockResolvedValue({ enabled: true, created_at: "2026-12-24T00:00:00Z", recovery_codes_left: 9, required: true });
        const user = show();
        expect(await screen.findByText(/^9 are left/)).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "Turn off" })).toBeDisabled();
        await user.click(screen.getByRole("button", { name: "Change phone" }));
        await user.type(await screen.findByLabelText("Enter your current password"), "secret-1");
        await user.type(screen.getByLabelText("Enter a code of the old phone"), "111111");
        await user.type(screen.getByLabelText("Enter the 6 digits that the app shows"), "222222");
        await user.click(screen.getByRole("button", { name: "Change phone" }));
        expect(api.setSecondFactor).toHaveBeenCalledWith({ secret: "JBSWY3DPEHPK3PXP", code: "222222", account_password: "secret-1", current_code: "111111" });
    });

    it.each([
        ["Turn off", api.turnOffSecondFactor, undefined],
        ["Make new codes", api.newRecoveryCodes, CODES],
    ])("%s: asks first, and does it without a code of its own", async (name, call, answer) => {
        api.getSecondFactor.mockResolvedValue({ enabled: true, created_at: "2026-12-24T00:00:00Z", recovery_codes_left: 9, required: false });
        call.mockResolvedValue(answer);
        const user = show();
        await user.click(await screen.findByRole("button", { name }));
        expect(call).not.toHaveBeenCalled();
        await user.click(within(screen.getByRole("alertdialog")).getByRole("button", { name }));
        await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
        expect(call).toHaveBeenCalledWith();
    });
});
