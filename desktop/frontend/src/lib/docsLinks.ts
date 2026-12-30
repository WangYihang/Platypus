/** The guides the UI links to: the page, on the website and under Help, and a
 *  section by its English heading. website/scripts/docs.test.ts looks them up
 *  in docs/, so this file imports nothing. */
export const GUIDES = {
    accessJSON: "api/#tokens-for-chosen-projects",
    backup: "backup/",
    backupPostgres: "backup/#postgresql-and-s3",
    certificate: "hardening/#tls",
    diskFull: "database/#when-the-disk-of-the-server-is-full",
    firstThings: "hardening/#do-these-first",
    joinKey: "join-key/#in-an-image",
    marketplace: "plugins/users/#setting-up-a-marketplace",
    marketplaceCopy: "plugins/users/#a-copy-without-internet",
    mcp: "mcp/",
    passkeys: "passkeys/#what-it-needs",
    objectStorage: "object-storage/#settings",
    replicas: "deploy-kubernetes/#several-replicas",
    roleJSON: "permissions/#roles-as-json",
    upgrade: "upgrading/",
    webhook: "alert-webhook/",
} as const;
export type Guide = keyof typeof GUIDES;

/** Where the website has the docs of a version: one place for v2.1.0, its
 *  repairs and its release candidates; those of main for any other build. */
export function docsPath(version: string | undefined): string {
    const minor = /^(v\d+\.\d+)\.\d+(-rc\.\d+)?$/.exec(version ?? "")?.[1];
    return minor ? `docs/${minor}` : "docs";
}
