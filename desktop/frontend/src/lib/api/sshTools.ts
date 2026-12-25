import { authJSON } from "../auth";
import type * as api from "./schema.gen";

// People's own ssh, scp and editors (#669): whether a project allows them.

export type SSHPolicy = api.SshPolicyResponse;

const url = (projectID: string) => `/api/v1/projects/${encodeURIComponent(projectID)}/ssh_policy`;

export async function getSSHPolicy(projectID: string): Promise<SSHPolicy> {
    return authJSON<SSHPolicy>(url(projectID));
}

export async function setSSHPolicy(projectID: string, enabled: boolean): Promise<SSHPolicy> {
    return authJSON<SSHPolicy>(url(projectID), {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enabled }),
    });
}
