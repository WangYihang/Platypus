import type { Heading } from "@/lib/guideText";

interface Node {
    type: string;
    value?: string;
    children?: Node[];
    data?: { hName?: string; hProperties?: Record<string, unknown> };
}

/** A plugin of remark: gives the headings their ids, and makes the only HTML
 *  that the guides use, <a id="…"></a>, a place that a link can lead to.
 *  All other HTML is left out (skipHtml). */
export const guideNodes = (headings: readonly Heading[]) => (root: Node) => {
    (root.children ?? []).filter((n) => n.type === "heading").forEach((n, i) => {
        n.data = { hProperties: { id: headings[i]?.id } };
    });
    anchors(root);
};

function anchors(node: Node) {
    const id = node.type === "html" && /^<a id="([\w-]+)">$/.exec(node.value ?? "")?.[1];
    if (id) {
        node.type = "text";
        node.value = "";
        node.data = { hName: "span", hProperties: { id } };
    }
    node.children?.forEach(anchors);
}
