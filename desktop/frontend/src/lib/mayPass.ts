import { ApiError } from "./apiError";

// Tries in a row for what may be a passing fault of the server or host.
const FAULT_TRIES = 6;

/** Whether an error of a transfer may go away by itself, after so many in a row: then it waits. */
export function mayPass(e: unknown, tries: number): boolean {
    // fetch has no other error for a lost connection.
    if (e instanceof TypeError) return true;
    if (!(e instanceof ApiError)) return false;
    switch (e.code) {
        case "offline":
        case "timeout":
        case "unavailable":
        case "rate_limited":
            return true;
        case "not_found":
            // An older replica, while the server is being upgraded.
            return e.body.path !== undefined;
        case "upload_position":
        case "gone":
        case "internal":
        case "upstream":
            return tries < FAULT_TRIES;
        case undefined:
            // A proxy whose server is away.
            return e.status >= 502 && e.status <= 504;
        default:
            return false;
    }
}
