import type { CSSProperties, ReactNode } from "react";

import { font } from "../layout/theme";

interface Props {
    // Optional so this component composes with i18next's <Trans
    // components={{ mono: <Mono /> }} />, which injects children at
    // render time. Direct callers always pass them explicitly.
    children?: ReactNode;
    size?: keyof typeof font.size;
    color?: string;
    style?: CSSProperties;
}

// Mono marks a machine value: IP, port, ID, hash, path, command,
// version. Everything else, numbers included, is Geist Sans.
export default function Mono({ children, size = "xs", color, style }: Props) {
    return (
        <span
            style={{
                fontFamily: font.mono,
                fontSize: font.size[size],
                color,
                ...style,
            }}
        >
            {children}
        </span>
    );
}
