-- Per-project agent log forwarding level (#418): the minimum level
-- of agent and plugin log lines agents forward to the server. The
-- server pushes it to connected agents whenever it changes. Default
-- 'warn': warnings and errors reach the central log without an
-- opt-in, routine info / debug chatter stays on the host.
ALTER TABLE projects ADD COLUMN log_forward_level TEXT NOT NULL DEFAULT 'warn'
    CHECK (log_forward_level IN ('off', 'error', 'warn', 'info', 'debug'));
