// What outlives the session asks who is there: an access token, access for
// somebody, and silencing a channel that tells of accounts. One answer counts
// for five minutes in this page, by the receipt that the server gives for it.
// See docs/design/confirm-identity.md.

import { ApiError } from "./apiError";
import { authJSON, justConfirmed, receiptOf } from "./auth";
import type * as api from "./api/schema.gen";
import { type Proof, type Question, withProof } from "./proof";

const PEOPLE = ["new_user", "invitation", "new_password", "rights", "second_factor"];

/** Sends the request with the receipt of this page, if there is one, and once
 *  more after asking the user if the server wants another. About an
 *  administrator no receipt counts: then the server wants the answer in the
 *  request, as proof. what goes into the activity log if the user cannot confirm. */
export function confirmed<T>(what: NonNullable<api.ConfirmBody["for"]>, send: (receipt: Record<string, string>, proof?: Proof) => Promise<T>): Promise<T> {
    let withRequest = false;
    const about = (e: unknown): Question["about"] => {
        withRequest = e instanceof ApiError && !e.body.confirm_at;
        if (withRequest) return undefined;
        return what === "channel" ? "channel" : PEOPLE.includes(what) ? "people" : "token";
    };
    return withProof(async (proof) => {
        if (proof && !withRequest) {
            const { confirmation } = await authJSON<api.ConfirmResponse>("/api/v1/account/confirm", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ ...proof, for: what } satisfies api.ConfirmBody),
            });
            justConfirmed(confirmation);
        }
        const receipt = receiptOf();
        return send(receipt ? { "X-Platypus-Confirmation": receipt } : {}, withRequest ? proof : undefined);
    }, about);
}
