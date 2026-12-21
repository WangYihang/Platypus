-- Keyset paging of the REST lists (#518).
--
-- Each list is read one page at a time in a fixed order and resumes
-- after the last row of the previous page. These indexes hold that
-- order, so a page reads its rows from the index instead of sorting
-- every row of the project first. With 5000 live hosts in a project,
-- a page of the host list sorted all 5000 on SQLite.
--
-- Transfers already page on idx_file_transfers_project_started.

CREATE INDEX idx_hosts_project_list
    ON hosts(project_id, COALESCE(hostname, ''), id) WHERE archived_at IS NULL;

CREATE INDEX idx_hosts_project_archived
    ON hosts(project_id, archived_at, id) WHERE archived_at IS NOT NULL;

CREATE INDEX idx_issued_certs_project_serial
    ON issued_certs(project_id, serial);

CREATE INDEX idx_enrollment_tokens_project_issued
    ON enrollment_tokens(project_id, issued_at, token_id);

CREATE INDEX idx_install_download_tokens_project_issued
    ON install_download_tokens(project_id, issued_at, download_id);
