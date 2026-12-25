import type { RoleChoice } from "@/lib/api";

const role = (slug: string, name: string, assignable = true): RoleChoice => ({
    slug,
    name,
    description: `About ${name}.`,
    assignable,
    displays: slug === "admin" || slug === "boss",
    enrolls: slug === "admin" || slug === "boss",
});

// The roles the server offers a caller who may give all but "boss".
export const ROLE_CHOICES: RoleChoice[] = [
    role("admin", "Admin"),
    role("operator", "Operator"),
    role("viewer", "Viewer"),
    role("ops", "On call"),
    role("boss", "Boss", false),
];
