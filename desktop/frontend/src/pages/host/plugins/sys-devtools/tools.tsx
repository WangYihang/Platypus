import type { ServerColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { DeveloperTool } from "@/lib/api";

const TOOL_LABEL: Record<string, string> = {
    python: "Python",
    node: "Node.js",
    go: "Go",
    rust: "Rust",
    java: "Java",
    dotnet: ".NET",
    ruby: "Ruby",
    php: "PHP",
    perl: "Perl",
    git: "Git",
    docker: "Docker",
    podman: "Podman",
    helm: "Helm",
    terraform: "Terraform",
    gcc: "GCC",
    clang: "Clang",
    make: "Make",
    cmake: "CMake",
    ninja: "Ninja",
};
const toolLabel = (tool: string) => TOOL_LABEL[tool] ?? tool;

const SOURCE_LABEL: Record<string, string> = {
    package: "Package",
    directory: "Own directory",
    program: "Program without a package",
};
/** What installed it: a version manager goes by its own name. */
export const sourceLabel = (t: DeveloperTool) => SOURCE_LABEL[t.source] ?? t.source;

const secondary = "text-text-secondary";

export function toolColumns(types: Record<string, number>, users: readonly string[]): ServerColumn<DeveloperTool>[] {
    return [
        {
            id: "tool",
            header: "Tool",
            primary: true,
            filter: { options: Object.keys(types).sort().map((value) => ({ value, label: toolLabel(value), count: types[value] })) },
            cell: (t) => (
                <span className="inline-flex flex-wrap items-center gap-2">
                    {toolLabel(t.tool)}
                    {t.default && <Badge>Default</Badge>}
                </span>
            ),
        },
        {
            id: "version",
            header: "Version",
            phone: "beside",
            cell: (t) =>
                t.version ? <span className="font-mono wrap-anywhere">{t.version}</span> : <span className="text-text-muted">Unknown</span>,
        },
        { id: "source", header: "From", phone: "left", className: secondary, cell: sourceLabel },
        {
            id: "user",
            header: "Home of",
            phone: "right",
            className: secondary,
            filter: { chip: "User", single: true, mono: true, options: users.map((value) => ({ value })) },
            cell: (t) => (t.user ? <span className="font-mono wrap-anywhere">{t.user}</span> : "System"),
        },
        {
            id: "path",
            header: "Path",
            phone: "below",
            className: secondary,
            cell: (t) => <span className="font-mono text-xs wrap-anywhere">{t.path}</span>,
        },
    ];
}

/** One line per version: name, version, path, whose, default. */
export const toolLines = (tools: readonly DeveloperTool[]): string =>
    tools
        .map((t) => [toolLabel(t.tool), t.version || "unknown", t.path, t.user && `(${t.user})`, t.default && "default"].filter(Boolean).join(" "))
        .join("\n");
