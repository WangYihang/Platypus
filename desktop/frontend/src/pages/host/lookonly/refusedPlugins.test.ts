import { expect, it } from "vitest";

import gate from "../../../../../../internal/agent/lookonly/gate.go?raw";
import { refusedPlugin } from "./refusedPlugins";

/** The plugins that one of the agent's two tables names. */
const table = (name: string) => {
    const body = gate.split(`var ${name} = `)[1]!.split("\n}\n")[0]!;
    return [...body.matchAll(/^\t"(com\.platypus\.[\w-]+)":/gm)].map((m) => m[1]!);
};

it("are those of which the agent allows no method", () => {
    const [allowed, refused] = [table("allowedPluginMethods"), table("refusedPluginMethods")];
    expect(allowed.length).toBeGreaterThan(20);
    expect(allowed.filter(refusedPlugin)).toEqual([]);
    expect(refused.filter((id) => !allowed.includes(id) && !refusedPlugin(id))).toEqual([]);
    expect(refusedPlugin("com.example.other")).toBe(false);
});
