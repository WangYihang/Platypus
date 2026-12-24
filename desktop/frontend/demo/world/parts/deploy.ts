// How a new version comes to the containers of a host, as it looks in the terminal.

import type { Person } from "../people";
import { type Visit, visit } from "../visits";

export const pulled = (services: string[]) => [`[+] Pulling ${services.length}/${services.length}`, ...services.map((s) => ` \x1b[32m✔\x1b[0m ${s} Pulled`), ""].join("\n");
export const started = (services: string[]) => [`[+] Running ${services.length}/${services.length}`, ...services.map((s, i) => ` \x1b[32m✔\x1b[0m Container ${s}  \x1b[32mStarted\x1b[0m  ${(1.1 + i * 0.7).toFixed(1)}s`), ""].join("\n");

export interface Release {
    who: Person;
    /** The images are at this address, and go from one version to the other. */
    registry: string;
    from: string;
    to: string;
    title: (host: string) => string;
}

/** Services of the compose file, each with the name of its container. */
export const deploy = ({ who, registry, from, to, title }: Release, host: string, at: number, folder: string, services: Record<string, string>, health: [command: string, answer: string]): Visit => {
    const [names, containers] = [Object.keys(services), Object.values(services)];
    return visit(host, who, at, "platypus", [
        [5, `cd ${folder}`],
        [4, "grep image compose.yaml", names.map((s) => `    image: ${registry}/${s}:${from}\n`).join("")],
        [14, `sed -i 's/${from}/${to}/' compose.yaml`],
        [6, "docker compose pull -q && docker compose up -d", pulled(names) + started(names)],
        [31, "docker compose ps --format 'table {{.Name}}\\t{{.Status}}'", `NAME      STATUS\n${containers.map((c) => `${c.padEnd(9)} Up 24 seconds\n`).join("")}`],
        [9, ...health],
        [12, "exit"],
    ], { title: title(host) });
};
