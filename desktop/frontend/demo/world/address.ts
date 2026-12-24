import type { Host } from "./host";

/** From the range for documentation, made of the IP address. */
export const baseMAC = ({ facts: { ip } }: Host) => `00:00:5e:00:53:${Number(ip.split(".")[3]).toString(16).padStart(2, "0")}`;
