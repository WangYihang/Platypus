export const MINUTE = 60;
export const HOUR = 60 * MINUTE;
export const DAY = 24 * HOUR;

export const KB = 1024;
export const MB = 1024 ** 2;
export const GB = 1024 ** 3;

export const now = () => Math.floor(Date.now() / 1000);
/** When the page was opened: what is said to have happened before is counted from here. */
export const OPENED = now();
export const ago = (seconds: number) => OPENED - seconds;
export const iso = (unix: number) => new Date(unix * 1000).toISOString();

/** The time as a log has it: Mar 04 02:11:09. */
export function stamp(unix: number): string {
    const [, day, month, , time] = new Date(unix * 1000).toUTCString().split(" ");
    return `${month} ${day} ${time}`;
}
