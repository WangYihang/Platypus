// The big screen of a project, and the links with which a display on a wall
// opens it.

import { ApiError } from "../apiError";
import { authFetch, authJSON } from "../auth";
import { defaultServerURL } from "../servers";
import type * as api from "./schema.gen";

export type Display = api.Display;
export type DisplayUse = api.DisplayUse;
export type DisplayLink = api.DisplayLinkJSON;

/** A display must not wait for an answer that never comes. */
const PATIENCE_MS = 10_000;

export const getProjectDisplay = (projectID: string) =>
    authJSON<Display>(`/api/v1/projects/${projectID}/display`, { signal: AbortSignal.timeout(PATIENCE_MS) });

/** What a display shows that nobody is signed in on. A session in the same
 *  browser is not used. */
export async function readDisplay(secret: string): Promise<Display> {
    const r = await fetch(`${defaultServerURL()}/api/v1/display`, {
        headers: { Authorization: `Bearer ${secret}` },
        credentials: "omit",
        cache: "no-store",
        signal: AbortSignal.timeout(PATIENCE_MS),
    });
    if (!r.ok) throw new ApiError(r.status, await r.text());
    return (await r.json()) as Display;
}

export async function listDisplays(projectID: string): Promise<DisplayLink[]> {
    return (await authJSON<{ displays: DisplayLink[] }>(`/api/v1/projects/${projectID}/displays`)).displays;
}

/** Answers the secret of the link, which cannot be had again. */
export async function createDisplay(projectID: string, display: { name: string; names: boolean; addresses?: string[] }): Promise<string> {
    const made = await authJSON<api.NewDisplayJSON>(`/api/v1/projects/${projectID}/displays`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(display),
    });
    return made.secret;
}

export async function deleteDisplay(projectID: string, id: string): Promise<void> {
    await authFetch(`/api/v1/projects/${projectID}/displays/${id}`, { method: "DELETE" });
}
