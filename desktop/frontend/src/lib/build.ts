export interface Build {
    version: string;
    edition?: string;
}

/** What a server runs, to compare: an edition counts its own builds of one version. */
export const buildOf = ({ version, edition }: Build) => (edition ? `${version} ${edition}` : version);

// The server reports its version with or without the "v" of its tag.
export const versionLabel = (v: string) => `v${v.replace(/^v+/, "")}`;

/** The version for people: "v2.8.0", or "v2.8.0 (Example 1)" with an edition. */
export const fullVersion = ({ version, edition }: Build) =>
    versionLabel(version) + (edition ? ` (${edition.charAt(0).toUpperCase()}${edition.slice(1).replace(".", " ")})` : "");
