import { authFetch, authJSON } from "../auth";
import { confirmed } from "../confirmed";
import { withProof } from "../proof";
import type * as api from "./schema.gen";

export type UserRow = api.UserListing;

export type UserProject = api.UserProject;

/** A role to give, and whether the caller may. */
export type RoleChoice = api.RoleChoice;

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
    projects: api.UserProjectRole[];
}): Promise<void> {
    await confirmed("new_user", (receipt, proof) =>
        authJSON("/api/v1/users", {
            method: "POST",
            headers: { "Content-Type": "application/json", ...receipt },
            body: JSON.stringify({ ...user, ...proof }),
        }),
    );
}

export async function updateUser(
    id: string,
    patch: { role?: string; password?: string; remove_passkeys?: boolean },
): Promise<void> {
    await confirmed(patch.password ? "new_password" : "rights", (receipt, proof) =>
        authJSON(`/api/v1/users/${id}`, {
            method: "PATCH",
            headers: { "Content-Type": "application/json", ...receipt },
            body: JSON.stringify({ ...patch, ...proof }),
        }),
    );
}

export async function deleteUser(id: string): Promise<void> {
    await withProof((proof) =>
        authFetch(`/api/v1/users/${id}`, {
            method: "DELETE",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(proof ?? {}),
        }),
    );
}
