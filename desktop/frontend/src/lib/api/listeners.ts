import { authJSON } from "../auth";
import type { ValueRedaction } from "./inventory_views";

// What a host listens on now, and the processes behind it (#447). Read from
// the agent, not stored.

export type Exposure = "loopback" | "any" | "address";

export interface ListenerOwner {
    pid: number;
    ppid: number;
    name: string;
    user: string;
    exe?: string;
    command?: string;
    command_truncated?: boolean;
    // A systemd service, or the scope of a login session.
    unit?: string;
    container_id?: string;
    container_name?: string;
}

export interface Listener {
    protocol: "tcp" | "udp";
    family: "ipv4" | "ipv6";
    address: string;
    port: number;
    exposure: Exposure;
    // Who made the socket.
    user?: string;
    // A UDP port that the kernel gave: most likely a client's.
    client_port?: boolean;
    // How many processes have it; owners are at most 5 of them.
    processes: number;
    owners: ListenerOwner[];
}

export interface HostListeners extends ValueRedaction {
    host_id: string;
    listeners: Listener[];
    total: number;
    // The host has more than these.
    incomplete?: boolean;
    // False when the host's plugin cannot tell the process.
    owners_supported: boolean;
    unreadable_processes: number;
    owners_limited?: boolean;
}

export const listHostListeners = (pid: string, hid: string) =>
    authJSON<HostListeners>(`/api/v1/projects/${pid}/hosts/${hid}/listeners`);
