import { clock } from "./clock.ts";
import { ApiError, ConnectionFailed } from "./errors.ts";

/**
 * How often a copy tries to go on without any progress. With the pauses it is
 * about two minutes: a server may restart meanwhile.
 */
export const TRIES = 8;

/** After so many failures in a row that of the host is no longer taken for its link ending while the server stops. */
const UPSTREAM_TRIES = 6;

const PASS = ["offline", "unavailable", "timeout", "request_timeout", "rate_limited", "upload_position"]; // the last: an answer was lost

/** A later try may work, after so many failures in a row. */
export function passes(error: unknown, failures: number): boolean {
    if (error instanceof ConnectionFailed) return true;
    if (!(error instanceof ApiError)) return false;
    if (error.code === "upstream") return failures < UPSTREAM_TRIES;
    return error.code === undefined ? error.status >= 500 : PASS.includes(error.code); // without a code: a proxy, while the server restarts
}

export const pause = (tries: number) => clock.sleep(Math.min(2 ** tries, 30));
