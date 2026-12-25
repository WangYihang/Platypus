import { world } from "../current";
import type { Host } from "../host";

export interface FirewallRule {
    id: string;
    name: string;
    direction: "in" | "out";
    action: "allow" | "deny";
    protocol: string;
    src: string;
    dst: string;
    srcPort: string;
    dstPort: string;
    enabled: boolean;
    profile: string;
}

type Row = [name: string, protocol: string, port: string, profile?: string, off?: boolean];

const ALL = "Domain,Private,Public";
const INBOUND: Row[] = [
    ["Core Networking - Destination Unreachable (ICMPv6-In)", "ICMPv6", ""], ["Core Networking - Dynamic Host Configuration Protocol (DHCP-In)", "UDP", "68"], ["Core Networking - Internet Group Management Protocol (IGMP-In)", "2", ""], ["Core Networking - Neighbor Discovery Advertisement (ICMPv6-In)", "ICMPv6", ""],
    ["Delivery Optimization (TCP-In)", "TCP", "7680"], ["File and Printer Sharing (SMB-In)", "TCP", "445", "Private"], ["File and Printer Sharing (NB-Session-In)", "TCP", "139", "Private"], ["File and Printer Sharing (Echo Request - ICMPv4-In)", "ICMPv4", "", "Private"], ["File and Printer Sharing (Spooler Service - RPC)", "TCP", "RPC", "Private"],
    ["Remote Desktop - User Mode (TCP-In)", "TCP", "3389"], ["Remote Desktop - User Mode (UDP-In)", "UDP", "3389"], ["Remote Desktop - Shadow (TCP-In)", "TCP", "Any"], ["Windows Remote Management (HTTP-In)", "TCP", "5985", "Domain,Private"], ["Windows Remote Management (HTTP-In)", "TCP", "5985", "Public", true],
    ["Remote Event Log Management (RPC)", "TCP", "RPC", ALL, true], ["Remote Service Management (RPC)", "TCP", "RPC", ALL, true], ["Remote Volume Management - Virtual Disk Service (RPC)", "TCP", "RPC", ALL, true], ["Windows Management Instrumentation (WMI-In)", "TCP", "Any", ALL, true], ["Secure World Wide Web Services (HTTPS Traffic-In)", "TCP", "443", ALL, true],
];
const OUTBOUND: Row[] = [
    ["Core Networking - DNS (UDP-Out)", "UDP", "53"], ["Core Networking - Dynamic Host Configuration Protocol (DHCP-Out)", "UDP", "67"], ["Core Networking - Group Policy (TCP-Out)", "TCP", "Any", "Domain"], ["Connected User Experiences and Telemetry", "TCP", "443"], ["Windows Device Management Sync Client (TCP out)", "TCP", "Any"],
    ["File and Printer Sharing (SMB-Out)", "TCP", "445", "Private"], ["mDNS (UDP-Out)", "UDP", "5353"], ["Windows Defender Firewall Remote Management (RPC)", "TCP", "RPC", ALL, true],
];

const rule = (direction: "in" | "out") => ([name, protocol, dstPort, profile = ALL, off = false]: Row, i: number): FirewallRule => ({
    id: `${direction}-${i}`, name: world.windows.firewall(name), direction, action: "allow", protocol, src: "", dst: "", srcPort: "", dstPort, enabled: !off, profile,
});

/** As the system brings them, and those for the ports of its role. */
export const firewallRules = ({ role }: Host): FirewallRule[] => [...[...(role.opened ?? []).map(([name, port]): Row => [name, "TCP", String(port), "Private"]), ...INBOUND].map(rule("in")), ...OUTBOUND.map(rule("out"))];
