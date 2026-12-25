import { world } from "./current";
import type { Host } from "./host";

export const networkOf = (ip: string) => ip.slice(0, ip.lastIndexOf("."));

/** From the range for documentation, made of the IP address. */
export function macOf(ip: string): string {
    const number = (world.networks[networkOf(ip)]! + Number(ip.split(".")[3])) % 256;
    return `00:00:5e:00:53:${number.toString(16).padStart(2, "0")}`;
}
export const baseMAC = ({ facts: { ip } }: Host) => macOf(ip);
