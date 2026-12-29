// Making an access token, or giving one more rights, asks who is there: a token
// outlives the session. So does silencing a channel that tells of accounts. One answer counts for five minutes in this page, by the
// receipt that the server gives for it. See docs/design/confirm-identity.md.

import { authJSON, justConfirmed, receiptOf } from "./auth";
import type * as api from "./api/schema.gen";
import { withProof } from "./proof";

/** Sends the request with the receipt of this page, if there is one, and once
 *  more after asking the user if the server wants another. what goes into the
 *  activity log if the user cannot confirm. */
export function confirmed<T>(what: api.ConfirmBody["for"], send: (receipt: Record<string, string>) => Promise<T>): Promise<T> {
    return withProof(async (proof) => {
        if (proof) {
            const { confirmation } = await authJSON<api.ConfirmResponse>("/api/v1/account/confirm", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ ...proof, for: what } satisfies api.ConfirmBody),
            });
            justConfirmed(confirmation);
        }
        const receipt = receiptOf();
        return send(receipt ? { "X-Platypus-Confirmation": receipt } : {});
    }, what === "channel" ? "channel" : "token");
}
