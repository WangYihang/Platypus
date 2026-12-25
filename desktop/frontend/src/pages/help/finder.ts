import type { Language } from "@/i18n";
import { loadGuides } from "./guides";
import { type Hit, search, sections } from "./search";

/** Finds in the guides of a language, for what does not show them. */
export async function guideFinder(language: Language): Promise<(query: string) => Hit[]> {
    const all = sections((await loadGuides[language]()).groups);
    return (query) => search(all, query);
}
