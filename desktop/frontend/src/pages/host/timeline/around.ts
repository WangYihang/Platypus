const HOUR = 3600;

/** The address of what happened an hour before and after a time. */
export const around = (atSeconds: number, withFailed = false) =>
    `timeline?around=${Math.floor(atSeconds)}${withFailed ? "&failed=1" : ""}`;

/** The hour before and after ?around=, or undefined without one. */
export function hoursAround(value?: string) {
    const at = Number(value);
    return at > 0 && Number.isSafeInteger(at) ? { at, since: Math.max(at - HOUR, 1), until: at + HOUR + 1 } : undefined;
}
