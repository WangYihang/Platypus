import { newFleet } from "./fleet";
import type { Host } from "./host";

/** The hosts that the API and the terminal share. A reload makes them again. */
export const fleet: Host[] = newFleet();

export const PROJECT = "office";

export const hostByID = (id = "") => fleet.find((h) => h.id === id || h.agentID === id);
