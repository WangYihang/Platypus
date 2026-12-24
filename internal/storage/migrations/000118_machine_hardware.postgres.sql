-- PostgreSQL body of 000118_machine_hardware.sql (the trigger syntax differs).
ALTER TABLE hosts ADD COLUMN hardware_uuid TEXT;
ALTER TABLE hosts ADD COLUMN hardware_serial TEXT;
ALTER TABLE hosts ADD COLUMN hardware_model TEXT;
ALTER TABLE hosts ADD COLUMN hardware_key TEXT;
ALTER TABLE hosts ADD COLUMN hardware_missing TEXT;
ALTER TABLE hosts ADD COLUMN conflict_kept_field TEXT;
CREATE INDEX idx_hosts_hardware_key ON hosts(project_id, hardware_key);
CREATE INDEX idx_hosts_hardware_serial ON hosts(project_id, hardware_serial);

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
    agent_support, conflict_host_id, conflict_field, conflict_kept_host_id,
    conflict_kept_field, hardware_uuid, hardware_serial, hardware_model,
    hardware_key, hardware_missing
ON hosts FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
