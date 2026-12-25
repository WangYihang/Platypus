import { authJSON } from "../auth";
import type * as api from "./schema.gen";

// Remote desktops (#645): what a project allows. src/desktop shows them.

export type DesktopPolicy = api.DesktopPolicyResponse;

const url = (projectID: string) => `/api/v1/projects/${encodeURIComponent(projectID)}/desktop_policy`;

export async function getDesktopPolicy(projectID: string): Promise<DesktopPolicy> {
    return authJSON<DesktopPolicy>(url(projectID));
}

export async function setDesktopPolicy(projectID: string, policy: Omit<DesktopPolicy, "server_enabled" | "recorded">): Promise<DesktopPolicy> {
    return authJSON<DesktopPolicy>(url(projectID), {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(policy),
    });
}
