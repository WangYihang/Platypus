// What differs from one Linux distribution to the next. A world loads only those it uses.

import type { System } from "../host";

export interface PackageKey {
    name: string;
    fingerprint: string;
    path: string;
}

/** A repository, and the file that has it. The title is what dnf calls it. */
export interface Repository {
    name: string;
    url: string;
    path: string;
    key: PackageKey;
    title?: string;
}

export interface Distribution {
    /** dnf and rpm, and not apt and dpkg. */
    rpm: boolean;
    /** The lines of /etc/os-release. */
    release: string;
    /** What was published: a line is the name, the version, perhaps a newer one with "!" if it closes a hole, and "all" if it fits every processor. A role adds its own to those of [base]. */
    list: string;
    repositories: (role: string) => Repository[];
    /** Where a newer package comes from. */
    from: (name: string, version: string) => string;
    /** The kernel that runs, and the one after it. */
    kernels?: [running: string, version: string, next: string, nextVersion: string];
    /** Nobody publishes which updates close a hole. */
    silent?: boolean;
}

/** A system of Linux with the distribution that it is. */
export const linux = (system: Omit<System, "os" | "distribution">, distribution: Distribution): System => ({ os: "linux", ...system, distribution });
