import { expect, it } from "vitest";

import { split } from "./found";

it("takes the text as it is, not as a pattern", () => {
    expect(split("a.b(c and A.B(C, not aXb(c", "a.b(c")).toEqual(["", "a.b(c", " and ", "A.B(C", ", not aXb(c"]);
});
