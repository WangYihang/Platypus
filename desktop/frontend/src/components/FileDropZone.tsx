import {
    DragEvent,
    ReactNode,
    useCallback,
    useRef,
    useState,
} from "react";

import { font, palette, radius, space } from "../layout/theme";
import { useT } from "@/i18n";

interface Props {
    children: ReactNode;
    /**
     * Fired when files are dropped onto the zone. Receives a real
     * `File[]` (already extracted from DataTransfer.files) so the
     * caller doesn't need to know about the DnD API. Empty drops
     * (no files in the transfer) skip the callback.
     */
    onDrop: (files: File[], data: DataTransfer) => void;
    /** Fired when files come over the zone. */
    onEnter?: () => void;
    /** What stands over it then, if not the usual text. */
    message?: ReactNode;
    /** When true the overlay never appears and drops are ignored. */
    disabled?: boolean;
}

/**
 * FileDropZone shows an overlay while files are dragged over its children and gives them to
 * onDrop. Other drags, such as text, are ignored.
 *
 * Enter and leave are counted, as every child fires its own; a boolean would flicker.
 * dragOver needs preventDefault, or the browser opens the file.
 */
export default function FileDropZone({ children, onDrop, onEnter, message, disabled }: Props) {
    const t = useT();
    const [active, setActive] = useState(false);
    const counter = useRef(0);

    const isFileDrag = useCallback((ev: DragEvent) => {
        const types = ev.dataTransfer?.types;
        if (!types) return false;
        // types is a DOMStringList in some browsers — check both shapes.
        for (let i = 0; i < types.length; i++) {
            if (types[i] === "Files") return true;
        }
        return false;
    }, []);

    const handleEnter = useCallback(
        (ev: DragEvent) => {
            if (disabled) return;
            if (!isFileDrag(ev)) return;
            ev.preventDefault();
            counter.current += 1;
            setActive(true);
            if (counter.current === 1) onEnter?.();
        },
        [disabled, isFileDrag, onEnter],
    );

    const handleOver = useCallback(
        (ev: DragEvent) => {
            if (disabled) return;
            if (!isFileDrag(ev)) return;
            // Required to fire onDrop on the same element. Without
            // preventDefault here, the browser falls back to default
            // file-handling and our drop handler is never called.
            ev.preventDefault();
            if (ev.dataTransfer) {
                ev.dataTransfer.dropEffect = "copy";
            }
        },
        [disabled, isFileDrag],
    );

    const handleLeave = useCallback(
        (ev: DragEvent) => {
            if (disabled) return;
            if (!isFileDrag(ev)) return;
            counter.current = Math.max(0, counter.current - 1);
            if (counter.current === 0) setActive(false);
        },
        [disabled, isFileDrag],
    );

    const handleDrop = useCallback(
        (ev: DragEvent) => {
            if (disabled) return;
            if (!isFileDrag(ev)) return;
            ev.preventDefault();
            counter.current = 0;
            setActive(false);
            const files: File[] = [];
            const list = ev.dataTransfer?.files;
            if (list) {
                for (let i = 0; i < list.length; i++) {
                    const f = list.item(i);
                    if (f) files.push(f);
                }
            }
            if (files.length > 0) onDrop(files, ev.dataTransfer);
        },
        [disabled, isFileDrag, onDrop],
    );

    return (
        <div
            onDragEnter={handleEnter}
            onDragOver={handleOver}
            onDragLeave={handleLeave}
            onDrop={handleDrop}
            style={{ position: "relative", height: "100%" }}
        >
            {children}
            {active ? (
                <div
                    style={{
                        position: "absolute",
                        inset: 0,
                        display: "flex",
                        alignItems: "center",
                        justifyContent: "center",
                        background: palette.infoSoft,
                        border: `2px dashed ${palette.info}`,
                        borderRadius: radius.md,
                        pointerEvents: "none",
                        zIndex: 50,
                    }}
                >
                    <div
                        style={{
                            background: palette.surface,
                            border: `1px solid ${palette.border}`,
                            borderRadius: radius.md,
                            padding: `${space[3]} ${space[5]}`,
                            color: palette.textPrimary,
                            fontSize: font.size.sm,
                            fontWeight: 500,
                        }}
                    >
                        {message ?? t("common:dropFiles")}
                    </div>
                </div>
            ) : null}
        </div>
    );
}
