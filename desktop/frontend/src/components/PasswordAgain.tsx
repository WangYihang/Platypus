import type { ReactNode } from "react";

import { edition } from "@edition/index";

interface Props {
    /** The field for the password. */
    children: ReactNode;
    proof?: string;
    onProof: (proof: string) => void;
}

/** Where the password is asked for again: its field, or what an edition has. */
export default function PasswordAgain({ children, ...proof }: Props) {
    return edition.PasswordAgain ? <edition.PasswordAgain {...proof}>{children}</edition.PasswordAgain> : children;
}
