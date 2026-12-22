import { describe, expect, it } from "vitest";

import type { DeveloperTool } from "@/lib/api";

import { sourceLabel, toolLines } from "./tools";

const tool = (over: Partial<DeveloperTool>): DeveloperTool => ({
    tool: "python", version: "3.12.3", path: "/usr/bin/python3.12", source: "package", user: "", default: false, ...over,
});

describe("developer tools", () => {
    it("are copied with one line per version", () => {
        const own = tool({ version: "3.13.0", path: "/home/ada/.pyenv/versions/3.13.0", source: "pyenv", user: "ada", default: true });
        expect(toolLines([tool({}), own, tool({ tool: "kubectl", version: "", path: "/usr/local/bin/kubectl", source: "program" })])).toBe(
            "Python 3.12.3 /usr/bin/python3.12\n" +
                "Python 3.13.0 /home/ada/.pyenv/versions/3.13.0 (ada) default\n" +
                "kubectl unknown /usr/local/bin/kubectl",
        );
    });

    it("name a version manager as it names itself", () => {
        expect(sourceLabel(tool({ source: "pyenv" }))).toBe("pyenv");
        expect(sourceLabel(tool({}))).toBe("Package");
    });
});
