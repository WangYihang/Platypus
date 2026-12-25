// The clock that the hosts of a world show. In one all of them have UTC, in another the time
// of the country.

import { ahead } from "./clock";
import { world } from "./current";
import { DAY, HOUR, iso } from "./time";

const offset = () => ahead(world.hostClock.timezone);

/** As iso(), by the clock of the hosts and without a zone: 2026-03-04 02:11:09. */
export const local = (unix: number) => iso(unix + offset()).slice(0, 19).replace("T", " ");
export const zone = () => world.hostClock.name;
export const dateOf = (unix: number) => local(unix).slice(0, 10);
/** When the day of a moment began, and how many seconds ago that was. */
export const midnight = (unix: number) => Math.floor((unix + offset()) / DAY) * DAY - offset();
export const sinceMidnight = (unix: number) => unix - midnight(unix);

/** The time as a log has it: Mar 04 02:11:09. */
export function stamp(unix: number): string {
    const [, day, month, , time] = new Date((unix + offset()) * 1000).toUTCString().split(" ");
    return `${month} ${day} ${time}`;
}

/** As date says it: Thu 24 Dec 2026 02:11:09 UTC. */
export const dated = (unix: number) => new Date((unix + offset()) * 1000).toUTCString().replace(",", "").replace("GMT", zone());
/** As programs write it that say the zone too: 2026-12-24T02:11:09Z. */
export const isoLocal = (unix: number) => local(unix).replace(" ", "T") + shift();
const shift = () => (offset() === 0 ? "Z" : `+${String(offset() / HOUR).padStart(2, "0")}:00`);
