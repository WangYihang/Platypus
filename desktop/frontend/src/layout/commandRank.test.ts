import { describe, expect, it } from "vitest";

import { type Command, rankCommands } from "./commandRank";

const cmd = (label: string, more: Partial<Command> = {}): Command => ({
    id: label,
    group: "Pages",
    label,
    run: () => {},
    ...more,
});
const labels = (commands: Command[], q: string) => rankCommands(commands, q).map((c) => c.label);

describe("rankCommands", () => {
    const all = [
        cmd("Open terminal on web-fra-01"),
        cmd("web-fra-01", { hint: "192.0.2.11" }),
        cmd("web-fra-011"),
        cmd("Hosts", { keywords: "fleet machines" }),
        cmd("Members", { hint: "Settings" }),
    ];

    it("puts the best match first, whatever the order", () => {
        expect(labels(all, "web-fra-01")).toEqual(["web-fra-01", "web-fra-011", "Open terminal on web-fra-01"]);
        expect(labels(all, "terminal")).toEqual(["Open terminal on web-fra-01"]);
        expect(labels(all, "web term")).toEqual(["Open terminal on web-fra-01"]);
    });

    it("prefers the page that is named in full", () => {
        const pages = [cmd("cache-01: SSH tools"), cmd("cache-01: SSH")];
        expect(labels(pages, "cache ssh")).toEqual(["cache-01: SSH", "cache-01: SSH tools"]);
        expect(labels(pages, "cache ssh t")).toEqual(["cache-01: SSH tools"]);
    });

    it("finds keywords and hints", () => {
        expect(labels(all, "FLEET")).toEqual(["Hosts"]);
        expect(labels(all, "192.0.2")).toEqual(["web-fra-01"]);
        expect(labels(all, "settings mem")).toEqual(["Members"]);
    });

    it("takes punctuation literally and shows everything for nothing", () => {
        expect(labels(all, "(")).toEqual([]);
        expect(labels(all, " ")).toHaveLength(all.length);
    });
});
