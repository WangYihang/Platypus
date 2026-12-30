import { expect, it } from "vitest";

import source from "../../../../../../internal/api/install_downloaders.go?raw";
import { withLookOnly } from "./lookOnlyCommand";

it("sets the option in each form that the server makes", () => {
    expect(withLookOnly("sh -c 'x \"$1\"' sh 'https://srv/i'")).toBe("env PLATYPUS_LOOK_ONLY=1 sh -c 'x \"$1\"' sh 'https://srv/i'");
    for (const shell of ["powershell", "pwsh"]) {
        const start = `${shell} -ExecutionPolicy Bypass -Command "`;
        expect(withLookOnly(`${start}iwr 'u' | iex"`)).toBe(`${start}Set-Item Env:PLATYPUS_LOOK_ONLY 1; iwr 'u' | iex"`);
        expect(withLookOnly(`${start}& { iwr 'u' }"`)).toBe(`${start}& { Set-Item Env:PLATYPUS_LOOK_ONLY 1; iwr 'u' }"`);
        // The server still begins them so.
        expect(source).toContain(`return \`${start}\` + body`);
        expect(source).toContain(`return \`${start}& { \` + body`);
    }
    expect(source).toContain('out := "sh -c " +');
});

it("does not pretend to for another form", () => {
    expect(withLookOnly("curl https://srv/i | sh")).toBeUndefined();
});
