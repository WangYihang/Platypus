// @vitest-environment jsdom
import { afterEach, expect, it } from "vitest";

import { loadTexts, setLanguage } from "@/i18n";
import zh from "@/i18n/locales/zh-CN/plugins.json";
import { pluginAbout, pluginName } from "./pluginName";

const MANIFESTS = import.meta.glob("../../../../plugins/system/*/plugin.yaml", { query: "?raw", import: "default", eager: true });

afterEach(() => setLanguage("en-US"));

it("names and describes every plugin that comes with the server in both languages, and leaves others", async () => {
    await loadTexts("plugins");
    const own = { id: "com.example.sys-databases-linux", name: "Databases" };
    const ours = { id: "com.platypus.sys-databases-linux", name: "Databases (PostgreSQL, MySQL, Redis)" };
    expect(pluginName(ours)).toBe("Databases");
    await setLanguage("zh-CN");
    expect(pluginName(ours)).toBe("数据库");
    expect(pluginName(own)).toBe("Databases");
    const families = Object.keys(MANIFESTS).map((path) => path.split("/").at(-2)!.replace(/-(linux|darwin|windows)$/, ""));
    expect(Object.keys(zh.name).sort()).toEqual([...new Set(families)].sort());
    expect(Object.keys(zh.about).sort()).toEqual(Object.keys(zh.name).sort());
});

it("takes the texts that a plugin by others brings, and its English where it has none", async () => {
    const plugin = { id: "io.github.ann.disk", name: "Disk", description: "Fills up.", translations: { zh: { name: "磁盘" } } };
    expect([pluginName(plugin), pluginAbout(plugin)]).toEqual(["Disk", "Fills up."]);
    await setLanguage("zh-CN");
    expect([pluginName(plugin), pluginAbout(plugin)]).toEqual(["磁盘", "Fills up."]);
    // Ours are described by the web UI alone.
    expect(pluginName({ ...plugin, id: "com.platypus.sys-databases-linux" })).toBe("数据库");
});
