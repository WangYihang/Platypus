import type { ComponentType } from "react";
import type { RouteObject } from "react-router-dom";

/** What the pages of another edition have besides those of the open one. Its
 *  build names the folder that takes the place of this one in
 *  PLATYPUS_EDITION_UI: index and plain, with the same exports.
 *  src/testing/edition is one for the tests. */
export interface Edition {
    /** Below the form of the sign-in page. from is the path to go to after. */
    SignIn?: ComponentType<{ server: string; from: string }>;
    /** Lines in the status bar for administrators. */
    Notices?: ComponentType;
    /** On the page about the server. */
    ServerCards?: ComponentType;
    /** Below /admin/, each with a line in adminNav. */
    adminRoutes?: readonly RouteObject[];
}
