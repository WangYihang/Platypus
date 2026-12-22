//! What docker and podman print about a container or an image. Only fields
//! named here are read; Config.Env, Config.Healthcheck, HostConfig.LogConfig
//! and podman's Config.CreateCommand are not.

use crate::item::{command, labels, pod, Container, Image, Mount, Port};
use crate::runtime::Runtime;
use serde_json::Value;

pub fn str_at<'a>(v: &'a Value, path: &str) -> &'a str {
    v.pointer(path).and_then(Value::as_str).unwrap_or_default()
}

pub fn bool_at(v: &Value, path: &str) -> bool {
    v.pointer(path).and_then(Value::as_bool).unwrap_or_default()
}

/// list_at is the array at a path, empty for null.
pub fn list_at<'a>(v: &'a Value, path: &str) -> &'a [Value] {
    v.pointer(path)
        .and_then(Value::as_array)
        .map_or(&[], Vec::as_slice)
}

pub fn strings_at(v: &Value, path: &str) -> Vec<String> {
    list_at(v, path)
        .iter()
        .filter_map(Value::as_str)
        .map(str::to_string)
        .collect()
}

pub fn caps_at(v: &Value, path: &str) -> Vec<String> {
    let bare = |c: String| {
        c.to_ascii_uppercase()
            .trim_start_matches("CAP_")
            .to_string()
    };
    strings_at(v, path).into_iter().map(bare).collect()
}

/// bare_id is an ID as every runtime can agree on it.
pub fn bare_id(id: &str) -> String {
    id.trim_start_matches("sha256:").to_string()
}

pub fn container(runtime: Runtime, v: &Value) -> Container {
    let args = list_at(v, "/Args").iter().filter_map(Value::as_str);
    let all_labels = v.pointer("/Config/Labels").unwrap_or(&Value::Null);
    // podman says the name of the image beside its ID.
    let image = match str_at(v, "/Config/Image") {
        "" => str_at(v, "/ImageName"),
        name => name,
    };
    Container {
        runtime: runtime.name(),
        id: str_at(v, "/Id").to_string(),
        name: str_at(v, "/Name").trim_start_matches('/').to_string(),
        image: image.to_string(),
        image_id: bare_id(str_at(v, "/Image")),
        state: str_at(v, "/State/Status").to_string(),
        created: str_at(v, "/Created").to_string(),
        started: str_at(v, "/State/StartedAt").to_string(),
        finished: str_at(v, "/State/FinishedAt").to_string(),
        command: command(
            std::iter::once(str_at(v, "/Path"))
                .filter(|p| !p.is_empty())
                .chain(args),
        ),
        user: str_at(v, "/Config/User").to_string(),
        restart: restart(v),
        ports: ports(v),
        mounts: list_at(v, "/Mounts").iter().map(mount).collect(),
        networks: networks(v),
        labels: labels(all_labels),
        pod: pod(all_labels),
        privileged: bool_at(v, "/HostConfig/Privileged"),
        host_namespaces: host_namespaces(v),
        cap_add: caps_at(v, "/HostConfig/CapAdd"),
        cap_drop: caps_at(v, "/HostConfig/CapDrop"),
        read_only_rootfs: bool_at(v, "/HostConfig/ReadonlyRootfs"),
        security: strings_at(v, "/HostConfig/SecurityOpt")
            .iter()
            .map(|o| security(o))
            .collect(),
        devices: list_at(v, "/HostConfig/Devices")
            .iter()
            .map(|d| str_at(d, "/PathOnHost").to_string())
            .collect(),
        ..Default::default()
    }
}

pub fn image(runtime: Runtime, v: &Value) -> Image {
    Image {
        runtime: runtime.name(),
        id: bare_id(str_at(v, "/Id")),
        tags: strings_at(v, "/RepoTags"),
        digests: strings_at(v, "/RepoDigests"),
        size: v
            .pointer("/Size")
            .and_then(Value::as_u64)
            .unwrap_or_default(),
        created: str_at(v, "/Created").to_string(),
        ..Default::default()
    }
}

fn restart(v: &Value) -> String {
    let name = str_at(v, "/HostConfig/RestartPolicy/Name");
    match v
        .pointer("/HostConfig/RestartPolicy/MaximumRetryCount")
        .and_then(Value::as_u64)
    {
        Some(n) if n > 0 => format!("{name}:{n}"),
        _ => name.to_string(),
    }
}

fn mount(m: &Value) -> Mount {
    let kind = str_at(m, "/Type");
    // A volume is known by its name; its directory belongs to the runtime.
    let source = match (kind, str_at(m, "/Name")) {
        ("volume", name) if !name.is_empty() => name,
        _ => str_at(m, "/Source"),
    };
    Mount {
        kind: kind.to_string(),
        source: source.to_string(),
        destination: str_at(m, "/Destination").to_string(),
        writable: bool_at(m, "/RW"),
    }
}

/// ports are those the container publishes, from its settings, so those of a
/// stopped one too; a port chosen by the runtime is in NetworkSettings only.
fn ports(v: &Value) -> Vec<Port> {
    let mut out: Vec<Port> = Vec::new();
    for from in ["/NetworkSettings/Ports", "/HostConfig/PortBindings"] {
        for (key, bindings) in v
            .pointer(from)
            .and_then(Value::as_object)
            .into_iter()
            .flatten()
        {
            let (port, protocol) = key.split_once('/').unwrap_or((key, "tcp"));
            for b in bindings.as_array().into_iter().flatten() {
                let p = Port {
                    host_ip: str_at(b, "/HostIp").to_string(),
                    host_port: str_at(b, "/HostPort").parse().unwrap_or_default(),
                    container_port: port.parse().unwrap_or_default(),
                    protocol: protocol.to_string(),
                };
                let known =
                    |o: &Port| (o.container_port, &o.protocol) == (p.container_port, &p.protocol);
                if from == "/NetworkSettings/Ports" || !out.iter().any(known) {
                    out.push(p);
                }
            }
        }
    }
    out
}

fn networks(v: &Value) -> Vec<String> {
    let named = v
        .pointer("/NetworkSettings/Networks")
        .and_then(Value::as_object);
    match named {
        Some(map) if !map.is_empty() => map.keys().cloned().collect(),
        _ => vec![str_at(v, "/HostConfig/NetworkMode").to_string()],
    }
}

fn host_namespaces(v: &Value) -> Vec<&'static str> {
    let modes = [
        ("network", "/HostConfig/NetworkMode"),
        ("pid", "/HostConfig/PidMode"),
        ("ipc", "/HostConfig/IpcMode"),
        ("uts", "/HostConfig/UTSMode"),
        ("user", "/HostConfig/UsernsMode"),
    ];
    modes
        .iter()
        .filter(|(_, path)| str_at(v, path) == "host")
        .map(|(name, _)| *name)
        .collect()
}

/// security names an option. docker has the text of a seccomp profile in it.
fn security(opt: &str) -> String {
    match opt.split_once(['=', ':']) {
        Some(("seccomp", profile)) if !["unconfined", "builtin"].contains(&profile) => {
            "seccomp=custom".to_string()
        }
        Some((name, value)) => format!("{name}={value}"),
        None => opt.to_string(),
    }
}
