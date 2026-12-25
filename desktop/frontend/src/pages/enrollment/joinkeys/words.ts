import type { JoinKey } from "@/lib/api";

/** The words of a text field that takes a list. */
export const words = (text: string) => text.split(/[\s,;]+/).filter(Boolean);

/** "env=prod" as a tag; without "=" it has no value. */
export function tagOf(word: string) {
    const [key = "", ...value] = word.split("=");
    return value.length > 0 ? { key, value: value.join("=") } : { key };
}

export const tagText = ({ key, value }: JoinKey["tags"][number]) => (value ? `${key}=${value}` : key);
