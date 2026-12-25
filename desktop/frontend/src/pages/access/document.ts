// The document of a role or a token, between its text and the form. The
// text is what is edited, checked and saved; the form reads it and writes
// it anew. The server decides what is right: this only has to know whether
// the form can show all of it.

export interface AccessDocument {
    $schema?: string;
    version: 1;
    kind: "role" | "token";
    slug?: string;
    name: string;
    description?: string;
    is_global?: boolean;
    is_project?: boolean;
    /** The user of the hosts as whom people with the role work; left out for the agent's. */
    host_user?: string;
    /** Slugs. Left out until somebody has chosen. */
    projects?: "all" | string[];
    /** Where a token may be used from; left out for anywhere. */
    addresses?: string[];
    permissions: string[];
    expires_in_days?: number;
}

export const NEW_TOKEN: AccessDocument = { version: 1, kind: "token", name: "", permissions: [], expires_in_days: 90 };
export const NEW_ROLE: AccessDocument = {
    version: 1,
    kind: "role",
    slug: "",
    name: "",
    is_global: false,
    is_project: true,
    permissions: [],
};

const isText = (v: unknown) => typeof v === "string";
const isFlag = (v: unknown) => typeof v === "boolean";
const isTexts = (v: unknown) => Array.isArray(v) && v.every(isText);

// In the order they are written in.
const FIELDS: Record<keyof AccessDocument, { of?: AccessDocument["kind"]; fits: (v: unknown) => boolean }> = {
    $schema: { fits: isText },
    version: { fits: (v) => v === 1 },
    kind: { fits: isText },
    slug: { of: "role", fits: isText },
    name: { fits: isText },
    description: { fits: isText },
    is_global: { of: "role", fits: isFlag },
    is_project: { of: "role", fits: isFlag },
    host_user: { of: "role", fits: isText },
    projects: { of: "token", fits: (v) => v === "all" || isTexts(v) },
    addresses: { of: "token", fits: isTexts },
    permissions: { fits: isTexts },
    expires_in_days: { of: "token", fits: (v) => typeof v === "number" },
};

/** The document in text, with files:* written out as the server does it, or
 *  null if the form could not show all of it. */
export function readDocument(text: string, kind: AccessDocument["kind"], all: readonly string[]): AccessDocument | null {
    let read: unknown;
    try {
        read = JSON.parse(text);
    } catch {
        return null;
    }
    if (!read || typeof read !== "object" || Array.isArray(read) || (read as AccessDocument).kind !== kind) return null;
    for (const [name, value] of Object.entries(read)) {
        const field = Object.hasOwn(FIELDS, name) ? FIELDS[name as keyof AccessDocument] : undefined;
        if (!field || (field.of && field.of !== kind) || !field.fits(value)) return null;
    }
    const doc = read as Partial<AccessDocument>;
    const permissions = writtenOut(doc.permissions ?? [], all);
    if (permissions.some((p) => !all.includes(p))) return null;
    return { ...doc, version: 1, kind, name: doc.name ?? "", permissions };
}

export function writeDocument(doc: AccessDocument): string {
    const ordered = Object.keys(FIELDS).map((name) => [name, doc[name as keyof AccessDocument]]);
    return JSON.stringify(Object.fromEntries(ordered.filter(([, value]) => value !== undefined)), null, 2);
}

/** The permissions a pattern such as files:* stands for now. */
export const matching = (pattern: string, all: readonly string[]) =>
    /^[a-z]+:\*$/.test(pattern) ? all.filter((p) => p.startsWith(pattern.slice(0, -1))) : [];

function writtenOut(permissions: readonly string[], all: readonly string[]): string[] {
    const out = permissions.flatMap((p) => (p.endsWith(":*") && matching(p, all).length ? matching(p, all) : p));
    return [...new Set(out)].sort();
}

/** The patterns in a text, or none while it is no document. */
export function patternsIn(text: string): string[] {
    try {
        const { permissions } = JSON.parse(text) as Partial<AccessDocument>;
        return isTexts(permissions) ? permissions!.filter((p) => p.endsWith(":*")) : [];
    } catch {
        return [];
    }
}
