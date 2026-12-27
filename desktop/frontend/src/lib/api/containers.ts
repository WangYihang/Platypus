import { WAIT } from "../answer";
import { authJSON } from "../auth";
import { type PageOf, pagePath } from "./paging";
import type * as api from "./schema.gen";

// The containers and images on a host (#446). Collected by an agent plugin
// and stored.

export type ContainerRuntime = api.Container["runtime"];

export type RuntimeStatus = api.Runtime;

export type HostContainers = api.HostContainers;

// A list is null when it is empty.
export type Container = api.Container;

export type ContainerImage = api.ContainerImage;

export type ContainersPage = PageOf<api.HostContainerList, "containers">;

export type ContainerImagesPage = PageOf<api.HostContainerImages, "images">;

export interface ContainerFilter {
    runtime?: string;
    state?: string;
    flag?: string;
    flagged?: boolean;
    q?: string;
}

export interface ContainerImageFilter {
    use?: string;
    q?: string;
}

const hostPath = (pid: string, hid: string) => `/api/v1/projects/${pid}/hosts/${hid}/containers`;

function query(filter: object): string {
    const params = new URLSearchParams();
    for (const [k, v] of Object.entries(filter)) if (v) params.set(k, String(v));
    return params.toString();
}

export function getHostContainers(pid: string, hid: string): Promise<HostContainers> {
    return authJSON<HostContainers>(hostPath(pid, hid));
}

export async function listHostContainers(
    pid: string,
    hid: string,
    filter: ContainerFilter,
    cursor?: string,
): Promise<ContainersPage> {
    const { containers, ...page } = await authJSON<api.HostContainerList>(
        pagePath(`${hostPath(pid, hid)}/list?${query(filter)}`, { cursor }),
    );
    return { items: containers, ...page };
}

export async function listHostContainerImages(
    pid: string,
    hid: string,
    filter: ContainerImageFilter,
    cursor?: string,
): Promise<ContainerImagesPage> {
    const { images, ...page } = await authJSON<api.HostContainerImages>(
        pagePath(`${hostPath(pid, hid)}/images?${query(filter)}`, { cursor }),
    );
    return { items: images, ...page };
}

export type ContainersRefreshed = api.ContainersRefreshed;

export function refreshHostContainers(pid: string, hid: string): Promise<ContainersRefreshed> {
    return authJSON<ContainersRefreshed>(`${hostPath(pid, hid)}/refresh`, { method: "POST", waitMs: WAIT.host });
}

/** The same, asked by a page that was opened: the activity log has no row for it. */
export function refreshOpenedHostContainers(pid: string, hid: string): Promise<ContainersRefreshed> {
    return authJSON<ContainersRefreshed>(`${hostPath(pid, hid)}/refresh?opened=true`, { method: "POST", waitMs: WAIT.host });
}

export type ContainerAction = "start" | "stop" | "restart";

/** remove: stop it even if that deletes it. Without it the server answers would_delete. */
export function runContainerAction(
    pid: string,
    hid: string,
    id: string,
    action: ContainerAction,
    remove = false,
): Promise<api.ContainerActionResult> {
    return authJSON<api.ContainerActionResult>(`${hostPath(pid, hid)}/${id}/${action}${remove ? "?delete=true" : ""}`, { method: "POST", waitMs: WAIT.host });
}

export type ContainerLogs = api.ContainerLogs;

export function getContainerLogs(pid: string, hid: string, id: string, lines: number, since = ""): Promise<ContainerLogs> {
    return authJSON<ContainerLogs>(`${hostPath(pid, hid)}/${id}/logs?${query({ lines, since })}`, { waitMs: WAIT.host });
}
