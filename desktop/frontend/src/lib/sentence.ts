import { findingTexts, translated, word } from "@/i18n";

import { findingText } from "./findingText";
import { severityLabel } from "./severity";

/** A sentence that the server wrote in English, by code and values. */
export interface Sentence {
    code: string;
    values?: Record<string, string>;
}

/** The names of values that are words themselves. */
const WORDS: Record<string, (id: string) => string> = {
    severity: severityLabel,
    item: (id) => word("alerts:item", id),
    kind: (id) => word("inventory:kind", id),
};

/** A text of the server in the user's language. In English, and when one of
 *  its sentences has no text, it is the one that was sent. */
export function sentences(sent: string, text: readonly Sentence[] = []): string {
    const out: string[] = [];
    for (const { code, values = {} } of text) {
        const known = code === "finding" ? findingText<{ title?: string }>(values.id, {}).title : findingTexts("findings:sentence", code)?.text;
        if (!known) return sent;
        out.push(known.replace(/\{\{(\w+)\}\}/g, (_: string, name: string) => WORDS[name]?.(values[name]) ?? values[name]));
    }
    return out.join("") || sent;
}

/** The name of an alert rule. The one that its kind gives it is translated. */
export const ruleName = (kind: string, name: string, isDefault?: boolean) => (isDefault ? translated("alerts:kind", kind, name) : name);
