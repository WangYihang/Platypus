/** A version of a package as it is shown: an epoch of 0 is the same as none. */
export const packageVersion = (version = "") => version.replace(/^0:/, "");
