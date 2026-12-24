/** Somebody of the project. The visitor is ada. */
export interface Person {
    id: string;
    name: string;
    role: "admin" | "operator" | "viewer";
    /** The account on the hosts, and the address and the key it comes with. */
    account: string;
    ip: string;
    key: string;
}

export const ADA: Person = { id: "user-ada", name: "ada", role: "admin", account: "ada", ip: "198.51.100.77", key: "SHA256:m3QpXw8rTnVb5LkYc0ZsHd9JfGa2EuKi7RoNx4BtWqM" };
export const BEN: Person = { id: "user-ben", name: "ben", role: "operator", account: "deploy", ip: "198.51.100.82", key: "SHA256:Rw9sPd3KxVn6Hq1ZyTb8GmJc5FuLa0EoXi7QtNk2BvY" };
export const CHLOE: Person = { id: "user-chloe", name: "chloe", role: "viewer", account: "", ip: "198.51.100.91", key: "" };
export const PEOPLE = [ADA, BEN, CHLOE];
