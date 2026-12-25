import { authJSON } from "../auth";
import { type Group, type Spec, readReference } from "../apiReference";

/** The groups of routes of the server, from its own description. */
export async function getApiReference(): Promise<Group[]> {
    return readReference(await authJSON<Spec>("/swagger/doc.json"));
}
