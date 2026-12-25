export const API = "api-reference";

/** The group in the address below /help/, "" for the overview, none for a guide. */
export const apiGroup = (slug: string) => (slug === API ? "" : slug.startsWith(`${API}/`) ? slug.slice(API.length + 1) : undefined);

export const apiPath = (group?: string, operation?: string) => `/help/${API}${group ? `/${group}` : ""}${operation ? `#${operation}` : ""}`;
