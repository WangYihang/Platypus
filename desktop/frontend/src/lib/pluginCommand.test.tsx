import { afterEach, expect, it } from "vitest";

import { loadTexts, setLanguage } from "@/i18n";
import { pluginCommand } from "./pluginCommand";

afterEach(() => setLanguage("en-US"));

// As internal/pluginbundle/commands_test.go has them.
const LINES: [line: string, chinese: string][] = [
    [
        `sizes, as user postgres, up to 8 s: /usr/bin/psql (or /usr/local/bin/psql) (or '/opt/a b/psql') -c "SELECT 'x (or y)'"`,
        `sizes，以用户 postgres 的身份执行，最长 8 秒：/usr/bin/psql （或 /usr/local/bin/psql） （或 '/opt/a b/psql'） -c "SELECT 'x (or y)'"`,
    ],
    ["nginx-version, as the user of the agent, up to 5 s: /usr/sbin/nginx -V", "nginx-version，以运行 agent 的用户身份执行，最长 5 秒：/usr/sbin/nginx -V"],
    ["/usr/bin/tool, as user root", "/usr/bin/tool, as user root"],
];

it.each(LINES)("%s", async (line, chinese) => {
    await loadTexts("plugins");
    expect(pluginCommand(line)).toBe(line);
    await setLanguage("zh-CN");
    expect(pluginCommand(line)).toBe(chinese);
});
