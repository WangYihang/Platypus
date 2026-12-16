-- Fleet card view scaling (#435): a per-project revision of the host
-- list, so GET /projects/:pid/hosts can answer an unchanged poll with
-- 304 Not Modified without loading the hosts, and the server can push
-- "hosts changed" over /notify when it moves.
--
-- host_list_revs.rev goes up whenever a host row of the project is
-- inserted, deleted or updated, and whenever a host's latest security
-- scan (the summary the cards show) changes. The heartbeat that only
-- bumps hosts.last_seen_at every 20s is left out on purpose: the hosts
-- endpoint reports presence as an online flag computed per request, and
-- folds the set of online hosts into its ETag instead. The UPDATE
-- trigger therefore lists every hosts column except last_seen_at; a
-- test fails when a migration adds a column without listing it here.
--
-- No foreign key to projects: deleting a project deletes its hosts,
-- whose triggers would write a row for the project being deleted. A
-- leftover row for a deleted project is harmless.

CREATE TABLE host_list_revs (
    project_id TEXT PRIMARY KEY,
    rev        INTEGER NOT NULL
);

CREATE TRIGGER host_list_rev_host_insert AFTER INSERT ON hosts BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_host_delete AFTER DELETE ON hosts BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (old.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_host_update AFTER UPDATE OF
    id, project_id, machine_id, fingerprint, fingerprint_fallback,
    hostname, primary_alias, os, first_seen_at, agent_id, arch, platform,
    platform_family, platform_version, kernel_version, cpu_model, num_cpu,
    mem_total_bytes, current_user, timezone, primary_ip, primary_mac,
    boot_time_unix, machine_type, chassis_type,
    product_vendor, product_name, bios_vendor, bios_version, gpu_summary,
    approval_status, approval_decided_at, approval_decided_by,
    approval_reason, build_version, build_commit, build_date,
    protocol_version, egress_ip, public_ip, public_ipv4, public_ipv6,
    plugin_specs, archived_at, archived_by_user, archived_reason,
    agent_support
ON hosts BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_scan_insert AFTER INSERT ON host_security_latest_scans BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_scan_update AFTER UPDATE ON host_security_latest_scans BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_scan_delete AFTER DELETE ON host_security_latest_scans BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (old.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;
