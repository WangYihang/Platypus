import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const did = vi.hoisted(() => [] as string[]);
const api = vi.hoisted(() => ({ newSecondFactor: vi.fn(), setSecondFactor: vi.fn(), updateSetting: vi.fn() }));
const passkeys = vi.hoisted(() => ({ listPasskeys: vi.fn(), newPasskey: vi.fn(), addPasskey: vi.fn() }));
const works = vi.hoisted(() => ({ here: false }));
const signInWithPasskey = vi.hoisted(() => vi.fn());
const showAdminCreatedToast = vi.hoisted(() => vi.fn());
vi.mock("@/lib/api", () => api);
// A build without a receiver, as every one that is not a release: no question after the step.
vi.mock("@/lib/api/usageStatistics", () => ({ getUsageStatistics: () => Promise.resolve({ available: false, ask: false, sharing: false }), shareUsageStatistics: vi.fn() }));
vi.mock("@/lib/api/passkeys", () => passkeys);
vi.mock("@/lib/passkeysHere", () => ({ passkeysWorkHere: () => works.here, noPasskeysHere: () => (works.here ? undefined : "insecure") }));
vi.mock("@/lib/passkeySignIn", () => ({ signInWithPasskey }));
vi.mock("@/lib/ceremony", () => ({ ceremony: () => Promise.resolve({ createPasskey: () => Promise.resolve({ id: "k" }) }) }));
vi.mock("@/lib/auth", () => ({
    getSession: () => ({ serverId: "s", serverURL: "https://platypus.test", user: { username: "admin" }, typedPassword: "a fig, a kite" }),
    getSessionUser: () => ({ id: "u", username: "admin" }),
    forgetTypedPassword: vi.fn(),
}));

vi.mock("@/lib/bootstrapToast", () => ({ showAdminCreatedToast }));

import ProtectAccount from "./ProtectAccount";
import { PROTECT, protectState } from "./protect";

function open(state: unknown = protectState({ from: { pathname: "/hosts" } })) {
    renderWithQueryClient(
        <MemoryRouter initialEntries={[{ pathname: PROTECT, state }]}>
            <Routes>
                <Route path={PROTECT} element={<ProtectAccount />} />
                <Route path="*" element={<p>the page after it</p>} />
            </Routes>
        </MemoryRouter>,
    );
    return userEvent.setup();
}

const after = () => screen.findByText("the page after it");
const press = async (user: ReturnType<typeof userEvent.setup>, name: string) => user.click(await screen.findByRole("button", { name }));

describe("<ProtectAccount>", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        did.length = 0;
        works.here = false;
        passkeys.listPasskeys.mockResolvedValue({ passkeys: [], unavailable: "" });
        passkeys.newPasskey.mockResolvedValue({});
        passkeys.addPasskey.mockImplementation(async (name: string) => (did.push("passkey"), { name }));
        signInWithPasskey.mockImplementation(async () => void did.push("signed in"));
        api.newSecondFactor.mockResolvedValue({ secret: "ABCD", uri: "otpauth://totp/x", qr: "" });
        api.setSecondFactor.mockImplementation(async () => (did.push("app"), ["code-1", "code-2"]));
        api.updateSetting.mockImplementation(async (key: string, value: string) => void did.push(`${key}=${value}`));
    });

    // Ticked is the default, and "Not now" is a click away from it: the only
    // administrator must not be asked for something they have not got.
    it("requires nothing of anybody after Not now, also with everybody ticked", async () => {
        const user = open();
        expect(await screen.findByRole("checkbox", { name: "Require this of everybody" })).toBeChecked();
        expect(showAdminCreatedToast).not.toHaveBeenCalled(); // it would cover the buttons on a phone
        await press(user, "Not now");
        await after();
        expect(did).toEqual([]);
        expect(showAdminCreatedToast).toHaveBeenCalledOnce();
    });

    it("requires it of everybody only after the app has worked and the codes are saved", async () => {
        const user = open();
        await press(user, "Continue");
        await user.type(await screen.findByLabelText("Enter the 6 digits that the app shows"), "123456");
        await press(user, "Turn on");
        await screen.findByText("code-1");
        expect(did).toEqual(["app"]);
        expect(api.setSecondFactor).toHaveBeenCalledWith(expect.objectContaining({ account_password: "a fig, a kite", code: "123456" }));
        await press(user, "I have saved this");
        await after();
        expect(did).toEqual(["app", "auth.require_second_factor=everybody"]);
    });

    it("requires nothing if the app never worked", async () => {
        api.setSecondFactor.mockRejectedValue(new Error("wrong code"));
        const user = open();
        await press(user, "Continue");
        await user.type(await screen.findByLabelText("Enter the 6 digits that the app shows"), "123456");
        await press(user, "Turn on");
        await screen.findByText("Wrong code");
        await press(user, "Back");
        await press(user, "Not now");
        await after();
        expect(did).toEqual([]);
    });

    it("has the new passkey sign in before everybody needs one", async () => {
        works.here = true;
        const user = open();
        expect(await screen.findByRole("radio", { name: /^Passkey/ })).toBeChecked();
        await press(user, "Continue");
        await user.type(await screen.findByRole("textbox"), "Laptop");
        await user.click(screen.getAllByRole("button", { name: "Continue" }).at(-1)!);
        await screen.findByRole("heading", { name: "Try the passkey" });
        expect(did).toEqual(["passkey"]);
        expect(passkeys.newPasskey).toHaveBeenCalledWith("a fig, a kite");
        await press(user, "Sign in with a passkey");
        await after();
        expect(did).toEqual(["passkey", "signed in", "auth.require_second_factor=everybody"]);
    });

    it("requires nothing if the passkey did not sign in", async () => {
        works.here = true;
        signInWithPasskey.mockRejectedValue(new Error("no such passkey"));
        const user = open();
        await press(user, "Continue");
        await user.type(await screen.findByRole("textbox"), "Laptop");
        await user.click(screen.getAllByRole("button", { name: "Continue" }).at(-1)!);
        await press(user, "Sign in with a passkey");
        await screen.findByText("No such passkey");
        await press(user, "Not now");
        await after();
        expect(did).toEqual(["passkey"]);
    });

    it("keeps it to the own account without the tick", async () => {
        works.here = true;
        const user = open();
        await user.click(await screen.findByRole("checkbox"));
        await press(user, "Continue");
        await user.type(await screen.findByRole("textbox"), "Laptop");
        await user.click(screen.getAllByRole("button", { name: "Continue" }).at(-1)!);
        await after();
        expect(did).toEqual(["passkey"]);
    });

    it("offers only the app where the server has no passkeys", async () => {
        works.here = true;
        passkeys.listPasskeys.mockResolvedValue({ passkeys: [], unavailable: "ip" });
        open();
        expect(await screen.findByText(/^At sign-in you then also type/)).toBeInTheDocument();
        expect(screen.queryByRole("radio")).toBeNull();
    });

    it("is not a page to go to", async () => {
        open(null);
        await waitFor(after);
    });
});
