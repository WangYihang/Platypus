import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";

import { ApiError } from "@/lib/apiError";
import { type Proof, withProof } from "@/lib/proof";
import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";

const passkey = vi.hoisted(() => ({ here: false, sign: vi.fn() }));
vi.mock("@/lib/passkeysHere", () => ({ passkeysWorkHere: () => passkey.here }));
vi.mock("@/lib/passkeyCeremony", () => ({ signWithPasskey: passkey.sign }));
vi.mock("@/lib/api/passkeys", () => ({
    listPasskeys: () => Promise.resolve({ passkeys: [{ id: "1", name: "Mac", host: location.hostname, usable: true, created_at: "" }], unavailable: "" }),
    passkeyProof: () => Promise.resolve({ challenge: "x" }),
}));

import ConfirmIdentity from "./ConfirmIdentity";

const refused = (reason?: string) => new ApiError(403, JSON.stringify({ error: "x", code: "confirmation_required", reason }));

/** The server: it wants "mine", and the code 111111 after 000000 was used. */
const server = () =>
    vi.fn(async (proof?: Proof) => {
        await Promise.resolve();
        if (proof && "passkey" in proof) return "done";
        if (proof?.account_password !== "mine") throw refused();
        if (!proof.code) throw refused("missing");
        if (proof.code !== "111111") throw refused("used");
        return "done";
    });

function start(send: ReturnType<typeof server>) {
    render(<ConfirmIdentity />);
    const user = userEvent.setup();
    const result = withProof(send);
    result.catch(() => {});
    return { user, result };
}

const confirm = () => screen.getByRole("button", { name: "Confirm" });

it("asks for the password, and for a code once the server wants one", async () => {
    const send = server();
    const { user, result } = start(send);
    const password = await screen.findByLabelText("Password of your account");
    expect(screen.queryByTestId("second-factor-code")).toBeNull();
    await user.type(password, "other");
    await user.click(confirm());
    await screen.findByText("That is not the password of your account.");
    await user.clear(password);
    await user.type(password, "mine");
    await user.click(confirm());
    await user.type(await screen.findByTestId("second-factor-code"), "000000");
    await user.click(confirm());
    await screen.findByText(/was used already/);
    await user.type(screen.getByTestId("second-factor-code"), "111111");
    await user.click(confirm());
    expect(await result).toBe("done");
    expect(send).toHaveBeenLastCalledWith({ account_password: "mine", code: "111111" });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});

it("gives another error, and the end by the user, to who asked", async () => {
    const full = new ApiError(507, '{"error":"x","code":"no_space"}');
    const { user, result } = start(vi.fn(async (proof) => Promise.reject(proof ? full : refused())));
    await user.type(await screen.findByLabelText("Password of your account"), "mine");
    await user.click(confirm());
    await expect(result).rejects.toBe(full);

    const again = withProof(server());
    again.catch(() => {});
    await user.click(await screen.findByRole("button", { name: "Cancel" }));
    await expect(again).rejects.toThrow("Canceled: you did not confirm that it is you.");
    expect(screen.queryByRole("dialog")).toBeNull();
});

it("asks nothing when the server does not", async () => {
    render(<ConfirmIdentity />);
    expect(await withProof(() => Promise.resolve(1))).toBe(1);
    await expect(withProof(() => Promise.reject(new Error("x")))).rejects.toThrow("x");
    expect(screen.queryByRole("dialog")).toBeNull();
});

it("asks for a passkey first where there is one, also after a canceled try", async () => {
    passkey.here = true;
    passkey.sign.mockRejectedValueOnce(new Error("Canceled")).mockResolvedValue({ id: "signed" });
    const send = server();
    const { user, result } = start(send);
    const button = await screen.findByRole("button", { name: "Use a passkey" });
    expect(screen.queryByLabelText("Password of your account")).toBeNull();
    await user.click(button);
    await screen.findByText("Canceled");
    await user.click(button);
    expect(await result).toBe("done");
    expect(send).toHaveBeenLastCalledWith({ passkey: { id: "signed" } });
});

it("goes from the passkey to the password, and back", async () => {
    passkey.here = true;
    const { user, result } = start(server());
    await user.click(await screen.findByRole("button", { name: "Use the password instead" }));
    await user.type(screen.getByLabelText("Password of your account"), "mine");
    expect(confirm()).toBeEnabled();
    await user.click(screen.getByRole("button", { name: "Use a passkey instead" }));
    expect(screen.queryByRole("button", { name: "Confirm" })).toBeNull();
    await user.click(screen.getByRole("button", { name: "Use a passkey" }));
    expect(await result).toBe("done");
});

it.each([
    ["token", /to create an access token.*does not ask again for 5 minutes/i],
    ["people", /to give somebody access.*does not ask again for 5 minutes/i],
] as const)("says for a %s how long the answer counts", async (about, text) => {
    passkey.here = false;
    render(<ConfirmIdentity />);
    withProof(server(), () => about).catch(() => {});
    expect(await screen.findByText(text)).toBeInTheDocument();
});
