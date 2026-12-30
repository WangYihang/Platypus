import { WAIT } from "../answer";
import { authFetch, authJSON } from "../auth";
import { confirmed } from "../confirmed";
import type { LogForwardLevel } from "./hostLogs";
import type { RoleChoice } from "./users";
import type * as api from "./schema.gen";

export type Project = api.ProjectResponse;

export type ProjectMember = api.MemberResponse;

export async function listProjects(): Promise<Project[]> {
    const j = await authJSON<{ projects: Project[] }>("/api/v1/projects");
    return j.projects;
}

export async function createProject(name: string, slug: string): Promise<Project> {
    return authJSON<Project>("/api/v1/projects", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name, slug }),
    });
}

/**
 * Flip the per-project AI-summary opt-in. Requires project-admin:
 * enabling it sends terminal output to a third party, so it is not a
 * viewer-level decision. Returns the updated project.
 */
export async function setProjectAISummaries(
    pid: string,
    enabled: boolean,
): Promise<Project> {
    return authJSON<Project>(`/api/v1/projects/${pid}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ai_summaries_enabled: enabled }),
    });
}

/**
 * Set the project's log forwarding level. The server pushes it to
 * every connected agent at once; no reinstall. Requires project-admin.
 */
export async function setProjectLogForwardLevel(
    pid: string,
    level: LogForwardLevel,
): Promise<Project> {
    return authJSON<Project>(`/api/v1/projects/${pid}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ log_forward_level: level }),
    });
}

export async function deleteProject(pid: string): Promise<void> {
    await authFetch(`/api/v1/projects/${pid}`, { method: "DELETE", waitMs: WAIT.host });
}

export async function listProjectMembers(pid: string): Promise<ProjectMember[]> {
    const j = await authJSON<{ members: ProjectMember[] }>(`/api/v1/projects/${pid}/members`);
    return j.members;
}

export async function listProjectRoles(pid: string): Promise<RoleChoice[]> {
    return (await authJSON<{ roles: RoleChoice[] }>(`/api/v1/projects/${pid}/roles`)).roles;
}

/**
 * Adds a member, or changes their role; by user name it only adds. Without
 * ends_at a member keeps their end, and without hosts the hosts they see; null
 * takes the end or the limit away.
 */
export async function addProjectMember(
    pid: string,
    user: { user_id: string } | { username: string },
    role: string,
    endsAt?: string | null,
    hosts?: readonly string[] | null,
): Promise<void> {
    await confirmed("rights", (receipt) =>
        authFetch(`/api/v1/projects/${pid}/members`, {
            method: "POST",
            headers: { "Content-Type": "application/json", ...receipt },
            body: JSON.stringify({
                ...user,
                role,
                ...(endsAt === null ? { no_end: true } : { ends_at: endsAt }),
                ...(hosts === null ? { all_hosts: true } : { host_tags: hosts }),
            }),
        }),
    );
}

export async function removeProjectMember(pid: string, userID: string): Promise<void> {
    await authFetch(`/api/v1/projects/${pid}/members/${userID}`, { method: "DELETE" });
}
