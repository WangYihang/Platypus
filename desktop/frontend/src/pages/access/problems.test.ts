import { expect, it } from "vitest";

import { problemText } from "./problems";

it("says the values of the server in words of its own", () => {
    const say = (code: string, value: string) => problemText({ path: "", code, value, message: "" }, () => "");
    expect(say("out_of_range", "1 to 365")).toBe("This must be from 1 to 365.");
    expect(say("too_large", "50 addresses")).toBe("Too large: the limit is 50 addresses.");
    expect(say("too_large", "64 KiB")).toBe("Too large: the limit is 64 KiB.");
    expect(say("syntax", "invalid character '\"' after object key:value pair")).toMatch(/^This is not valid JSON: " is not expected here/);
    expect(say("syntax", "unexpected end of JSON input")).toBe("This is not valid JSON: the end is missing.");
});
