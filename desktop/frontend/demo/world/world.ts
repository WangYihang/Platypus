import type { ProjectData } from "./contract";
import { world } from "./current";
import { build } from "./fleet";
import type { Host } from "./host";
import { catchUp } from "./live";
import { OPENED } from "./time";

/** The hosts, as new each time. */
export function newFleet(): Host[] {
    const hosts = world.projects.flatMap((p) => p.hosts.map((row) => ({ p, row }))).map(({ p, row }, i) => build(p, row, i));
    catchUp(hosts, OPENED);
    return hosts;
}

/** The hosts that the API and the terminal share. A reload makes them again. */
export const fleet: Host[] = newFleet();

export const hostByID = (id = "") => fleet.find((h) => h.id === id || h.agentID === id);
export const projectOf = (id = ""): ProjectData => world.projects.find((p) => p.id === id) ?? world.projects[0]!;
export const hostsIn = (project = "") => fleet.filter((h) => h.project.id === project);

/** Those that every page can say something about: the checks beyond the basics are for Linux. */
export const linuxIn = (project = "") => hostsIn(project).filter((h) => h.linux);

/** Something that each project has of its own, made when it is first asked for. */
export function perProject<T>(make: (project: ProjectData) => T): (id?: string) => T {
    const made = new Map<string, T>();
    return (id = "") => {
        const project = projectOf(id);
        if (!made.has(project.id)) made.set(project.id, make(project));
        return made.get(project.id)!;
    };
}
