import { auditAPI } from "./audits";
import type { Severity } from "./hosts";

/** What the page has words for of a service (#583), as in
 *  internal/hostservices. What is not known is left out. */
export interface HostService {
    type: "service" | "timer";
    name: string;
    /** Missing where OpenRC runs the services. */
    load?: string;
    active: string;
    result?: string;
    /** Automatic ones since the last start by hand. */
    restarts?: number;
    exit_code?: number;
    signal?: number;
    changed_at_unix?: number;
    /** The last run that ended with exit code 0. */
    last_good_unix?: number;
    recent_restarts?: { seen_at_unix: number; count: number }[];
    looping_since_unix?: number;
    flags?: { flag: string; severity: Severity }[];
}

export const hostServices = auditAPI<HostService>("services", "items");
