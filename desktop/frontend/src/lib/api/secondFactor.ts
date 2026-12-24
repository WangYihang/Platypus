import { authFetch, authJSON } from "../auth";
import { withProof } from "../proof";
import type * as api from "./schema.gen";

// The second factor at sign-in: the user's own, and what administrators do
// about others. See docs/design/second-factor.md.

export type SecondFactorStatus = api.SecondFactorStatus;
export type NewSecondFactor = api.NewSecondFactor;

const PATH = "/api/v1/account/second-factor";

const json = (method: string, body: unknown): RequestInit => ({
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
});

export const getSecondFactor = () => authJSON<SecondFactorStatus>(PATH);

/** A secret for an app. The server keeps nothing until setSecondFactor. */
export const newSecondFactor = () => authJSON<NewSecondFactor>(`${PATH}/new`, { method: "POST" });

/** Answers the recovery codes, which the server does not show again. */
export async function setSecondFactor(req: api.SetSecondFactorRequest): Promise<string[]> {
    return (await authJSON<api.RecoveryCodes>(PATH, json("PUT", req))).recovery_codes;
}

export async function newRecoveryCodes(code: string): Promise<string[]> {
    return (await authJSON<api.RecoveryCodes>(`${PATH}/recovery-codes`, json("POST", { code }))).recovery_codes;
}

export async function turnOffSecondFactor(code: string): Promise<void> {
    await authFetch(`${PATH}/remove`, json("POST", { code }));
}

/** For somebody who lost the phone and the recovery codes. */
export async function removeSecondFactorOf(userID: string): Promise<void> {
    await withProof((proof) => authFetch(`/api/v1/users/${userID}/second-factor/remove`, json("POST", proof ?? {})));
}

/** How many users have none. */
export const secondFactorCoverage = () => authJSON<api.SecondFactorCoverage>("/api/v1/admin/second-factor");
