//! From the first message to the first picture.

use ironrdp_connector::credssp::{CredsspAuth, CredsspSequence};
use ironrdp_connector::sspi::credssp::TsRequest;
use ironrdp_connector::sspi::generator::GeneratorState;
use ironrdp_connector::{
    BitmapConfig, ClientConnector, Config, ConnectionOutcome, Credentials, DesktopSize, Sequence,
    ServerName,
};
use ironrdp_core::WriteBuf;
use ironrdp_pdu::gcc::{ConnectionType, KeyboardType, RdpVersion};
use ironrdp_pdu::rdp::capability_sets::{BitmapCodecs, MajorPlatformType, RailSupportLevel};
use ironrdp_pdu::rdp::client_info::{CompressionType, PerformanceFlags, TimezoneInfo};
use ironrdp_rdcleanpath::{DetectionResult, RDCleanPath, RDCleanPathPdu};
use x509_cert::der::Decode as _;

use crate::show::Shown;
use crate::{Phase, split, text};

type Next = Result<(Phase, bool), String>;

/// internal/rdp reads bitmaps of 16 bits, packed with MPPC, and nothing else.
#[expect(deprecated, reason = "every field must be named")]
fn config(user: String, domain: String, password: String, (width, height): (u16, u16)) -> Config {
    Config {
        credentials: Credentials::UsernamePassword {
            username: user,
            password,
        },
        domain: Some(domain).filter(|d| !d.is_empty()),
        desktop_size: DesktopSize { width, height },
        bitmap: Some(BitmapConfig {
            lossy_compression: false,
            color_depth: 16,
            codecs: BitmapCodecs(vec![]),
            drawing_orders: false,
        }),
        compression_type: Some(CompressionType::K64),
        enable_credssp: true,
        enable_tls: false,
        enable_standard_rdp_security: false,
        autologon: true,
        enable_server_pointer: true,
        pointer_software_rendering: false,
        keyboard_type: KeyboardType::IBM_ENHANCED,
        keyboard_subtype: 0,
        keyboard_layout: 0, // as the user has it on the host
        keyboard_functional_keys_count: 12,
        connection_type: ConnectionType::Lan,
        rdp_version: RdpVersion::V5_PLUS,
        performance_flags: PerformanceFlags::default(),
        client_name: "Platypus".to_owned(),
        client_build: 0,
        client_dir: String::new(),
        platform: MajorPlatformType::UNSPECIFIED,
        timezone_info: TimezoneInfo::default(),
        dynamic_time_zone: None,
        ime_file_name: String::new(),
        dig_product_id: String::new(),
        alternate_shell: String::new(),
        work_dir: String::new(),
        enable_audio_playback: false,
        enable_audio_capture: false,
        redirect_multiple_audio_devices: false,
        audio_playback_mode: None,
        multitransport_flags: None,
        support_dyn_vc_gfx_protocol: false,
        relative_mouse_input: false,
        remote_application_mode: false,
        rail_support_level: RailSupportLevel::empty(),
        monitor_layout: None,
        monitor_extended_layout: None,
        desktop_scale_factor: 0,
        desktop_physical_size: None,
        desktop_orientation: None,
        device_scale_factor: None,
        request_data: None,
        hardware_id: None,
        license_cache: None,
    }
}

/// Writes the first message, inside RDCleanPath.
pub fn ask(
    user: String,
    domain: String,
    password: String,
    size: (u16, u16),
    output: &mut Vec<u8>,
) -> Result<ClientConnector, String> {
    let mut connector = ClientConnector::new(
        config(user, domain, password, size),
        ([127, 0, 0, 1], 0).into(),
    );
    let mut first = WriteBuf::new();
    connector
        .step_no_input(&mut first)
        .map_err(|e| text("first message", e.report()))?;
    let ask = RDCleanPathPdu::new_request(
        first.filled().to_vec(),
        "desktop".to_owned(),
        String::new(),
        None,
    );
    let ask = ask
        .and_then(|p| p.to_der())
        .map_err(|e| text("RDCleanPath", e))?;
    output.extend(ask);
    Ok(connector)
}

/// Reads the answer: what the desktop chose, and its certificate.
pub fn answered(
    mut connector: Box<ClientConnector>,
    input: &mut Vec<u8>,
    output: &mut Vec<u8>,
) -> Next {
    let size = match RDCleanPathPdu::detect(input) {
        DetectionResult::Detected { total_length, .. } if total_length <= input.len() => {
            total_length
        }
        DetectionResult::Failed => return Err("this is not RDCleanPath".to_owned()),
        _ => return Ok((Phase::Asked(connector), false)),
    };
    let answer =
        RDCleanPathPdu::from_der(&split(input, size)).map_err(|e| text("RDCleanPath", e))?;
    let RDCleanPath::Response {
        x224_connection_response,
        server_cert_chain,
        ..
    } = answer.into_enum().map_err(|e| text("RDCleanPath", e))?
    else {
        return Err("the desktop was refused".to_owned());
    };
    // Its flag 1 offers a channel to measure the network. The server allows none
    // beside that of the desktop.
    let mut confirm = x224_connection_response.as_bytes().to_vec();
    if let Some(flags) = confirm.iter_mut().nth_back(6) {
        *flags &= !1;
    }
    connector
        .step(&confirm, None, &mut WriteBuf::new())
        .map_err(|e| text("the answer of the desktop", e.report()))?;
    if !connector.should_perform_security_upgrade() {
        return Err("the desktop does not use TLS".to_owned());
    }
    connector.mark_security_upgrade_as_done();
    if !connector.should_perform_credssp() {
        return Err("the desktop does not use Network Level Authentication".to_owned());
    }
    let certificate = server_cert_chain
        .first()
        .ok_or("the desktop has no certificate")?;
    let (mut sequence, request) = CredsspSequence::init_for_connector(
        &connector,
        ServerName::new("desktop"),
        public_key(certificate.as_bytes())?,
        CredsspAuth::Ntlm,
    )
    .map_err(|e| text("sign-in", e.report()))?;
    process(&mut sequence, request, output)?;
    Ok((Phase::SignIn(connector, Box::new(sequence)), true))
}

/// The key that NLA ties the password to.
fn public_key(certificate: &[u8]) -> Result<Vec<u8>, String> {
    let certificate =
        x509_cert::Certificate::from_der(certificate).map_err(|e| text("certificate", e))?;
    let key = certificate
        .tbs_certificate()
        .subject_public_key_info()
        .subject_public_key
        .as_bytes();
    Ok(key.ok_or("the certificate has no key")?.to_owned())
}

fn process(
    sequence: &mut CredsspSequence,
    request: TsRequest,
    output: &mut Vec<u8>,
) -> Result<(), String> {
    let state = match sequence.process_ts_request(request).start() {
        GeneratorState::Completed(state) => state.map_err(|e| text("sign-in", e))?,
        GeneratorState::Suspended(_) => {
            return Err("the sign-in wants to ask another server".to_owned());
        }
    };
    let mut out = WriteBuf::new();
    sequence
        .handle_process_result(state, &mut out)
        .map_err(|e| text("sign-in", e.report()))?;
    output.extend(out.filled());
    Ok(())
}

pub fn sign_in(
    mut connector: Box<ClientConnector>,
    mut sequence: Box<CredsspSequence>,
    input: &mut Vec<u8>,
    output: &mut Vec<u8>,
) -> Next {
    if let Some(hint) = sequence.next_pdu_hint() {
        let Some((_, size)) = hint.find_size(input).map_err(|e| text("sign-in", e))? else {
            return Ok((Phase::SignIn(connector, sequence), false));
        };
        if size > input.len() {
            return Ok((Phase::SignIn(connector, sequence), false));
        }
        let message = split(input, size);
        if let Some(request) = sequence
            .decode_server_message(&message)
            .map_err(|e| text("sign-in", e.report()))?
        {
            process(&mut sequence, request, output)?;
            return Ok((Phase::SignIn(connector, sequence), true));
        }
    }
    connector
        .complete_credssp(*sequence)
        .map_err(|e| text("sign-in", e.report()))?;
    forget_password(&mut connector.config);
    Ok((Phase::Connect(connector), true))
}

/// RDP sends the password once more after NLA, where the server of Platypus could
/// read it. Windows does not need it there.
fn forget_password(config: &mut Config) {
    if let Credentials::UsernamePassword { password, .. } = &mut config.credentials {
        password.clear();
    }
}

pub fn connect(
    mut connector: Box<ClientConnector>,
    input: &mut Vec<u8>,
    output: &mut Vec<u8>,
) -> Next {
    let mut out = WriteBuf::new();
    let step = match connector.next_pdu_hint() {
        None => connector.step_no_input(&mut out),
        Some(hint) => match hint.find_size(input).map_err(|e| text("connection", e))? {
            Some((_, size)) if size <= input.len() => {
                let message = split(input, size);
                connector.step(&message, None, &mut out)
            }
            _ => return Ok((Phase::Connect(connector), false)),
        },
    };
    step.map_err(|e| text("connection", e.report()))?;
    output.extend(out.filled());
    match connector.state.take_outcome() {
        None => Ok((Phase::Connect(connector), true)),
        Some(ConnectionOutcome::Connected(result)) => {
            Ok((Phase::Shown(Box::new(Shown::new(result))), true))
        }
        Some(ConnectionOutcome::Redirected(_)) => Err("the desktop is on another host".to_owned()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_password_is_only_for_nla() {
        let mut connector = ask(
            "ann".into(),
            "corp".into(),
            "secret".into(),
            (800, 600),
            &mut Vec::new(),
        )
        .unwrap();
        forget_password(&mut connector.config);
        let Credentials::UsernamePassword { username, password } = connector.config.credentials
        else {
            panic!()
        };
        assert_eq!((username.as_str(), password.as_str()), ("ann", ""));
    }
}
