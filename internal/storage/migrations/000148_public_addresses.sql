-- All public addresses of a host with how each was found (#679), a JSON list.
-- public_ipv4 and public_ipv6 keep the first of each family.
ALTER TABLE hosts ADD COLUMN public_addresses TEXT;

-- Every hosts column but the heartbeat's, as in 000062.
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
    agent_support, conflict_host_id, conflict_field, conflict_kept_host_id,
    conflict_kept_field, hardware_uuid, hardware_serial, hardware_model,
    hardware_key, hardware_missing, public_addresses
ON hosts BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;
