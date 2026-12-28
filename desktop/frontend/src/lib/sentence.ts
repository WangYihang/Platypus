import { findingTexts, translated, word } from "@/i18n";

import type { Sentence } from "./api/schema.gen";
import { changeTitle, detailText, reasonText } from "./detailText";
import { findingText } from "./findingText";
import { severityLabel } from "./severity";

// Sentences are translated only for Chinese.
const list = (names: string) => names.replaceAll(", ", "、");

/** The names of values that are words themselves, lists or details. */
const WORDS: Record<string, (id: string) => string> = {
    severity: severityLabel,
    item: (id) => word("alerts:item", id),
    kind: (id) => word("inventory:kind", id),
    finding: (id) => findingText<{ title?: string }>(id, {}).title ?? id,
    detail: detailText,
    reason: reasonText,
    error: reasonText,
    names: list,
    hosts: list,
    // i18n-ignore: how often, after an address
    addresses: (all) => list(all).replace(/ \((\d+)\)/g, "（$1 次）"),
};

/** A text of the server in the user's language. In English, and when one of
 *  its sentences has no text or lacks a value, it is the one that was sent. */
export function sentences(sent: string, text: readonly Sentence[] = []): string {
    const out: string[] = [];
    let whole = true;
    for (const { code, values = {} } of text) {
        const known = code === "finding" ? findingText<{ title?: string }>(values.id ?? "", {}).title : findingTexts("findings:sentence", code)?.text;
        if (!known) return sent;
        out.push(
            known.replace(/\{\{(\w+)\}\}/g, (_: string, name: string) => {
                const value = values[name];
                if (value === undefined) whole = false;
                if (value !== undefined && code === "item_new") return changeTitle(value);
                return value === undefined ? "" : (WORDS[name]?.(value) ?? value);
            }),
        );
    }
    return (whole && out.join("")) || sent;
}

/** The name of an alert rule. The one that its kind gives it is translated. */
export const ruleName = (kind: string, name: string, isDefault?: boolean) => (isDefault ? translated("alerts:kind", kind, name) : name);
