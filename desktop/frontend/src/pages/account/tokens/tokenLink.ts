import { type AccessDocument, NEW_TOKEN, readDocument } from "@/pages/access/document";

import { NEW_TOKEN_PATH } from "./paths";

// A link fills in the form for a new token: #<document as JSON, URL-encoded>.
// What is after # is sent to no server. A link never chooses the projects,
// and only a person creates the token: whoever made the link may mean harm.

/** The address of the form with this document in it, without its projects. */
export function tokenLink(server: string, doc: AccessDocument): string {
    const { $schema: _, projects: __, ...rest } = doc;
    return `${server}${NEW_TOKEN_PATH}#${encodeURIComponent(JSON.stringify(rest))}`;
}

/** The document in a link, or null if the form cannot show all of it: then
 *  it may have a limit that is not known here, and nothing is filled in. */
export function documentFromLink(hash: string, allPermissions: readonly string[]): AccessDocument | null {
    let text: string;
    try {
        text = decodeURIComponent(hash.replace(/^#/, ""));
    } catch {
        return null;
    }
    const doc = readDocument(text, "token", allPermissions);
    if (!doc) return null;
    const { projects: _, $schema: __, ...rest } = doc;
    return { ...NEW_TOKEN, ...rest };
}
