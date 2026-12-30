import { authFetch, authJSON } from "../auth";
import { confirmed } from "../confirmed";
import { type Credential, withProof } from "../proof";
import type * as api from "./schema.gen";

// The passkeys of an account. Not in the index, which the first load has. See docs/design/passkeys.md.

export type OwnPasskeys = api.OwnPasskeys;
export type Passkey = api.PasskeyView;

const PATH = "/api/v1/account/passkeys";

const json = (method: string, body: unknown, headers?: Record<string, string>): RequestInit => ({
    method,
    headers: { "Content-Type": "application/json", ...headers },
    body: JSON.stringify(body),
});

/** With why none can be added here, if so. */
export const listPasskeys = () => authJSON<OwnPasskeys>(`${PATH}?address=${encodeURIComponent(location.host)}`);

/** What the browser needs to make one. A password that was typed just now is not asked for again. */
export const newPasskey = (typedPassword?: string) =>
    withProof((proof) =>
        authJSON<PublicKeyCredentialCreationOptionsJSON>(`${PATH}/new`, json("POST", { address: location.host, account_password: typedPassword, ...proof })),
    );

export const addPasskey = (name: string, credential: Credential) =>
    authJSON<Passkey>(PATH, json("POST", { name, credential } satisfies api.AddPasskeyRequest));

/** What the browser needs to confirm with one that it is the user. */
export const passkeyProof = () =>
    authJSON<PublicKeyCredentialRequestOptionsJSON>(`${PATH}/confirm`, json("POST", { address: location.host }));

export async function renamePasskey(id: string, name: string): Promise<void> {
    await authFetch(`${PATH}/${id}`, json("PATCH", { name }));
}

export async function removePasskey(id: string): Promise<void> {
    await withProof((proof) => authFetch(`${PATH}/${id}/remove`, json("POST", proof ?? {})));
}

/** All those of a user who lost a device. */
export async function removePasskeysOf(userID: string): Promise<void> {
    await confirmed("second_factor", (receipt, proof) => authFetch(`/api/v1/users/${userID}/passkeys/remove`, json("POST", proof ?? {}, receipt)));
}
