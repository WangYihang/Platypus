import { authFetch, authJSON } from "../auth";

export interface UserRow {
    id: string;
    username: string;
    // Free-form slug after RBAC: builtin (admin / operator / viewer)
    // plus any custom role from /admin/access-control.
    role: string;
    // The projects they are a member of, as far as the caller can see them,
    // and how many more there are.
    projects: UserProject[];
    other_projects: number;
}

export interface UserProject {
    id: string;
    name: string;
    role: string;
}

/** A role to give, and whether the caller may. */
export interface RoleChoice {
    slug: string;
    name: string;
    description: string;
    assignable: boolean;
}

export async function listGlobalRoles(): Promise<RoleChoice[]> {
    return (await authJSON<{ roles: RoleChoice[] }>("/api/v1/users/roles")).roles;
}

export async function listUsers(): Promise<UserRow[]> {
    const j = await authJSON<{ users: UserRow[] }>("/api/v1/users");
    return j.users;
}

/** Creates the user with all of their projects, or not at all. */
export async function createUser(user: {
    username: string;
    password: string;
    role: string;
    projects: { project_id: string; role: string }[];
}): Promise<void> {
    await authJSON("/api/v1/users", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(user),
    });
}

export async function updateUser(
    id: string,
    patch: { role?: string; password?: string },
): Promise<void> {
    await authJSON(`/api/v1/users/${id}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(patch),
    });
}

export async function deleteUser(id: string): Promise<void> {
    await authFetch(`/api/v1/users/${id}`, { method: "DELETE" });
}
