import { json } from "@codemirror/lang-json";
import { EditorState, type Extension, type Range } from "@codemirror/state";
import { Decoration, EditorView, WidgetType } from "@codemirror/view";

// What the editor needs to know about the document beside its text.

/** A mistake, under the line it is in. */
class Note extends WidgetType {
    constructor(readonly texts: readonly string[]) {
        super();
    }

    override eq(other: Note) {
        return this.texts.join("\n") === other.texts.join("\n");
    }

    override toDOM() {
        const box = document.createElement("div");
        box.className = "cm-access-note";
        for (const text of this.texts) box.appendChild(document.createElement("div")).textContent = text;
        return box;
    }
}

const theme = EditorView.theme({
    ".cm-access-line": { backgroundColor: "var(--color-danger-soft)" },
    ".cm-access-note": {
        padding: "2px 6px 4px",
        color: "var(--color-danger)",
        fontFamily: "var(--font-sans)",
        whiteSpace: "normal",
    },
});

/** Marks each line that has notes, and shows them below it. */
function marks(notes: ReadonlyMap<number, readonly string[]>): Extension {
    return EditorView.decorations.compute(["doc"], (state) => {
        const out: Range<Decoration>[] = [];
        for (const [number, texts] of notes) {
            if (number > state.doc.lines) continue;
            const line = state.doc.line(number);
            out.push(
                Decoration.line({ class: "cm-access-line" }).range(line.from),
                Decoration.widget({ widget: new Note(texts), block: true, side: 1 }).range(line.to),
            );
        }
        return Decoration.set(out, true);
    });
}

export interface Word {
    label: string;
    detail?: string;
}

// The part of the completion's context that is used here.
interface Asked {
    matchBefore: (before: RegExp) => { from: number; text: string } | null;
}

/** Offers words inside of quotes. */
const complete = (words: readonly Word[]) =>
    EditorState.languageData.of(() => [
        {
            autocomplete: (asked: Asked) => {
                const typed = asked.matchBefore(/"[\w:*-]*$/);
                return typed && { from: typed.from + 1, options: words, validFor: /^[\w:*-]*$/ };
            },
        },
    ]);

export const accessExtensions = (label: string, notes: ReadonlyMap<number, readonly string[]>, words: readonly Word[]): Extension[] => [
    json(),
    EditorView.lineWrapping,
    EditorView.contentAttributes.of({ "aria-label": label }),
    theme,
    marks(notes),
    complete(words),
];
