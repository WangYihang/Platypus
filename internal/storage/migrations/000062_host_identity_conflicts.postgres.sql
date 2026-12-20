-- PostgreSQL body of 000062_host_identity_conflicts.sql (the trigger
-- syntax differs; see that file for what the columns mean).
ALTER TABLE hosts ADD COLUMN conflict_host_id TEXT;
ALTER TABLE hosts ADD COLUMN conflict_field TEXT;

-- Every hosts column except last_seen_at, as on SQLite.
DROP TRIGGER IF EXISTS host_list_rev_host_update ON hosts;
CREATE TRIGGER host_list_rev_host_update AFTER UPDATE OF
    id, project_id, machine_id, fingerprint, fingerprint_fallback,
    hostname, primary_alias, os, first_seen_at, agent_id, arch, platform,
    platform_family, platform_version, kernel_version, cpu_model, num_cpu,
    mem_total_bytes, "current_user", timezone, primary_ip, primary_mac,
    boot_time_unix, machine_type, chassis_type,
    product_vendor, product_name, bios_vendor, bios_version, gpu_summary,
    approval_status, approval_decided_at, approval_decided_by,
    approval_reason, build_version, build_commit, build_date,
    protocol_version, egress_ip, public_ip, public_ipv4, public_ipv6,
    plugin_specs, archived_at, archived_by_user, archived_reason,
    agent_support, conflict_host_id, conflict_field
ON hosts FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
