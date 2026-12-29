import { type BulkTask, postJSON } from "./bulk";
import type * as api from "./schema.gen";

// Package updates (#616). Mirrors internal/api/handler_package_updates_v1.go:
// both answer with a bulk task.

export type PackageUpdates = api.PackageUpdates;
/** What became of the vulnerability that an update is for (#700). */
export type PackageFix = api.PackageFix;

const base = (pid: string) => `/api/v1/projects/${encodeURIComponent(pid)}/package_updates`;

/** Asks hosts what an update would change; installs nothing. */
export function checkPackageUpdates(pid: string, body: api.PackageCheck): Promise<BulkTask> {
    return postJSON(`${base(pid)}/check`, body);
}

/** Installs on hosts of a check that found updates there. */
export function installPackageUpdates(pid: string, body: api.PackageInstall): Promise<BulkTask> {
    return postJSON(`${base(pid)}/install`, body);
}
