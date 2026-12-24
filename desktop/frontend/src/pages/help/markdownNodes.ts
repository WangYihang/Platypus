import { CODE_LANGUAGES, type Heading } from "@/lib/guideText";

interface Node {
    type: string;
    value?: string;
    lang?: string | null;
    children?: Node[];
    data?: { hName?: string; hProperties?: Record<string, unknown> };
}

/** A plugin of remark: gives the headings their ids, puts the same code in several
 *  languages into one <div data-languages>, and makes the only HTML
 *  that the guides use, <a id="…"></a>, a place that a link can lead to.
 *  All other HTML is left out (skipHtml). */
export const guideNodes = (headings: readonly Heading[]) => (root: Node) => {
    (root.children ?? []).filter((n) => n.type === "heading").forEach((n, i) => {
        n.data = { hProperties: { id: headings[i]?.id } };
    });
    codeTabs(root);
    anchors(root);
};

function codeTabs(root: Node) {
    const groups: Node[][] = [];
    for (const node of root.children ?? []) {
        const last = groups.at(-1);
        const inTabs = (n?: Node) => n?.type === "code" && CODE_LANGUAGES[n.lang ?? ""] !== undefined;
        if (last && inTabs(last[0]) && inTabs(node) && !last.some((n) => n.lang === node.lang)) last.push(node);
        else groups.push([node]);
    }
    root.children = groups.map((group) =>
        group.length === 1
            ? group[0]!
            : { type: "codeTabs", children: group, data: { hName: "div", hProperties: { dataLanguages: group.map((n) => n.lang).join(" ") } } },
    );
}

function anchors(node: Node) {
    const id = node.type === "html" && /^<a id="([\w-]+)">$/.exec(node.value ?? "")?.[1];
    if (id) {
        node.type = "text";
        node.value = "";
        node.data = { hName: "span", hProperties: { id } };
    }
    node.children?.forEach(anchors);
}
