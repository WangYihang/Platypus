/** Somebody who uses Platypus. */
export interface Person {
    id: string;
    name: string;
    fullName: string;
    role: "admin" | "operator" | "viewer";
    /** The account on the hosts, the address and the computer it comes from, and its key. */
    account: string;
    ip: string;
    computer: string;
    key: string;
}
