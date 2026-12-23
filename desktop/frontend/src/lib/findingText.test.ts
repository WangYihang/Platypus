import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { loadTexts, setLanguage } from "@/i18n";
import { checkText, findingText } from "./findingText";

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

    it("stay as they were sent for an unknown id", async () => {
        await setLanguage("zh-CN");
        for (const id of ["ssh_audit.from_tomorrow", "22/tcp", "/", ""]) expect(findingText(id, sent)).toEqual(sent);
    });

    it("are put together for ids with a part that differs", async () => {
        await setLanguage("zh-CN");
        const leak = findingText("cloud.aws.gitleaks.jwt", sent);
        expect(leak.title).toBe("JSON Web Token");
        expect(leak.description).toContain("aws-cli");
        expect(findingText("kernel.mitigations.spectre_v2", sent).title).toBe("CPU 漏洞 spectre_v2 没有缓解措施");
        expect(findingText("autostart.other", sent).remediation).toBe("升级服务端。");
        // A rule the UI does not know yet, of an auditor that it does.
        expect(findingText("cloud.aws.gitleaks.new", sent)).toMatchObject({ title: "A title", description: leak.description });
    });

    it("name the file in what to do about a leak", async () => {
        await setLanguage("zh-CN");
        const remediation = (id: string, location: string) => findingText(id, { ...sent, location }).remediation;
        expect(remediation("cloud.aws.world_readable", "/home/a/$&.txt")).toContain("`chmod 600 /home/a/$&.txt`");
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
