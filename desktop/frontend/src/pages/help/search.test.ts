import { expect, it } from "vitest";

import type { Guide } from "../../../vite/guides/types";
import { search, sections } from "./search";

const guide = (slug: string, title: string, text: string, ...headings: string[]): Guide => ({
    slug, title, lang: "en", text, headings: headings.map((h) => ({ depth: 2, text: h, id: h.toLowerCase() })),
});
const all = sections([{ title: "Use", guides: [
    guide("alerts", "Alerts", "Intro with a [backup](/help/backup) word.\n\n## Mutes\n\n| A | B |\n|---|---|\n| `quiet` | **hours** |\n", "Mutes"),
    guide("backup", "Backup", "Copy the data.\n\n## 恢复\n\n停止服务端，再恢复备份。\n", "恢复"),
] }]);
const found = (query: string) => search(all, query).map((h) => h.to);

it("finds the sections with all words, titles first", () => {
    expect(found("backup")).toEqual(["/help/backup", "/help/alerts", "/help/backup#恢复"]);
    expect(found("QUIET mutes")).toEqual(["/help/alerts#mutes"]);
    expect(found("quiet data")).toEqual([]);
    expect(found("恢复备份")).toEqual(["/help/backup#恢复"]);
    expect(found("  ")).toEqual([]);
});

it("shows the words without Markdown", () => {
    expect(search(all, "hours")[0]).toEqual({ to: "/help/alerts#mutes", guide: "Alerts", heading: "Mutes", excerpt: "A B quiet hours" });
    expect(search(all, "word")[0]!.excerpt).toBe("Intro with a backup word.");
});
