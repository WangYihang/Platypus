import { beforeEach, expect, it, vi } from "vitest";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

import type { Passkey } from "@/lib/api/passkeys";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const api = vi.hoisted(() => ({ addPasskey: vi.fn(), listPasskeys: vi.fn(), newPasskey: vi.fn(), removePasskey: vi.fn(), renamePasskey: vi.fn() }));
const getSecondFactor = vi.hoisted(() => vi.fn());
const createPasskey = vi.hoisted(() => vi.fn());
const here = vi.hoisted(() => ({ why: undefined as string | undefined }));
vi.mock("@/lib/api/passkeys", () => api);
vi.mock("@/lib/api", () => ({ getSecondFactor }));
vi.mock("@/lib/passkeyCeremony", () => ({ createPasskey }));
vi.mock("@/lib/passkeysHere", () => ({ noPasskeysHere: () => here.why }));

import PasskeyCard from "./PasskeyCard";

const passkey = (name: string, over: Partial<Passkey> = {}): Passkey => ({ id: name, name, host: location.hostname, usable: true, created_at: "2026-12-01T00:00:00Z", ...over });

function show(passkeys: Passkey[], unavailable = "") {
    api.listPasskeys.mockResolvedValue({ passkeys, unavailable });
    renderWithQueryClient(
        <MemoryRouter>
            <PasskeyCard />
        </MemoryRouter>,
    );
    return userEvent.setup();
}

beforeEach(() => {
    vi.resetAllMocks();
    here.why = undefined;
    getSecondFactor.mockResolvedValue({ enabled: false, recovery_codes_left: 0, required: true });
});

it("adds one, and asks the server only once when the browser's dialog was canceled", async () => {
    const user = show([]);
    api.newPasskey.mockResolvedValue({ challenge: "x" });
    api.addPasskey.mockResolvedValue(passkey("Phone"));
    createPasskey.mockRejectedValueOnce(new Error("Canceled")).mockResolvedValue({ id: "made" });
    await user.click(await screen.findByRole("button", { name: "Add passkey" }));
    const name = screen.getByLabelText("Name");
    await user.clear(name);
    await user.type(name, "Phone");
    await user.click(screen.getByRole("button", { name: "Continue" }));
    await screen.findByText("Canceled");
    await user.click(screen.getByRole("button", { name: "Continue" }));
    await vi.waitFor(() => expect(api.addPasskey).toHaveBeenCalledWith("Phone", { id: "made" }));
    expect(api.newPasskey).toHaveBeenCalledTimes(1);
});

it.each([
    ["ip_address", undefined, "Passkeys do not work at an IP address"],
    ["", "app", "Passkeys work only in the browser"],
])("says why none can be added: %s %s", async (server, page, text) => {
    here.why = page;
    show([passkey("Mac", { host: "old.example.com", usable: false })], server);
    expect(await screen.findByText(text)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Add passkey" })).toBeNull();
    expect(screen.getByText("Only at old.example.com, which is no longer an address of this server")).toBeInTheDocument();
});

it("says what follows when the last one that works goes, if a second factor is required", async () => {
    const user = show([passkey("Mac"), passkey("Old", { usable: false })]);
    await user.click(await screen.findByRole("button", { name: "Remove Old" }));
    const dialog = await screen.findByRole("alertdialog");
    expect(within(dialog).queryByText(/set up an authenticator app/)).toBeNull();
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await user.click(screen.getByRole("button", { name: "Remove Mac" }));
    expect(await screen.findByText(/At the next sign-in you have to set up an authenticator app/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Remove" }));
    expect(api.removePasskey).toHaveBeenCalledWith("Mac");
});
