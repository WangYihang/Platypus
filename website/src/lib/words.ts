// The words of a page that exists in both languages: src/i18n/<page>.en.yaml
// and <page>.zh.yaml, with the names in braces filled in. .texts.json has them
// all (scripts/texts.ts), so that a key that is not in the English file does not
// compile.
import texts from "../../.texts.json" with { type: "json" };
import { must } from "./util.ts";
import { type Lang, ZH } from "./i18n.ts";

type Texts = typeof texts.en;
// A key of the English that the Chinese does not have does not compile either.
const byLang: Record<Lang, Texts> = { en: texts.en, [ZH]: texts.zh };
/** The words of one page, such as Words<"compatibility">. */
export type Words<Page extends keyof Texts> = Texts[Page];

type Values = Readonly<Record<string, unknown>>;
/** Fills in names in braces, with a space between a Latin and a Chinese word. */
export const fill = (text: string, values: Values) =>
    text.replace(/\{(\w+)\}/g, (_, k) => String(must(values[k], `"${text}": the value of ${k}`))).replace(/(\w)(?=[\u4e00-\u9fff])|([\u4e00-\u9fff])(?=\w)/g, "$& ");

type Tree = { [key: string]: Tree | string | undefined } | (Tree | string)[];
function each(of: Tree, change: (text: string) => string) {
    for (const [k, v] of Object.entries(of)) {
        if (typeof v === "string") Reflect.set(of, k, change(v));
        else if (v) each(v, change);
    }
}
function filled<Page extends keyof Texts>(page: Page, lang: Lang, value: (name: string, all: string) => string): Texts[Page] {
    const own = structuredClone(byLang[lang][page]);
    each(own, (text) => text.replace(/\{(\w+)\}/g, (all, name) => value(name, all)));
    return own;
}
/** The words of a page. A name without a value stays, for the page to fill in. */
export const words = <Page extends keyof Texts>(page: Page, lang: Lang, values: Readonly<Record<string, string | number>> = {}) =>
    filled(page, lang, (name, all) => String(values[name] ?? all));
/** The words of the first page, where every name must have a value. */
export const landing = (lang: Lang, values: Readonly<Record<string, string>>) =>
    filled("landing", lang, (name) => must(values[name], `landing: {${name}}`));
