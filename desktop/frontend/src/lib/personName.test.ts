// @vitest-environment jsdom
import { afterEach, expect, it } from "vitest";

import { setLanguage, t } from "@/i18n";

import { personName } from "./personName";

afterEach(() => setLanguage("en-US"));

it("marks deleted people and nobody else", async () => {
    expect(personName(t, "ada")).toBe("ada");
    expect(personName(t, "ada (deleted)")).toBe("ada (deleted)");
    expect(personName(t, "ada (deleted 1f3a9c2b)")).toBe("ada (deleted)");
    expect(personName(t, "")).toBe("a deleted user");
    expect(personName(t, undefined, "—")).toBe("—");
    await setLanguage("zh-CN");
    expect(personName(t, "ada (deleted 1f3a9c2b)")).toBe("ada（已删除）");
});
