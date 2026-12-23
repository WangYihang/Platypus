// @vitest-environment node
import { describe, expect, it } from "vitest";

import baseline from "./designTokens.baseline.json";
import { nth } from "@/lib/list";

// src/style.css is the only place for colour and type-size values (#527),
// and the shared components are the only place for the elements they wrap
// (#528). designTokens.baseline.json lists what is still written elsewhere,
// per file; like complexity-baseline.json it may only shrink.
const SOURCES: Record<string, string> = import.meta.glob(["../**/*.{ts,tsx,css}", "!../**/*.test.{ts,tsx}"], {
    query: "?raw",
    import: "default",
    eager: true,
});
const STYLE = "../style.css";

const HUES =
    "red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose|slate|gray|zinc|neutral|stone";
const RULES: Record<string, RegExp> = {
    // #fff, #0a0a0a, rgb(…), hsl(…), oklch(…)
    colour: /["'`[\s:(]#(?:[0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})\b(?!\w)|\b(?:rgba?|hsla?|oklch|oklab)\(/gi,
    // Tailwind's own palette, which style.css switches off: text-red-500, bg-white
    paletteClass: new RegExp(`\\b(?:text|bg|border|ring|fill|stroke|from|via|to|outline|decoration)-(?:(?:${HUES})-\\d{2,3}|white|black)\\b`, "g"),
    // fontSize: 13, fontSize: "1rem", text-[11px]
    fontSize: /\bfontSize[=:]\s*\{?["'`]?[\d.]+|\btext-\[[\d.]+(?:px|rem|em)\]/g,
    // Tokens are var() and calc() strings: a unit, an alpha suffix or plain
    // arithmetic on one gives invalid CSS. ${space[2]}px, -radius.md, space[2] + 8
    tokenMaths: /\$\{(?:space\[[^\]]*\]|(?:radius|palette|font\.size)\.\w+)\}[\w%]|(?:^|[^\w.])-(?:space\[|radius\.)|\b(?:space\[[^\]]*\]|(?:radius|font\.size)\.\w+)\s*[-+*/]\s*[\w(]/g,
    // Use ui/button, ChoiceCard, Disclosure or ViewTabs.
    rawButton: /<button\b/g,
    // Use ui/input, ui/textarea, ui/checkbox, CheckboxLabel or OptionSelect.
    rawField: /<(?:input|select|textarea)\b/g,
    // Use ui/table.
    rawTable: /<table\b/g,
    // Use lib/clipboard through CopyButton.
    rawClipboard: /\bnavigator\.clipboard\b/g,
    // FormDialog, SecretDialog and ConfirmDialog cover a dialog with one
    // step; Button's loading and StateView cover waiting.
    dialogOrSpinner: /from "@\/components\/ui\/(?:dialog|spinner)"/g,
};

const stripComments = (code: string) => code.replace(/\/\*[\s\S]*?\*\//g, "").replace(/(^|\s)\/\/.*$/gm, "$1");

function scan(): Record<string, Record<string, number>> {
    const files = Object.entries(SOURCES)
        .filter(([file]) => file !== STYLE)
        .map(([file, source]) => [file.replace("../", ""), stripComments(source)] as const);
    const count = (pattern: RegExp) => files.map(([file, code]) => [file, code.match(pattern)?.length ?? 0] as const).filter(([, n]) => n > 0);
    return Object.fromEntries(Object.entries(RULES).map(([rule, pattern]) => [rule, Object.fromEntries(count(pattern))]));
}

describe("shared styles and components", () => {
    it("has no value or raw element beyond the baseline", () => {
        // Fewer is a difference too: lower the baseline with the fix.
        expect(scan()).toEqual(baseline);
    });

    // WCAG contrast of every text token on every surface it can sit on.
    it("keeps text readable on every surface", () => {
        const css = SOURCES[STYLE] ?? "";
        const luminance = (token: string) => {
            const hex = new RegExp(`--color-${token}: #([0-9a-f]{6});`).exec(css)?.[1];
            if (!hex) throw new Error(`--color-${token} is not a hex colour in style.css`);
            const light = (at: number) => {
                const c = parseInt(hex.slice(at, at + 2), 16) / 255;
                return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
            };
            return 0.2126 * light(0) + 0.7152 * light(2) + 0.0722 * light(4);
        };
        const contrast = (a: string, b: string) => {
            const [x, y] = [luminance(a), luminance(b)];
            return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
        };
        const pairs = ["rail", "main", "surface", "surface-hover"].flatMap((surface): [string, string][] =>
            ["text-primary", "text-secondary", "text-muted", "success", "warning", "danger", "info"].map((text) => [text, surface]),
        );
        pairs.push(["on-solid", "danger-solid"], ["on-solid", "info-solid"], ["brand-fg", "brand"]);
        pairs.push(...[...css.matchAll(/--color-(hue-\w+):/g)].map((m): [string, string] => ["brand-fg", nth(m, 1)]));
        const low = pairs.filter(([text, surface]) => contrast(text, surface) < 4.5);
        expect(low.map(([text, surface]) => `${text} on ${surface}: ${contrast(text, surface).toFixed(2)}`)).toEqual([]);
    });
});
