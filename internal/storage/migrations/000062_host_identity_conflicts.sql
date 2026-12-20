-- Host identity conflicts.
--
-- An agent reports its machine id and fingerprint itself, and any
-- holder of an enrollment token for the project can enroll one. A
-- host row bound to one agent is therefore never re-bound to another
-- agent because the newcomer reports the same identifiers: the
-- newcomer gets its own pending row instead, marked as conflicting
-- with the existing host. When an admin decides, they approve it as a
-- new host (the mark is cleared) or let it replace the existing host
-- (the newcomer takes over that row and the pending row is removed).
--
--   conflict_host_id  the existing host whose identity the agent
--                     reported; NULL when there is no conflict
--   conflict_field    which identifier matched: machine_id or
--                     fingerprint
ALTER TABLE hosts ADD COLUMN conflict_host_id TEXT;
ALTER TABLE hosts ADD COLUMN conflict_field TEXT;

-- The fleet list's revision trigger lists every hosts column but
-- last_seen_at (000044): list the two new ones too.
DROP TRIGGER IF EXISTS host_list_rev_host_update;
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
    agent_support, conflict_host_id, conflict_field
ON hosts BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;
