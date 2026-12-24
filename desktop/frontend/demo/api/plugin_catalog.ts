// The plugins that a server brings along, from the manifests of the product: 60 KB of text, so
// only the pages that list them load it.
const manifests = import.meta.glob<string>("../../../../plugins/system/*/plugin.yaml", { query: "?raw", import: "default", eager: true });

const value = (yaml: string, name: string) => new RegExp(`^${name}:\\s*(.+)$`, "m").exec(yaml)?.[1]?.replace(/^["']|["']$/g, "") ?? "";
/** The names in the block of the capabilities. */
const families = (yaml: string) => [...(/^capabilities:.*\n((?:(?: .*|#.*)?\n)*)/m.exec(yaml)?.[1] ?? "").matchAll(/^ {2}([a-z][\w.]*):/gm)].map(([, family]) => family!);

export const CATALOG = Object.values(manifests).map((yaml) => ({ id: value(yaml, "id"), name: value(yaml, "name"), version: value(yaml, "version"), capabilities: families(yaml) }));
