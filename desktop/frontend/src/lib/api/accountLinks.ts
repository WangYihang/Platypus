// Links that invite somebody or let a user set a new password.

import { fetchWithin } from "../answer";
import { ApiError } from "../apiError";
import { authFetch, authJSON } from "../auth";
import { confirmed } from "../confirmed";
import { defaultServerURL } from "../servers";
import type * as api from "./schema.gen";

export type OpenLink = api.OpenLinkJSON;
export type LinkPurpose = api.LinkPurpose;

/** A link just made: its secret cannot be had again. */
export type NewLink = api.NewLinkJSON;

const json = (body: object, headers?: Record<string, string>): RequestInit => ({
    method: "POST",
    headers: { "Content-Type": "application/json", ...headers },
    body: JSON.stringify(body),
});

export async function listAccountLinks(): Promise<OpenLink[]> {
    return (await authJSON<{ links: OpenLink[] }>("/api/v1/account-links")).links;
}

export async function inviteUser(who: { recipient: string; role: string; projects: { project_id: string; role: string }[] }): Promise<NewLink> {
    return confirmed("invitation", (receipt) => authJSON("/api/v1/account-links", json(who, receipt)));
}

export async function newPasswordLink(userID: string, removePasskeys: boolean): Promise<NewLink> {
    return confirmed("new_password", (receipt, proof) =>
        authJSON(`/api/v1/users/${userID}/password-link`, json({ ...(removePasskeys && { remove_passkeys: true }), ...proof }, receipt)),
    );
}

export async function deleteAccountLink(id: string): Promise<void> {
    await authFetch(`/api/v1/account-links/${id}`, { method: "DELETE" });
}

// The rest is for the one who opens the link, on the server of the page.
async function ask<T>(path: string, body: object): Promise<T> {
    return fetchWithin(`${defaultServerURL()}/api/v1/auth/link${path}`, json(body), async (r) => {
        if (!r.ok) throw new ApiError(r.status, await r.text());
        return (await r.json()) as T;
    });
}

export const lookAtLink = (secret: string) => ask<LinkPurpose>("", { secret });

/** Answers the name to sign in with. */
export async function redeemLink(purpose: LinkPurpose, secret: string, username: string, password: string): Promise<string> {
    const user = await (purpose.kind === "invitation"
        ? ask<api.UserBody>("/account", { secret, username, password })
        : ask<api.UserBody>("/password", { secret, password }));
    return user.username;
}
