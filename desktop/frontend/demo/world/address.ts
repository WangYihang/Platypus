import type { Host } from "./host";

/** Where the numbers of a network begin, so that no two machines have the same address of the card. */
const FIRST: Record<string, number> = { "192.0.2": 0, "198.51.100": 100, "203.0.113": 200, "192.168.1": 215 };

export const networkOf = (ip: string) => ip.slice(0, ip.lastIndexOf("."));

/** From the range for documentation, made of the IP address. */
export function macOf(ip: string): string {
    const number = (FIRST[networkOf(ip)]! + Number(ip.split(".")[3])) % 256;
    return `00:00:5e:00:53:${number.toString(16).padStart(2, "0")}`;
}
export const baseMAC = ({ facts: { ip } }: Host) => macOf(ip);
