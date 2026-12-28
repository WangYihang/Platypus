// @vitest-environment jsdom
import { afterEach, expect, it } from "vitest";

import { loadTexts, setLanguage } from "@/i18n";

// As text: the build of the server image checks the types without this file.
import changes from "../../../../internal/translate/testdata/changes.json?raw";
import stored from "../../../../internal/translate/testdata/details.json?raw";
import { changeTitle, detailText, reasonText } from "./detailText";

const examples = JSON.parse(stored) as Record<string, string>;

afterEach(() => setLanguage("en-US"));

// The server is tested with the same examples, which have every form.
it("says the details of problems as the server does", async () => {
    await loadTexts("findings");
    expect(detailText("12 corrected errors")).toBe("12 corrected errors");
    await setLanguage("zh-CN");
    expect(Object.fromEntries(Object.keys(examples).map((sent) => [sent, detailText(sent)]))).toEqual(examples);
    expect(detailText("No file matches /b/*.gz.")).toBe("没有文件匹配 /b/*.gz。");
    expect(detailText("mds: Vulnerable: no microcode.")).toBe("mds: Vulnerable: no microcode.");
    expect(reasonText("permission denied")).toBe("没有权限");
    expect(reasonText("it broke; permission denied")).toBe("it broke; permission denied");
});

it("says what changed as the server does", async () => {
    await setLanguage("zh-CN");
    const titles = JSON.parse(changes) as Record<string, string>;
    expect(Object.fromEntries(Object.keys(titles).map((sent) => [sent, changeTitle(sent)]))).toEqual(titles);
    expect(reasonText("File /etc/motd")).toBe("File /etc/motd");
});
