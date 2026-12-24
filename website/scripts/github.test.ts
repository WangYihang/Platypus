import assert from "node:assert/strict";
import { test } from "node:test";
import { headersFor } from "./github.ts";

const sent = (url: string, token?: string) => new Headers(headersFor(url, token)).get("authorization");

test("the token goes to GitHub's API and nowhere else", () => {
    assert.equal(sent("https://api.github.com/repos/a/b", "github_pat_1a\n"), "Bearer github_pat_1a");
    for (const url of ["http://api.github.com/", "https://github.com/a/b", "https://api.github.com.example.com/", "https://api.opencollective.com/"]) assert.equal(sent(url, "github_pat_1a"), null);
});

test("without a token, or with something that is none, the question is anonymous", () => {
    for (const token of ["", " ", "two words", "a\nb"]) assert.equal(sent("https://api.github.com/", token), null);
});
