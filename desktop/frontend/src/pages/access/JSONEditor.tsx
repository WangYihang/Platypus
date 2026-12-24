import { useMemo } from "react";
import CodeMirror from "@uiw/react-codemirror";
import { oneDark } from "@codemirror/theme-one-dark";

import { useT } from "@/i18n";

import { accessExtensions, type Word } from "./jsonExtensions";

interface Props {
    text: string;
    onChange: (text: string) => void;
    /** What is wrong, by the number of the line. */
    notes: ReadonlyMap<number, readonly string[]>;
    /** What can stand in quotes. */
    words: readonly Word[];
}

// JSONEditor is the text of a document. Tab leaves it, as anywhere else.
export default function JSONEditor({ text, onChange, notes, words }: Props) {
    const t = useT();
    const extensions = useMemo(() => accessExtensions(t("access:text"), notes, words), [t, notes, words]);
    return (
        <div className="overflow-hidden rounded-lg border border-border">
            <CodeMirror
                value={text}
                theme={oneDark}
                minHeight="20rem"
                indentWithTab={false}
                extensions={extensions}
                onChange={onChange}
                basicSetup={{ foldGutter: false }}
            />
        </div>
    );
}
