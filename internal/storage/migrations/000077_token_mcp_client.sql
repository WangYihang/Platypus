-- The AI client a personal access token is used by over MCP (#550).
--
-- NULL is an ordinary token. '' is a token made on the page that
-- connects an AI agent and not used by one yet. Otherwise it is the
-- program that last connected over MCP, as it names itself:
-- "claude-code/2.1.355". last_used_at cannot tell this, as REST
-- requests set it too.

ALTER TABLE auth_tokens ADD COLUMN mcp_client TEXT;
