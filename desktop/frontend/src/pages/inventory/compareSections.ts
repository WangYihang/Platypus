import type { TextKey } from "@/i18n";
import type { NonEmpty } from "@/lib/list";
import type { Noun } from "@/lib/nouns";

// The sections of a host comparison, as the server names them.
export interface CompareSection {
    value: string;
    label: TextKey;
    /** One row, in lower case. */
    noun: Noun;
    /** What the search box looks in. */
    search: TextKey;
    /** The view of a host that has the same data. */
    view: string;
    /** The rows have names of ours, not machine values. */
    prose?: true;
    /** What a row belongs to. */
    group?: TextKey;
    /** Read from the agents only when someone asks for it. */
    onRequest?: true;
    /** What the hosts' time says, where it is not a collection. */
    seen?: true;
    /** Why no host has data, where that can be. */
    whenEmpty?: TextKey;
    /** What to say when the hosts have data, but no row comes of it. */
    none?: TextKey;
}

export const SECTIONS: NonEmpty<CompareSection> = [
    {
        value: "facts",
        label: "inventory:compare.section.facts",
        noun: "fact",
        search: "inventory:compare.search.facts",
        view: "info",
        seen: true,
        prose: true,
    },
    {
        value: "tags",
        label: "inventory:compare.section.tags",
        noun: "tag",
        search: "inventory:compare.search.tags",
        view: "info",
        none: "inventory:compare.noTag",
    },
    {
        value: "environment",
        label: "inventory:compare.section.environment",
        noun: "variable",
        search: "inventory:compare.search.environment",
        view: "environment",
        group: "inventory:compare.processOrFile",
        whenEmpty: "inventory:compare.collected",
    },
    {
        value: "processes",
        label: "inventory:compare.section.processes",
        noun: "process",
        search: "inventory:compare.search.processes",
        view: "processes",
        whenEmpty: "inventory:compare.collected",
    },
    {
        value: "ssh",
        label: "inventory:compare.section.ssh",
        noun: "setting",
        search: "inventory:compare.search.ssh",
        view: "ssh",
        group: "inventory:compare.appliesTo",
        whenEmpty: "inventory:compare.collected",
    },
    {
        value: "packages",
        label: "inventory:compare.section.packages",
        noun: "package",
        search: "inventory:compare.search.packages",
        view: "packages",
        onRequest: true,
        whenEmpty: "inventory:compare.onRequest",
    },
    {
        value: "services",
        label: "inventory:compare.section.services",
        noun: "service",
        search: "inventory:compare.search.services",
        view: "services",
        onRequest: true,
        whenEmpty: "inventory:compare.onRequest",
    },
    {
        value: "listeners",
        label: "inventory:compare.section.listeners",
        noun: "port",
        search: "inventory:compare.search.listeners",
        view: "network",
        onRequest: true,
        whenEmpty: "inventory:compare.onRequest",
    },
];
