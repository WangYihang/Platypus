import { Link2, Square, SquareCheck } from "lucide-react";
import { type ComponentProps, useMemo } from "react";
import ReactMarkdown, { type Components, type ExtraProps } from "react-markdown";
import { Link } from "react-router-dom";
import remarkGfm from "remark-gfm";

import { type Guide, type Pictures, REPOSITORY } from "../../../vite/guides/types";
import { guideNodes } from "./markdownNodes";
import CopyButton from "@/components/CopyButton";
import { Table } from "@/components/ui/table";
import { GITHUB_URL } from "@/lib/siteLinks";
import { useT } from "@/i18n";

type Props<Tag extends keyof React.JSX.IntrinsicElements> = ComponentProps<Tag> & ExtraProps;
type Part = NonNullable<ExtraProps["node"]>["children"][number];

const wordsOf = (part: Part): string => (part.type === "text" ? part.value : part.type === "element" ? part.children.map(wordsOf).join("") : "");

/** The text of a guide. `tag` is the version whose files on GitHub it links to. */
export default function GuideText({ guide, pictures, tag }: { guide: Guide; pictures: Pictures; tag: string }) {
    const components = useMemo(() => partsOf(pictures, tag), [pictures, tag]);
    return (
        <div className="guide-text">
            <ReactMarkdown skipHtml remarkPlugins={[remarkGfm, [guideNodes, guide.headings]]} components={components}>
                {guide.text}
            </ReactMarkdown>
        </div>
    );
}

function partsOf(pictures: Pictures, tag: string): Components {
    return {
        a: ({ href = "", children }) =>
            href.startsWith("/help/") ? (
                <Link to={href}>{children}</Link>
            ) : (
                <a href={onGitHub(href, tag)} target="_blank" rel="noreferrer">
                    {children}
                </a>
            ),
        img: ({ src, alt }) => <img alt={alt} loading="lazy" {...pictures[String(src)]} />,
        pre: Code,
        table: ({ children }) => <Table className="w-auto">{children}</Table>,
        // Only the boxes of a list to work through.
        input: ({ checked }) => (checked ? <SquareCheck className="inline size-4" /> : <Square className="inline size-4" />),
        h2: SectionHeading,
        h3: SectionHeading,
        h4: SectionHeading,
    };
}

/** "/@repository/blob/docs/api.md" at the tag of the version. */
function onGitHub(href: string, tag: string) {
    if (!href.startsWith(REPOSITORY)) return href;
    const [kind, ...path] = href.slice(REPOSITORY.length).split("/");
    return [GITHUB_URL, kind, tag, ...path].join("/");
}

function Code({ node, children }: Props<"pre">) {
    const t = useT();
    return (
        <div className="relative">
            <pre>{children}</pre>
            <div className="absolute top-2 right-2 rounded-md bg-rail">
                <CopyButton iconOnly label={t("help:copyCode")} text={node ? wordsOf(node).trimEnd() : ""} />
            </div>
        </div>
    );
}

function SectionHeading({ node, id, children }: Props<"h2">) {
    const t = useT();
    const Tag = (node?.tagName ?? "h2") as "h2" | "h3" | "h4";
    return (
        <Tag id={id} className="group">
            {children}
            <Link
                to={`#${id}`}
                aria-label={t("help:linkTo", { heading: node ? wordsOf(node) : "" })}
                className="ml-2 inline-block align-middle opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
            >
                <Link2 className="size-4 text-text-muted" />
            </Link>
        </Tag>
    );
}
