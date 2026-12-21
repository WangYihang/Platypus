-- Command history pages without a sort (#480).
--
-- One host's history (CommandHistoryRepo.List) and a project's
-- (CommandHistoryRepo.Search) are read newest first, ordered by
-- occurred_at_unix, first_seen_at_unix, entry_index and id. The indexes
-- of 000047 and 000055 cover only the first two, so each page sorted
-- every entry sharing a sort time, and a page at offset N sorted all N
-- entries before it. Bash keeps no timestamps by default, so all the
-- entries of one collection share one sort time. On SQLite, with one
-- host of 50 000 entries, the first page took 45 ms and with these
-- indexes takes 3 ms; the last page of a 1000-host search of 100 000
-- entries went from 115 ms to 12 ms.
--
-- idx_host_command_history_host_time and _project_time are prefixes of
-- these and now redundant; dropping them is left to a contract-phase
-- migration.

CREATE INDEX idx_host_command_history_host_order
    ON host_command_history(host_id, occurred_at_unix, first_seen_at_unix, entry_index, id);

CREATE INDEX idx_host_command_history_project_order
    ON host_command_history(project_id, occurred_at_unix, first_seen_at_unix, entry_index, id);
