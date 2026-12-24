export const TOKENS_PATH = "/account/tokens";
export const NEW_TOKEN_PATH = `${TOKENS_PATH}/new`;
export const tokenPath = (id: string) => `${TOKENS_PATH}/${encodeURIComponent(id)}`;
