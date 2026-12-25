import type { HostOS } from "@/lib/hostSystem";

import type { Talk } from "../contract";
import type { Host } from "../host";
import * as darwin from "./darwin";
import * as linux from "./linux";
import * as windows from "./windows";

/** What a system puts on a host: its files and services, and then what a role builds on them. */
interface Base {
    files: (h: Host) => void;
    services: (h: Host) => void;
    /** After the role did its part. */
    after?: (h: Host, index: number) => void;
    /** When also the people were there. */
    end?: (h: Host) => void;
    talks: (h: Host) => Talk[];
}

export const BASES: Record<HostOS, Base> = {
    linux, windows: { files: windows.files, services: windows.services, talks: () => windows.TALKS }, darwin: { files: darwin.files, services: darwin.services, talks: () => darwin.TALKS },
};
