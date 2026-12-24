import { expect, it } from "vitest";

import { nth } from "@/lib/list";

// What the server sends and takes is described once, in its Go code, and
// generated from there into schema.gen.ts. The files of this folder only
// give those types the names the UI uses. A type written by hand would be a
// second description that nothing compares with the server, so this list of
// those that are left may only get shorter.

const agentJSON = "the server passes on JSON of the agent and does not describe it";
const exceptions: Record<string, string> = {
    HostEnvSnapshot: agentJSON,
    HostEnvProcess: agentJSON,
    HostEnvFile: agentJSON,
    SecurityCheckResult: agentJSON,
    AuditorResult: agentJSON,
    AuditCoverage: agentJSON,
    BulkTaskRequest: "the request of a task as the server stores it: one of several",
    MarketplaceRefreshStatus: "described as any: it can also be the text never_synced",
    MarketplaceStatus: "holds a MarketplaceRefreshStatus",
    RestoreUpload: "the file, server and key of an upload, for the UI alone",
    ScopeApproval: "what the UI passes on from its approval dialog",
    Page: "what the UI makes of every paged answer",
};

/** Arguments of functions and query parameters are not types of the API. */
const argument = /(Args|Options|Opts|Query|Filter)$/;

const files = import.meta.glob<string>(["./**/*.ts", "!./**/*.gen.ts", "!./**/*.test.ts"], {
    query: "?raw",
    import: "default",
    eager: true,
});

it("has no other type of the API written by hand", () => {
    const written = Object.values(files).flatMap((text) =>
        [...text.matchAll(/^(?:export )?(?:interface (\w+)|type (\w+)(?:<.*?>)? = \{)/gm)].map((m) => m[1] ?? nth(m, 2)),
    );
    expect(written.filter((name) => !argument.test(name)).toSorted()).toEqual(Object.keys(exceptions).toSorted());
});
