import { FilterError } from "./errors.ts";

/** Chooses hosts. A host must match all that is set. */
export interface Filter {
    /** Tags that the host has: role=web, or role for any value. */
    tags?: string[];
    /** A part of its name, ID, address or system. */
    text?: string;
    /** online, offline, pending or rejected, or several with commas. */
    status?: string;
}

/** For a call that changes something on every host. */
export interface FilterForMany extends Filter {
    /** Says that every host is meant. */
    all?: boolean;
}

/**
 * Refuses what the server would ignore, such as "role=" from a variable that is
 * not set: it would reach more hosts than meant.
 */
export function check({ tags = [], text = "" }: Filter): void {
    for (const tag of tags) {
        const [key = "", value] = split(tag);
        if (!key.trim() || value === "") throw new FilterError(`the tag ${JSON.stringify(tag)} has no value; write role=web, or role for any value`);
    }
    if (text && !text.trim()) throw new FilterError("the text is blank");
}

function split(tag: string): [string, string?] {
    const i = tag.indexOf("=");
    return i < 0 ? [tag] : [tag.slice(0, i), tag.slice(i + 1)];
}

export function checkForMany(filter: FilterForMany): void {
    const empty = !filter.tags?.length && !filter.text && !filter.status;
    if (empty && !filter.all) throw new FilterError("the filter is empty; use { all: true } if every host is meant");
    if (!empty && filter.all) throw new FilterError("all goes with nothing else");
    check(filter);
}

/** How the activity log shows it. */
export function describe({ tags = [], text, status }: Filter): string {
    const parts = tags.map((tag) => `tag:${tag}`);
    if (text) parts.push(`text:${text}`);
    if (status) parts.push(`status:${status}`);
    return parts.join(",") || "all";
}

/** Splits at the commas. */
export const values = (text: string | undefined): string[] | undefined => (text ? text.split(",") : undefined);
