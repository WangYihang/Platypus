// What a host lets in: the rules of nftables, one file on every host. The pages read them
// from there, so what somebody writes into it is what they show.

import type { Host } from "./host";
import { textOf } from "./files";
import { plant } from "./spec";

export const RULES = "/etc/nftables.conf";

/** Who may use a port, if not everybody. */
const ONLY: Record<number, "servers" | "office"> = { 5432: "servers", 9090: "servers", 445: "office", 2049: "office" };

export function plantFirewall(h: Host) {
    const ports = h.services.flatMap((s) => s.ports ?? []).filter((p) => !p.local);
    const open = ports.map(({ port }) => `${ONLY[port] ? `ip saddr ${h.project.network[ONLY[port]]} ` : ""}tcp dport ${port} accept`);
    const input = ["ct state established,related accept", "ct state invalid drop", 'iifname "lo" accept', "ip protocol icmp accept", "meta l4proto ipv6-icmp accept", ...open];
    const chain = (name: string, policy: string, rules: string[]) => `    chain ${name} {\n        type filter hook ${name} priority filter; policy ${policy};\n${rules.map((r) => `        ${r}\n`).join("")}    }\n`;
    plant(h.files, RULES, `#!/usr/sbin/nft -f\nflush ruleset\n\ntable inet filter {\n${chain("input", "drop", input)}${chain("forward", "drop", h.containers.length > 0 ? ['iifname "docker0" accept', 'oifname "docker0" ct state established,related accept'] : [])}${chain("output", "accept", [])}}\n`);
}

export interface Rule {
    chain: string;
    text: string;
}

export function rulesOf(h: Host): Rule[] {
    const file = h.files.find(RULES);
    if (file?.kind !== "file") return [];
    let chain = "";
    return textOf(file).split("\n").flatMap((line) => {
        const text = line.trim();
        chain = /^chain (\w+)/.exec(text)?.[1] ?? chain;
        return / (accept|drop|reject)$/.test(text) ? [{ chain, text }] : [];
    });
}
