// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { allFindingTexts, loadTexts, setLanguage } from "@/i18n";
import { checkText, findingText, findingsTitled } from "./findingText";

const sent = { title: "A title", description: "What is wrong.", remediation: "What to do.", evidence: "Where" };

describe("the texts of a finding", () => {
    beforeEach(() => loadTexts("findings"));
    afterEach(() => setLanguage("en-US"));

    it("are in English those that were sent", () => {
        expect(findingText("ssh_audit.root_login", sent)).toEqual(sent);
        expect(checkText("ssh.config", sent)).toEqual(sent);
    });

    it("are in Chinese by the id, and the evidence as it was sent", async () => {
        await setLanguage("zh-CN");
        const f = findingText("ssh_audit.root_login", sent);
        expect(f.title).toBe("root 可以通过 SSH 登录");
        expect(f.remediation).toContain("`PermitRootLogin no`");
        expect(f.evidence).toBe("Where");
    });

    it("are found by their Chinese title, of which the server knows only the English one", async () => {
        expect(findingsTitled("root")).toEqual([]);
        await setLanguage("zh-CN");
        expect(findingsTitled(" ssh 登录 ")).toContain("ssh_audit.root_login");
        expect(findingsTitled("json web")).toEqual(["*.jwt"]);
        expect(findingsTitled("未得到缓解")).toContain("kernel.mitigations.*");
        expect(findingsTitled("name}}")).toEqual([]);
        expect(findingsTitled(" ")).toEqual([]);
    });

    // The server takes 100 ids. A longer search finds no more than any one of
    // its characters.
    it("are never too many for the server", async () => {
        await setLanguage("zh-CN");
        const characters = new Set(Object.values(allFindingTexts()).flatMap((f) => Array.from(f.title ?? "")));
        expect(Math.max(...[...characters].map((c) => findingsTitled(c).length))).toBeLessThanOrEqual(100);
    });

    it("stay as they were sent for an unknown id", async () => {
        await setLanguage("zh-CN");
        for (const id of ["ssh_audit.from_tomorrow", "22/tcp", "/", ""]) expect(findingText(id, sent)).toEqual(sent);
    });

    it("are put together for ids with a part that differs", async () => {
        await setLanguage("zh-CN");
        const leak = findingText("cloud.aws.gitleaks.jwt", sent);
        expect(leak.title).toBe("JSON Web Token");
        expect(leak.description).toContain("aws-cli");
        expect(findingText("kernel.mitigations.spectre_v2", sent).title).toBe("CPU 漏洞 spectre_v2 未得到缓解");
        expect(findingText("autostart.other", sent).remediation).toBe("升级服务端。");
        // A rule the UI does not know yet, of an auditor that it does.
        expect(findingText("cloud.aws.gitleaks.new", sent)).toMatchObject({ title: "A title", description: leak.description });
    });

    it("name the file in what to do about a leak", async () => {
        await setLanguage("zh-CN");
        const remediation = (id: string, location: string) => findingText(id, { ...sent, location }).remediation;
        expect(remediation("cloud.aws.world_readable", "/home/a/$&{{path}}.txt")).toContain("`chmod 600 '/home/a/$&{{path}}.txt'`");
        expect(remediation("webapp.config.world_readable", "/srv/it's;id:1")).toContain("`chmod 640 '/srv/it'\\''s;id:1'`");
        const unshown = remediation("ssh.private_keys.unencrypted_private", "/home/a/.ssh/k\u0015id");
        expect(unshown).toContain("`ssh-keygen -p -f <path>`");
        expect(unshown).toMatch(/这里用 `<path>` 代替。.*Tab/);
        expect(remediation("shell.history.gitleaks.jwt", "/root/.bash_history:12")).toContain("从 /root/.bash_history 中");
    });

    it("keep the note on the confidence, in English if it is unknown", async () => {
        await setLanguage("zh-CN");
        const description = (id: string, note: string) => findingText(id, { ...sent, description: `Wrong.\n\n${note}` }).description;
        expect(description("ssh_audit.root_login", "Confidence: low. sshd -T")).toMatch(/\n\n可信度：低。/);
        expect(description("hardware.oom_kills", "Confidence: low. Hm.")).toMatch(/\n\nConfidence: low\. Hm\.$/);
        expect(description("ssh_audit.root_login", "Another note.")).toMatch(/\n\nAnother note\.$/);
    });

    it("of a check are its own, or those of the finding that is a check of its own", async () => {
        await setLanguage("zh-CN");
        expect(checkText("fs.path_writable", sent).title).toBe("PATH 中任何用户都可写的目录");
        expect(findingText("fs.path_writable", sent).title).toBe("PATH 中有任何用户都可写的目录");
        expect(checkText("ssh_audit.root_login", sent).title).toBe("root 可以通过 SSH 登录");
    });
});
