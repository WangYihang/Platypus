// How the first page shows who changed the code.
import type { Contributor } from "./data.ts";
import type { Shown } from "./sponsors.ts";
import type { Words } from "./words.ts";

/** Everybody with what they did, if both the number and the year are known. */
export const withCommits = (people: Contributor[], t: Words<"landing">["people"]): Shown[] => people.map(({ commits, first, maintainer, ...p }) => ({
    ...p,
    note: maintainer ? t.maintainer : undefined,
    did: commits && first ? (commits === 1 ? t.commit : t.commits).replace("[n]", String(commits)).replace("[year]", first) : undefined,
}));
