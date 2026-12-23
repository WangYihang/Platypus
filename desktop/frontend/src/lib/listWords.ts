import { locale } from "@/i18n";

// listWords joins names as a sentence does: "a, b and c".
export function listWords(items: readonly string[], last: "and" | "or" = "and"): string {
    const type = last === "and" ? "conjunction" : "disjunction";
    return new Intl.ListFormat(locale("en-GB"), { type }).format(items);
}
