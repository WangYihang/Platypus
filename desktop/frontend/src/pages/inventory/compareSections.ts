import type { Noun } from "@/lib/nouns";

// The sections of a host comparison, as the server names them.
export interface CompareSection {
    value: string;
    label: string;
    /** One row, in lower case. */
    noun: Noun;
    /** What the search box looks in. */
    search: string;
    /** The view of a host that has the same data. */
    view: string;
    /** The rows have names of ours, not machine values. */
    prose?: true;
    /** What a row belongs to. */
    group?: string;
    /** Read from the agents only when someone asks for it. */
    onRequest?: true;
    /** What the hosts' time says, where it is not a collection. */
    seen?: true;
    /** Why no host has data, where that can be. */
    whenEmpty?: string;
    /** What to say when the hosts have data, but no row comes of it. */
    none?: string;
}

const collected = "It is collected when the agent connects, on a schedule, and with “Collect now” in the host's own view.";
const onRequest = "It is not collected automatically. An operator can read it from the hosts with “Read now”.";

export const SECTIONS: readonly CompareSection[] = [
    { value: "facts", label: "Facts", noun: "fact", search: "facts", view: "info", seen: true, prose: true },
    { value: "tags", label: "Tags", noun: "tag", search: "tags", view: "info", none: "None of these hosts has a tag" },
    {
        value: "environment",
        label: "Environment",
        noun: "variable",
        search: "variables, processes and files",
        view: "environment",
        group: "Process or file",
        whenEmpty: collected,
    },
    { value: "processes", label: "Processes", noun: "process", search: "process names", view: "processes", whenEmpty: collected },
    { value: "ssh", label: "SSH", noun: "setting", search: "settings", view: "ssh", group: "Applies to", whenEmpty: collected },
    {
        value: "packages",
        label: "Packages",
        noun: "package",
        search: "packages",
        view: "packages",
        onRequest: true,
        whenEmpty: onRequest,
    },
    {
        value: "services",
        label: "Services",
        noun: "service",
        search: "services",
        view: "services",
        onRequest: true,
        whenEmpty: onRequest,
    },
    {
        value: "listeners",
        label: "Listening ports",
        noun: "port",
        search: "ports",
        view: "network",
        onRequest: true,
        whenEmpty: onRequest,
    },
];
