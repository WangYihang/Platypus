import { Fragment, type ReactElement, type ReactNode, cloneElement, createElement } from "react";

import { type TextKey, useT } from ".";

interface Props {
    k: TextKey;
    values?: Record<string, string | number>;
    /** The elements by their tag in the text: "Run <code>ls</code>". */
    parts: Record<string, ReactElement>;
}

/** A text with elements in it. That of react-i18next reads all of HTML, for
 *  which it adds 4 kB to every page. */
export default function Trans({ k, values = {}, parts }: Props) {
    const t = useT();
    // The values come after the tags are found: they may look like one.
    const fill = (text: string) => text.replace(/\{\{(\w+)\}\}/g, (_, name: string) => String(values[name] ?? ""));
    const read = (text: string): ReactNode => {
        const found = /<(\w+)(?:\/>|>(.*?)<\/\1>)/s.exec(text);
        if (!found) return fill(text);
        const [tag, name = "", inner] = found;
        const part = parts[name];
        return createElement(
            Fragment,
            null,
            fill(text.slice(0, found.index)),
            part ? (inner === undefined ? part : cloneElement(part, undefined, read(inner))) : tag,
            read(text.slice(found.index + tag.length)),
        );
    };
    return read(t(k, { ...values, skipInterpolation: 1 }));
}
