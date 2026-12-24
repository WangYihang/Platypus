//! What crictl prints about a container or an image, with containerd or
//! CRI-O behind it. info.config.envs and info.runtimeSpec.process.env are
//! not read.

use crate::engine::{bare_id, bool_at, caps_at, list_at, str_at, strings_at};
use crate::item::{command, labels, pod, Container, Image, Mount, Port};
use crate::runtime::Runtime;
use serde_json::Value;

/// The capabilities containerd and CRI-O give unless told otherwise.
const DEFAULT_CAPS: [&str; 14] = [
    "CHOWN",
    "DAC_OVERRIDE",
    "FSETID",
    "FOWNER",
    "MKNOD",
    "NET_RAW",
    "SETGID",
    "SETUID",
    "SETFCAP",
    "SETPCAP",
    "NET_BIND_SERVICE",
    "SYS_CHROOT",
    "KILL",
    "AUDIT_WRITE",
];
const CONTEXT: &str = "/info/config/linux/security_context";

pub fn container(v: &Value) -> Container {
    let privileged = bool_at(v, &format!("{CONTEXT}/privileged")) || bool_at(v, "/info/privileged");
    let all_labels = v.pointer("/status/labels").unwrap_or(&Value::Null);
    let image_id = match str_at(v, "/status/imageId") {
        "" => str_at(v, "/status/imageRef"),
        id => id,
    };
    let uid = v
        .pointer("/info/runtimeSpec/process/user/uid")
        .and_then(Value::as_u64);
    let args = list_at(v, "/info/runtimeSpec/process/args")
        .iter()
        .filter_map(Value::as_str);
    Container {
        runtime: Runtime::Cri.name(),
        id: str_at(v, "/status/id").to_string(),
        name: str_at(v, "/status/metadata/name").to_string(),
        pod: pod(all_labels),
        image: str_at(v, "/status/image/image").to_string(),
        image_id: bare_id(image_id),
        state: str_at(v, "/status/state")
            .trim_start_matches("CONTAINER_")
            .to_ascii_lowercase(),
        created: str_at(v, "/status/createdAt").to_string(),
        started: str_at(v, "/status/startedAt").to_string(),
        finished: str_at(v, "/status/finishedAt").to_string(),
        command: command(args),
        user: uid.map(|n| n.to_string()).unwrap_or_default(),
        ports: ports(v),
        mounts: list_at(v, "/status/mounts").iter().map(mount).collect(),
        labels: labels(all_labels),
        privileged,
        host_namespaces: host_namespaces(v),
        cap_add: if privileged { Vec::new() } else { cap_add(v) },
        cap_drop: caps_at(v, &format!("{CONTEXT}/capabilities/drop_capabilities")),
        read_only_rootfs: bool_at(v, "/info/runtimeSpec/root/readonly"),
        security: security(v),
        devices: list_at(v, "/info/config/devices")
            .iter()
            .map(|d| str_at(d, "/host_path").to_string())
            .collect(),
        ..Default::default()
    }
}

pub fn image(v: &Value) -> Image {
    let untagged = |t: &String| t != "<none>:<none>";
    Image {
        runtime: Runtime::Cri.name(),
        id: bare_id(str_at(v, "/id")),
        tags: strings_at(v, "/repoTags")
            .into_iter()
            .filter(untagged)
            .collect(),
        digests: strings_at(v, "/repoDigests"),
        // A 64-bit number is a string in protobuf's JSON.
        size: str_at(v, "/size").parse().unwrap_or_default(),
        ..Default::default()
    }
}

fn mount(m: &Value) -> Mount {
    Mount {
        kind: "bind".to_string(),
        source: str_at(m, "/hostPath").to_string(),
        destination: str_at(m, "/containerPath").to_string(),
        writable: !bool_at(m, "/readonly"),
    }
}

/// host_namespaces: containerd repeats the pod's settings, where 2 is the
/// host; CRI-O leaves the namespace out of the container's own.
fn host_namespaces(v: &Value) -> Vec<&'static str> {
    const NAMES: [&str; 3] = ["network", "pid", "ipc"];
    if v.pointer("/info/config").is_some() {
        let options = v.pointer(&format!("{CONTEXT}/namespace_options"));
        let host =
            |name: &&str| options.and_then(|o| o.get(*name)).and_then(Value::as_u64) == Some(2);
        return NAMES.into_iter().filter(host).collect();
    }
    let own = list_at(v, "/info/runtimeSpec/linux/namespaces");
    if own.is_empty() {
        return Vec::new();
    }
    let host = |name: &&str| !own.iter().any(|n| str_at(n, "/type") == *name);
    NAMES.into_iter().filter(host).collect()
}

fn cap_add(v: &Value) -> Vec<String> {
    if v.pointer("/info/config").is_some() {
        return caps_at(v, &format!("{CONTEXT}/capabilities/add_capabilities"));
    }
    let has = caps_at(v, "/info/runtimeSpec/process/capabilities/bounding");
    has.into_iter()
        .filter(|c| !DEFAULT_CAPS.contains(&c.as_str()))
        .collect()
}

/// security: without a profile in the spec there is none, as Kubernetes does
/// unless the pod asks for one.
fn security(v: &Value) -> Vec<String> {
    let mut out = Vec::new();
    let Some(spec) = v.pointer("/info/runtimeSpec") else {
        return out;
    };
    if spec.pointer("/linux/seccomp").is_none_or(Value::is_null) {
        out.push("seccomp=none".to_string());
    }
    let apparmor = str_at(spec, "/process/apparmorProfile");
    if !apparmor.is_empty() {
        out.push(format!("apparmor={apparmor}"));
    }
    out
}

/// ports: the pod publishes them, but the kubelet notes them on the
/// container.
fn ports(v: &Value) -> Vec<Port> {
    let noted = str_at(v, "/status/annotations/io.kubernetes.container.ports");
    let noted: Value = serde_json::from_str(noted).unwrap_or(Value::Null);
    let number = |p: &Value, key: &str| {
        p.get(key)
            .and_then(Value::as_u64)
            .and_then(|n| u16::try_from(n).ok())
    };
    let port = |p: &Value| Port {
        host_ip: str_at(p, "/hostIP").to_string(),
        host_port: number(p, "hostPort").unwrap_or_default(),
        container_port: number(p, "containerPort").unwrap_or_default(),
        protocol: str_at(p, "/protocol").to_ascii_lowercase(),
    };
    noted.as_array().into_iter().flatten().map(port).collect()
}
