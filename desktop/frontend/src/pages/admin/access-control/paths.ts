export const ROLES_PATH = "/admin/access-control";
export const NEW_ROLE_PATH = `${ROLES_PATH}/new-role`;
export const rolePath = (slug: string) => `${ROLES_PATH}/roles/${encodeURIComponent(slug)}`;
