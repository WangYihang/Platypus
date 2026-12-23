import { authFetch, authJSON } from "../auth";
import { type Page, pagePath } from "./paging";
import type * as api from "./schema.gen";

// "Generate a curl command to install an agent". The returned
// install_command is ready to paste. Links are one-shot by default and
// can be made reusable with max_uses.

export type InstallArtifactListItem = api.InstallListItem;

export type IssueInstallResponse = api.IssueInstallResponse;

export type IssueInstallRequest = api.IssueInstallRequest;

/**
 * The atomic deployment unit for a plugin. Same shape across every
 * layer that ships plugin deployment intent — saved presets,
 * install bundles, host state, wire requests. PR 4 lands the
 * schema-driven editor that produces these from the operator's
 * inputs; for now the FE keeps emitting the legacy ID list and the
 * server projects between the two.
 *
 * config_overrides is the operator's delta over the manifest's
 * schema defaults. Values may be SecretRefs ({"$secret":"sec_..."})
 * for fields marked sensitive in the manifest; the server resolves
 * them before pushing to the agent.
 */
export type PluginSpecRef = api.PluginSpec;

// One page of the project's install links, newest first (#518).
export async function listInstallArtifacts(
    pid: string,
    includeInactive = false,
    page: { cursor?: string; limit?: number } = {},
): Promise<Page<InstallArtifactListItem>> {
    const q = includeInactive ? "?include_inactive=true" : "";
    const j = await authJSON<{ install_artifacts: InstallArtifactListItem[]; next_cursor?: string }>(
        pagePath(`/api/v1/projects/${pid}/install-artifacts${q}`, page),
    );
    return { items: j.install_artifacts ?? [], next_cursor: j.next_cursor };
}

export async function issueInstallArtifact(
    pid: string,
    req: IssueInstallRequest,
): Promise<IssueInstallResponse> {
    return authJSON<IssueInstallResponse>(
        `/api/v1/projects/${pid}/install-artifacts`,
        {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(req),
        },
    );
}

export async function revokeInstallArtifact(
    pid: string,
    downloadID: string,
    reason?: string,
): Promise<void> {
    const q = reason ? `?reason=${encodeURIComponent(reason)}` : "";
    await authFetch(
        `/api/v1/projects/${pid}/install-artifacts/${downloadID}${q}`,
        { method: "DELETE" },
    );
}

// One (os, arch) pair the active channel's manifest pins. The Issue
// Install dialog uses this to populate its picker so admins can only
// choose targets the distributor can actually serve.
export type InstallPlatform = api.InstallPlatform;

export type InstallPlatformsResponse = api.InstallPlatformsResponse;

export async function listInstallPlatforms(): Promise<InstallPlatformsResponse> {
    return authJSON<InstallPlatformsResponse>("/api/v1/install/platforms");
}
