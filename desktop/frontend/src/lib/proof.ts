// A change to an administrator or to one's own second factor, and a backup of
// the server, take the password of the account again. The server says when: see
// docs/design/second-factor.md, "Asking for the code again".

import { t } from "@/i18n";

import { ApiError } from "./apiError";

/** What the browser answers for a passkey, as JSON. */
export type Credential = Record<string, unknown>;

/** The fields that say once more who calls: the password, with a code if there
 *  is an app, or a passkey. */
export type Proof = { account_password: string; code?: string } | { passkey: Credential };

// What stands in for the password, in an edition that knows such proofs. It
// goes as a header with the requests of the action it is for.
let other: string | undefined;
export const signInProof = () => other;

export async function withSignInProof<R>(proof: string | undefined, action: () => Promise<R>): Promise<R> {
    other = proof;
    try {
        return await action();
    } finally {
        other = undefined;
    }
}

export const wantsProof = (e: unknown): boolean => e instanceof ApiError && e.code === "confirmation_required";

export interface Question {
    /** The request, to be sent with what the user enters. */
    answer: (proof: Proof) => Promise<void>;
    /** Ends the request, by default because the user did not want to. */
    giveUp: (why?: unknown) => void;
    /** With one, the answer counts for a few minutes (lib/confirmed.ts). */
    about?: "token" | "channel" | "people";
}

let ask: ((q: Question) => void) | undefined;

/** Sets who asks the user: ConfirmIdentity, while it is on the page. */
export function askWith(asker: (q: Question) => void): () => void {
    ask = asker;
    return () => {
        ask = undefined;
    };
}

/** Sends the request, and once more with the password if the server wants it. */
export async function withProof<T>(send: (proof?: Proof) => Promise<T>, about?: (refusal: unknown) => Question["about"]): Promise<T> {
    try {
        return await send();
    } catch (e) {
        const asker = ask;
        if (!wantsProof(e) || !asker) throw e;
        return new Promise<T>((resolve, reject) => {
            asker({
                about: about?.(e),
                answer: async (proof) => resolve(await send(proof)),
                giveUp: (why = new Error(t("common:confirmIdentity.canceled"))) => reject(why instanceof Error ? why : new Error(String(why))),
            });
        });
    }
}
