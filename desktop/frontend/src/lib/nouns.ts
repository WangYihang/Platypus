import { type T, type TextKey, language, locale } from "@/i18n";

/** What tables and counts are of; common.json has them in every form. */
export type Noun = Extract<TextKey, `common:count.${string}`> extends `common:count.${infer N}` ? N : never;

/** "event", and "events" for any number but one. */
export const nameOf = (t: T, noun: Noun, count = 2) => t(`common:nouns.${noun}`, { count });

/** "1,234 events", or with the number written in another way "1,000+ events". */
export const counted = (t: T, noun: Noun, count: number, n: string | number = written(count)) =>
    t(`common:count.${noun}`, { count, n });

export const written = (n: number) => n.toLocaleString(locale("en-US"));

/** For a name put behind Chinese: Latin letters take a space, 加载 SSH 密钥. */
export const spaced = (what: string) => (language() === "zh-CN" && /^[\w"/]/.test(what) ? ` ${what}` : what);
