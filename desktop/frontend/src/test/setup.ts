// Vitest setup, loaded for each test file via `setupFiles` in vitest.config.ts.

// i18n: tests render real components that call useTranslation. The
// production app initialises the i18next instance in main.tsx via a
// side-effect import, and each page its texts; tests never load main.tsx.
// They get every text, in English until they choose another language, and
// fail on a key or value that is missing.
import i18n from "i18next";

import { type Namespace, loadTexts } from "../i18n";

const texts = Object.keys(import.meta.glob("../i18n/locales/en-US/*.json")).map((f) => /(\w+)\.json$/.exec(f)![1]);
await loadTexts(...(texts as Namespace[]));
// What the tables in tests are of, in a copy: texts.test.ts checks the files.
const { nouns, count } = i18n.getResourceBundle("en-US", "common") as Record<string, object>;
i18n.addResourceBundle("en-US", "common", {
    nouns: { ...nouns, pet_one: "pet", pet_other: "pets" },
    count: { ...count, pet_one: "{{n}} pet", pet_other: "{{n}} pets" },
});
i18n.options.saveMissing = true;
i18n.options.missingKeyHandler = (_, ns, key) => {
    throw new Error(`No text for ${ns}:${key}`);
};
i18n.options.missingInterpolationHandler = (text: string, match: RegExpExecArray) => {
    throw new Error(`No value for ${match[0]} in "${text}"`);
};

// Loading these takes longer than most tests without a DOM.
if (typeof window !== "undefined") await import("./dom");
