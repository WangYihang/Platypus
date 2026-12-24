import { macOf } from "./address";
import type { Person } from "./people";
import { hash } from "./random";
import { DAY, OPENED } from "./time";

/** Something in a network that runs no agent. */
export interface Machine {
    ip: string;
    mac: string;
    router?: boolean;
    /** Phones and laptops make one up. */
    madeUp?: boolean;
    note?: string;
    by?: string;
    markedAt?: number;
    firstSeen: number;
    /** How long ago it last answered. */
    quiet: number;
}

export const machine = (ip: string, more: Partial<Machine> = {}): Machine => ({ ip, mac: macOf(ip), firstSeen: OPENED - 203 * DAY + Math.floor(hash(ip.length, Number(ip.split(".")[3])) * 9 * DAY), quiet: 40, ...more });
/** One that somebody has said what it is, so many days ago. */
export const known = (by: Person) => (ip: string, note: string, days: number, more: Partial<Machine> = {}) => machine(ip, { note, by: by.name, markedAt: OPENED - days * DAY - 5123, ...more });
