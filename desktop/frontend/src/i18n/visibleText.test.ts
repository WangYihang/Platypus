// @vitest-environment node
import { parseSync } from "vite";
import { describe, expect, it } from "vitest";

import { type Node, SOURCES } from "./sources";
import untranslated from "./untranslated.json";
import { visibleText } from "./visibleText";

const inCode = (code: string) => {
    const { program, module } = parseSync("x.tsx", code, { lang: "tsx" });
    return visibleText({ code, program: program as unknown as Node, module });
};

describe("text written in the code", () => {
    it.each([
        ["<p>No hosts</p>", ["No hosts"]],
        ["<p>{n} hosts</p>", ["hosts"]],
        ['<Input placeholder="name" />', ["name"]],
        ["<b aria-label={open ? `Hide ${x}` : 'Show'} />", ["Hide", "Show"]],
        ['const c = { header: "user" };', ["user"]],
        ['toast.error("save: " + e);', ["save:"]],
        ["const s = `${n} of the hosts`;", ["of the hosts"]],
        ['throw new Error("Not connected");', ["Not connected"]],
    ])("is found: %s", (code, texts) => expect(inCode(code)).toEqual(texts));

    it.each([
        '<p>{t("hosts:title")}</p>',
        '<p className="flex on top">SSH · 5 ms</p>',
        '<code title="/etc/passwd">Docker</code>',
        'if (e.key === "Enter") f(cn("hidden for now"));',
        'type A = "Not found";',
        '// i18n-ignore: a shell command\nconst c = "Run as root";',
    ])("is not: %s", (code) => expect(inCode(code)).toEqual([]));

    // untranslated.json lists the files that still have some. Take a file
    // out when it is done; none may be added.
    it("is only in the files listed as untranslated", () => {
        const found = [...SOURCES].flatMap(([file, source]) => {
            const texts = visibleText(source);
            return texts.length > 0 ? [[file, texts] as const] : [];
        });
        const added = Object.fromEntries(found.filter(([file]) => !untranslated.includes(file)));
        expect(added, "write these texts into src/i18n/locales").toEqual({});
        const files = found.map(([file]) => file);
        expect(untranslated.filter((f) => !files.includes(f)), "done: take them out of untranslated.json").toEqual([]);
    });
});
