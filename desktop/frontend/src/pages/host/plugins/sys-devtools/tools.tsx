import type { ServerColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { DeveloperTool } from "@/lib/api";
import { type T, t, word } from "@/i18n";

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
    make: "Make", // i18n-ignore: the name of the program
    cmake: "CMake",
    ninja: "Ninja",
};
const toolLabel = (tool: string) => TOOL_LABEL[tool] ?? tool;


/** What installed it: a version manager goes by its own name. */
export const sourceLabel = (d: DeveloperTool) => word("collected:tools.sources", d.source);

const secondary = "text-text-secondary";

export function toolColumns(t: T, types: Record<string, number>, users: readonly string[]): ServerColumn<DeveloperTool>[] {
    return [
        {
            id: "tool",
            header: t("collected:tools.tool"),
            primary: true,
            filter: { options: Object.keys(types).sort().map((value) => ({ value, label: toolLabel(value), count: types[value] })) },
            cell: (d) => (
                <span className="inline-flex flex-wrap items-center gap-2">
                    {toolLabel(d.tool)}
                    {d.default && <Badge>{t("collected:tools.default")}</Badge>}
                </span>
            ),
        },
        {
            id: "version",
            header: t("collected:tools.version"),
            phone: "beside",
            cell: (d) =>
                d.version ? (
                    <span className="font-mono wrap-anywhere">{d.version}</span>
                ) : (
                    <span className="text-text-muted">{t("collected:facts.unknown")}</span>
                ),
        },
        { id: "source", header: t("collected:tools.from"), phone: "left", className: secondary, cell: sourceLabel },
        {
            id: "user",
            header: t("collected:facts.homeOf"),
            phone: "right",
            className: secondary,
            filter: { chip: t("collected:facts.user"), single: true, mono: true, options: users.map((value) => ({ value })) },
            cell: (d) => (d.user ? <span className="font-mono wrap-anywhere">{d.user}</span> : t("collected:facts.system")),
        },
        {
            id: "path",
            header: t("collected:facts.path"),
            phone: "below",
            className: secondary,
            cell: (d) => <span className="font-mono text-xs wrap-anywhere">{d.path}</span>,
        },
    ];
}

/** One line per version: name, version, path, whose, default. */
export const toolLines = (tools: readonly DeveloperTool[]): string =>
    tools
        .map((d) =>
            [toolLabel(d.tool), d.version || t("collected:tools.copyUnknown"), d.path, d.user && `(${d.user})`, d.default && t("collected:tools.copyDefault")]
                .filter(Boolean)
                .join(" "),
        )
        .join("\n");
