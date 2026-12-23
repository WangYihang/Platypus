/** T, with some fields described more narrowly than the server's
 * description can: data an agent sends that the server only passes on,
 * or the keys of a map. The compiler refuses a field that T does not
 * have, or one that contradicts it. */
export type Refine<T, U extends { [K in keyof U]: K extends keyof T ? T[K] : never }> = Omit<T, keyof U> & U;
