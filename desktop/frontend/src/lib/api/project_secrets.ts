import { authJSON } from "../auth";
import type * as api from "./schema.gen";
import { postJSON } from "./bulk";

/** A secret of a project without its value, which no route answers. */
export type ProjectSecret = api.ProjectSecretItem;

const path = (pid: string) => `/api/v1/projects/${encodeURIComponent(pid)}/secrets`;

/** The secrets of the project, revoked ones too. */
export async function listProjectSecrets(pid: string): Promise<ProjectSecret[]> {
    const j = await authJSON<{ secrets: ProjectSecret[] }>(path(pid));
    return j.secrets ?? [];
}

export function createProjectSecret(pid: string, body: api.CreateProjectSecretRequest): Promise<ProjectSecret> {
    return postJSON(path(pid), body);
}
