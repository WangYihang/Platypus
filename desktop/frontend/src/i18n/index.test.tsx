import { act, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import Trans from "./Trans";
import { clockTime, fromNow, fromNowPrecise } from "@/lib/time";
import { listWords } from "@/lib/listWords";
import { language, locale, preferred, setLanguage, startLanguage, t, useT, word } from ".";

beforeEach(() => localStorage.clear());
afterEach(() => act(() => setLanguage("en-US")));

const browser = (languages: string[]) => Object.defineProperty(navigator, "languages", { value: languages, configurable: true });

describe("the language", () => {
    it.each([
        [["zh-CN", "en"], "zh-CN"],
        [["zh"], "zh-CN"],
        [["zh-Hant-TW", "en-US"], "zh-CN"],
        [["en-GB", "zh-CN"], "en-US"],
        [["fr-FR", "zh-CN", "en"], "zh-CN"],
        [["fr-FR"], "en-US"],
        [[], "en-US"],
    ])("of a browser that prefers %j is %s", (languages, expected) => expect(preferred(languages)).toBe(expected));

    it("is the browser's until the user chooses, and that is not remembered", async () => {
        browser(["zh-CN"]);
        await startLanguage();
        expect(language()).toBe("zh-CN");
        expect(document.documentElement.lang).toBe("zh-CN");
        browser(["en-US"]);
        await startLanguage();
        expect(language()).toBe("en-US");
        expect(document.documentElement.lang).toBe("en");
    });

    it("is what the user chose, whatever the browser prefers", async () => {
        browser(["en-US"]);
        await setLanguage("zh-CN");
        await startLanguage();
        expect(language()).toBe("zh-CN");
    });

    it("is the last one chosen when two are chosen at once", async () => {
        await Promise.all([setLanguage("zh-CN"), setLanguage("en-US")]);
        expect(language()).toBe("en-US");
    });
});

describe("texts", () => {
    function Example() {
        const t = useT();
        return (
            <p>
                {t("common:language")} <Trans k="onboarding:adminCreated.description" parts={{ mono: <code /> }} />
            </p>
        );
    }

    it("follow a change of the language on an open page", async () => {
        render(<Example />);
        expect(screen.getByText(/^Language/)).toBeInTheDocument();
        await act(() => setLanguage("zh-CN"));
        expect(screen.getByText(/^语言/)).toBeInTheDocument();
        expect(screen.getByText("<数据目录>/bootstrap.secret").tagName).toBe("CODE");
    });

    it("have words for what the server sends, or show it as it is", async () => {
        await setLanguage("zh-CN");
        expect(word("security:severity", "critical")).toBe("严重");
        expect(word("security:severity", "new.kind")).toBe("new.kind");
        expect(word("security:severity", "toString", "A title")).toBe("A title");
    });

    it("have times, numbers and lists as the language writes them", async () => {
        const now = new Date("2026-12-23T12:00:00");
        const before = new Date("2026-12-09T08:05:00");
        expect(clockTime(before, now)).toBe("9 Dec, 08:05");
        expect(fromNowPrecise(new Date(+now - 3_780_000), now)).toBe("1h 3m ago");
        expect(listWords(["a", "b", "c"], "or")).toBe("a, b or c");
        expect(locale("en-GB")).toBe("en-GB");
        expect(locale()).toBeUndefined();
        await setLanguage("zh-CN");
        expect(clockTime(before, now)).toBe("12月9日 08:05");
        expect(clockTime(now, now)).toBe("今天 12:00");
        expect(fromNowPrecise(new Date(+now - 3_780_000), now)).toBe("1 小时 3 分钟前");
        expect(fromNow(new Date(Date.now() - 3 * 3_600_000))).toBe("3 小时前");
        expect(listWords(["a", "b", "c"])).toBe("a、b和c");
        expect(locale("en-GB")).toBe("zh-CN");
    });

    it("may be empty in one language only", async () => {
        expect(t("common:space")).toBe(" ");
        await setLanguage("zh-CN");
        expect(t("common:space")).toBe("");
    });

    it("fail in a test when a value is missing", () => {
        expect(() => t("common:time.ago")).toThrow(/No value/);
    });
});
