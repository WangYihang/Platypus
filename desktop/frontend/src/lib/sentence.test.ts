// @vitest-environment jsdom
import { afterEach, expect, it } from "vitest";

import { loadTexts, setLanguage } from "@/i18n";
import { nth } from "@/lib/list";

import { ruleName, sentences } from "./sentence";

afterEach(() => setLanguage("en-US"));

const found = [
    { code: "found_by_scan" },
    { code: "was_severity", values: { severity: "high" } },
];
const sent = "Found by the security scan. It was high before.";

it("says a text of the server in the language of the user, by its codes", async () => {
    await loadTexts("alerts", "findings", "inventory");
    expect(sentences(sent, found)).toBe(sent);

    await setLanguage("zh-CN");
    expect(sentences(sent, found)).toBe("由安全扫描发现。之前的严重程度是高。");
    expect(sentences("New: 12 ports", [{ code: "items_new", values: { count: "12", item: "port" } }])).toBe("新增 12 个端口");
    expect(sentences("SSH login as root", [{ code: "finding", values: { id: "ssh.permit_root_login" } }])).toMatch(/\p{Script=Han}/u);
});

it("keeps what was sent when a code or a value is missing or unknown", async () => {
    await loadTexts("findings");
    await setLanguage("zh-CN");
    expect(sentences(sent)).toBe(sent);
    expect(sentences(sent, [nth(found, 0), { code: "of_a_newer_server" }])).toBe(sent);
    expect(sentences(sent, [{ code: "was_severity" }])).toBe(sent);
});

it("translates the name of a rule only when its kind gave it", async () => {
    await loadTexts("alerts");
    await setLanguage("zh-CN");
    expect(ruleName("host_offline", "Host offline", true)).toBe("主机离线");
    expect(ruleName("host_offline", "Racks in Berlin")).toBe("Racks in Berlin");
});
