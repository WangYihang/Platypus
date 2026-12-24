import { clock } from "./clock.ts";
import { ApiError, ConnectionFailed } from "./errors.ts";

/**
 * How often a copy tries to go on without any progress. With the pauses it is
 * about two minutes: a server may restart meanwhile.
 */
export const TRIES = 8;

const PASS = ["offline", "unavailable", "timeout", "request_timeout", "rate_limited", "upload_position"]; // the last: an answer was lost

/** A later try may work. */
export function passes(error: unknown): boolean {
    if (error instanceof ConnectionFailed) return true;
    if (!(error instanceof ApiError)) return false;
    return error.code === undefined ? error.status >= 500 : PASS.includes(error.code); // without a code: a proxy, while the server restarts
}

export const pause = (tries: number) => clock.sleep(Math.min(2 ** tries, 30));
