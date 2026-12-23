import { authFetch, authJSON } from "../auth";

import type * as api from "./schema.gen";

// Saved enrollment configurations. A preset captures the operator's
// wizard inputs (target OS/arch, TTL, PAT max-uses, baseline plugins,
// …) so repeat enrolments collapse to "pick preset → Generate" instead
// of walking the 11-step flow every time.
//
// Presets are NOT credentials — every preset use still mints a fresh
// install token via /install-artifacts. This API is purely the
// saved-input-template surface.

export type EnrollmentPreset = api.EnrollmentPresetItem;

export type UpsertEnrollmentPresetRequest = Omit<
    EnrollmentPreset,
    | "preset_id"
    | "project_id"
    | "is_seed"
    | "created_by_user"
    | "created_at"
    | "updated_at"
>;

export async function listEnrollmentPresets(
    pid: string,
): Promise<EnrollmentPreset[]> {
    const j = await authJSON<{ presets: EnrollmentPreset[] }>(
        `/api/v1/projects/${pid}/enrollment-presets`,
    );
    return j.presets ?? [];
}

// seedEnrollmentPresets is idempotent on the server — INSERT OR IGNORE
// against (project_id, name) — so the FE can call it any time the list
// comes back empty and trust that re-runs are no-ops.
export async function seedEnrollmentPresets(
    pid: string,
): Promise<EnrollmentPreset[]> {
    const j = await authJSON<{ presets: EnrollmentPreset[] }>(
        `/api/v1/projects/${pid}/enrollment-presets/seed`,
        { method: "POST" },
    );
    return j.presets ?? [];
}

export async function createEnrollmentPreset(
    pid: string,
    body: UpsertEnrollmentPresetRequest,
): Promise<EnrollmentPreset> {
    return authJSON<EnrollmentPreset>(
        `/api/v1/projects/${pid}/enrollment-presets`,
        {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(body),
        },
    );
}

export async function updateEnrollmentPreset(
    pid: string,
    presetID: string,
    body: UpsertEnrollmentPresetRequest,
): Promise<EnrollmentPreset> {
    return authJSON<EnrollmentPreset>(
        `/api/v1/projects/${pid}/enrollment-presets/${presetID}`,
        {
            method: "PUT",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(body),
        },
    );
}

export async function deleteEnrollmentPreset(
    pid: string,
    presetID: string,
): Promise<void> {
    await authFetch(
        `/api/v1/projects/${pid}/enrollment-presets/${presetID}`,
        { method: "DELETE" },
    );
}
