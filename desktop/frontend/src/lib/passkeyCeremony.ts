// What the browser does with a passkey. Loaded with the first click. Browsers
// from before 2025 cannot convert from and to JSON themselves.

import { t } from "@/i18n";

import type { Credential } from "./proof";

function bytes(text: string): Uint8Array<ArrayBuffer> {
    return Uint8Array.from(atob(text.replaceAll("-", "+").replaceAll("_", "/")), (c) => c.charCodeAt(0));
}

const text = (buffer: ArrayBuffer) =>
    btoa(String.fromCharCode(...new Uint8Array(buffer))).replaceAll("+", "-").replaceAll("/", "_").replaceAll("=", "");

const known = (list: PublicKeyCredentialDescriptorJSON[] = []) =>
    list.map(({ id, transports }) => ({ type: "public-key" as const, id: bytes(id), transports: transports as AuthenticatorTransport[] | undefined }));

/** Makes a passkey. */
export async function createPasskey(o: PublicKeyCredentialCreationOptionsJSON): Promise<Credential> {
    const publicKey = {
        ...o,
        challenge: bytes(o.challenge),
        user: { ...o.user, id: bytes(o.user.id) },
        excludeCredentials: known(o.excludeCredentials),
    } as PublicKeyCredentialCreationOptions;
    const { credential, response } = await ask<AuthenticatorAttestationResponse>(() => navigator.credentials.create({ publicKey }));
    return {
        ...credential,
        response: {
            clientDataJSON: text(response.clientDataJSON),
            attestationObject: text(response.attestationObject),
            transports: response.getTransports?.() ?? [],
        },
    };
}

/** Signs with one. */
export async function signWithPasskey(o: PublicKeyCredentialRequestOptionsJSON): Promise<Credential> {
    const publicKey = { ...o, challenge: bytes(o.challenge), allowCredentials: known(o.allowCredentials) } as PublicKeyCredentialRequestOptions;
    const { credential, response } = await ask<AuthenticatorAssertionResponse>(() => navigator.credentials.get({ publicKey }));
    return {
        ...credential,
        response: {
            clientDataJSON: text(response.clientDataJSON),
            authenticatorData: text(response.authenticatorData),
            signature: text(response.signature),
            userHandle: response.userHandle ? text(response.userHandle) : undefined,
        },
    };
}

async function ask<R extends AuthenticatorResponse>(run: () => Promise<globalThis.Credential | null>): Promise<{ credential: Credential; response: R }> {
    let answer: PublicKeyCredential | null;
    try {
        answer = (await run()) as PublicKeyCredential | null;
    } catch (e) {
        throw new Error(refusal(e), { cause: e });
    }
    if (!answer) throw new Error(t("account:passkeys.error.canceled"));
    const { id, type, rawId, authenticatorAttachment } = answer;
    return {
        credential: { id, type, rawId: text(rawId), authenticatorAttachment: authenticatorAttachment ?? undefined, clientExtensionResults: {} },
        response: answer.response as R,
    };
}

/** The browser says little, so that a page learns nothing about the device. */
function refusal(e: unknown): string {
    const { name, message } = e as DOMException;
    if (/certificate/i.test(message)) return t("account:passkeys.error.certificate");
    switch (name) {
        case "NotAllowedError":
        case "AbortError":
            return t("account:passkeys.error.canceled");
        case "InvalidStateError":
            return t("account:passkeys.error.exists");
        case "ConstraintError":
        case "NotSupportedError":
            return t("account:passkeys.error.unsupported");
        default:
            return message;
    }
}
