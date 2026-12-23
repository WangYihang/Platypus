import { authFetch, authJSON } from "../auth";
import type * as api from "./schema.gen";

// Project-scoped, AES-256-GCM-encrypted secret store. Plugin
// configs reference these by id (see PluginSpec.config_overrides
// — sensitive fields carry a {"$secret":"sec_<id>"} placeholder
// that the server resolves at install time).
//
// There is deliberately no "reveal a secret over HTTP" API. Once
// the value is sealed under the project KEK on Create, every
// subsequent path returns the redacted view; the only place the
// plaintext lives is inside the install pipeline's resolver.

export type ProjectSecretRedacted = api.ProjectSecretItem;

export type CreateProjectSecretRequest = api.CreateProjectSecretRequest;

export async function listProjectSecrets(
    pid: string,
): Promise<ProjectSecretRedacted[]> {
    const j = await authJSON<{ secrets: ProjectSecretRedacted[] }>(
        `/api/v1/projects/${pid}/secrets`,
    );
    return j.secrets ?? [];
}

export async function createProjectSecret(
    pid: string,
    body: CreateProjectSecretRequest,
): Promise<ProjectSecretRedacted> {
    return authJSON<ProjectSecretRedacted>(
        `/api/v1/projects/${pid}/secrets`,
        {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(body),
        },
    );
}

export async function deleteProjectSecret(
    pid: string,
    secretID: string,
    reason?: string,
): Promise<void> {
    const q = reason ? `?reason=${encodeURIComponent(reason)}` : "";
    await authFetch(
        `/api/v1/projects/${pid}/secrets/${secretID}${q}`,
        { method: "DELETE" },
    );
}
