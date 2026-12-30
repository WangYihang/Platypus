import { authFetch, authJSON } from "../auth";
import type * as api from "./schema.gen";

// Runtime-tunable policy knobs (token TTLs, release channel, presigned
// TTL) wired via GET/PUT/DELETE on
// /api/v1/admin/settings/:key.

export type SettingType = api.SettingDescriptor["type"];

// Mirrors internal/settings.SettingDescriptor. `effective` is the value
// the server is currently using; db / yaml hold the raw override /
// fallback values for the UI to show "source" hints.
export type SettingDescriptor = api.SettingDescriptor;

export async function listSettings(): Promise<SettingDescriptor[]> {
    const j = await authJSON<{ settings: SettingDescriptor[] }>(
        "/api/v1/admin/settings",
    );
    return j.settings;
}

// Caller must convert form strings to the typed value (number / bool);
// the server re-validates against the registered type.
export async function updateSetting(
    key: string,
    value: unknown,
): Promise<void> {
    await authFetch(`/api/v1/admin/settings/${encodeURIComponent(key)}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ value }),
    });
}

export async function resetSetting(key: string): Promise<void> {
    await authFetch(`/api/v1/admin/settings/${encodeURIComponent(key)}`, {
        method: "DELETE",
    });
}

export type Protections = api.Protections;

export const getProtections = () => authJSON<Protections>("/api/v1/admin/protections");

/** How many recordings are older than so many days, of all projects. */
export async function countOldRecordings(days: number): Promise<number> {
    return (await authJSON<api.OldRecordings>(`/api/v1/admin/old-recordings?days=${days}`)).count;
}
