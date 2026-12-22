import { authJSON } from "../auth";
import type { InventoryPolicyMode, Severity, SeverityCounts } from "./hosts";
import type { InventoryFinding, InventoryHead, InventoryWarning, ValueRedaction } from "./inventory_views";
import { type Page, pagePath } from "./paging";

// The containers and images on a host (#446). Collected by an agent plugin
// and stored.

export type ContainerRuntime = "docker" | "podman" | "cri";

export interface RuntimeStatus {
    runtime: ContainerRuntime;
    status: "ok" | "missing" | "stopped" | "denied" | "error";
    // Why it could not be asked, or what it does not tell.
    message?: string;
    version?: string;
}

export interface HostContainers extends InventoryHead {
    runtimes: RuntimeStatus[];
    containers_total: number;
    images_total: number;
    states: Record<string, number>;
    findings: InventoryFinding[];
    warnings: InventoryWarning[];
    policy_mode: InventoryPolicyMode;
}

// A list is null when it is empty.
export interface Container {
    seq: number;
    runtime: ContainerRuntime;
    id: string;
    name: string;
    pod?: string;
    image: string;
    image_id: string;
    state: string;
    command: string;
    // RFC 3339, empty when it has not happened.
    created: string;
    started: string;
    finished: string;
    // Empty for the image's default.
    user: string;
    restart: string;
    // host_port is 0 when it is not published.
    ports: { host_ip: string; host_port: number; container_port: number; protocol: string }[] | null;
    // source is a volume's name, else a path on the host.
    mounts: { kind: string; source: string; destination: string; writable: boolean }[] | null;
    networks: string[] | null;
    // Few come with their value: the others may hold secrets.
    labels: { name: string; value?: string }[] | null;
    privileged: boolean;
    host_namespaces: string[] | null;
    cap_add: string[] | null;
    cap_drop: string[] | null;
    read_only_rootfs: boolean;
    security: string[] | null;
    devices: string[] | null;
    flags: { flag: string; severity: Severity }[];
    truncated?: boolean;
}

export interface ContainerImage {
    seq: number;
    runtime: ContainerRuntime;
    id: string;
    tags: string[] | null;
    digests: string[] | null;
    size: number;
    created: string;
    // How many of the host's containers use it.
    containers: number;
    truncated?: boolean;
}

export interface ContainersPage extends Page<Container>, ValueRedaction {
    // Matching rows over all pages.
    total: number;
    // False: commands are masked, so the search does not look into them.
    commands_searched: boolean;
}

export interface ContainerImagesPage extends Page<ContainerImage> {
    total: number;
}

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
    const { containers, ...page } = await authJSON<Omit<ContainersPage, "items"> & { containers: Container[] }>(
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
    const { images, ...page } = await authJSON<Omit<ContainerImagesPage, "items"> & { images: ContainerImage[] }>(
        pagePath(`${hostPath(pid, hid)}/images?${query(filter)}`, { cursor }),
    );
    return { items: images, ...page };
}

export interface ContainersRefreshed {
    containers: number;
    images: number;
    findings: SeverityCounts;
    warnings?: string[];
}

export function refreshHostContainers(pid: string, hid: string): Promise<ContainersRefreshed> {
    return authJSON<ContainersRefreshed>(`${hostPath(pid, hid)}/refresh`, { method: "POST" });
}
