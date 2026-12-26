import type { ComponentType, ReactNode } from "react";
import type { RouteObject } from "react-router-dom";

/** What the pages of another edition have besides those of the open one. Its
 *  build names the folder that takes the place of this one in
 *  PLATYPUS_EDITION_UI: index and plain, with the same exports.
 *  src/testing/edition is one for the tests. Guides of its own, for Help, are in
 *  docs/ beside that folder: vite/guides/prepare.ts. */
export interface Edition {
    /** Below the form of the sign-in page and that of the first steps. from is the path to go to after. */
    SignIn?: ComponentType<{ server: string; from: string }>;
    /** Pages for people who are not signed in. */
    publicRoutes?: readonly RouteObject[];
    /** First under Account, Sign-in. */
    AccountCards?: ComponentType;
    /** Around the card that changes the password: nothing, for who has none. */
    OwnPassword?: ComponentType<{ children: ReactNode }>;
    /** Where the password is asked for again: children is its field, for who
     *  has one. onProof takes what stands in for it (lib/proof.ts), and
     *  proof is that, until the server refuses it. */
    PasswordAgain?: ComponentType<{ children: ReactNode; proof?: string; onProof: (proof: string) => void }>;
    /** Lines in the status bar for administrators. */
    Notices?: ComponentType;
    /** On the page about the server. */
    ServerCards?: ComponentType;
    /** Below /admin/, each with a line in adminNav. */
    adminRoutes?: readonly RouteObject[];
}
