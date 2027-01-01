use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use std::collections::HashMap;
use std::sync::{
    atomic::{AtomicBool, AtomicU64, Ordering},
    Arc,
};
use std::time::Duration;
use tauri::{AppHandle, Emitter, Runtime, State};
use tokio::io::{AsyncRead, AsyncReadExt, AsyncWrite, AsyncWriteExt};
use tokio::sync::{mpsc, oneshot};

#[cfg(windows)]
const PIPE_NAME: &str = r"\\.\pipe\mistgate-client";
// in a folder where only root can make a name
#[cfg(unix)]
pub(crate) const SOCKET_PATH: &str = "/Library/Mistgate/mistgate.sock";
const MAX_LINE_BYTES: usize = 1 << 20;
const REQUEST_TIMEOUT: Duration = Duration::from_secs(10);
const MIN_BACKOFF: Duration = Duration::from_millis(200);
const MAX_BACKOFF: Duration = Duration::from_secs(5);

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct RpcError {
    pub code: String,
    pub message: String,
    // Only on a subscription answer of "no_servers": what the link had that this build cannot use.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub unsupported: Option<u32>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub unsupported_kinds: Option<HashMap<String, u32>>,
}

#[derive(Clone)]
pub struct BridgeState {
    requests: mpsc::Sender<Command>,
    shared: Arc<Shared>,
    next_id: Arc<AtomicU64>,
}

struct Shared {
    up: AtomicBool,
    generation: AtomicU64,
    #[cfg(target_os = "macos")]
    attempts: std::sync::Mutex<Attempts>,
}

/// What the attempts to reach the service of a Mac have shown (mac_service.rs).
#[cfg(target_os = "macos")]
#[derive(Clone, Default)]
pub(crate) struct Attempts {
    /// one is over, or has succeeded
    pub any: bool,
    /// how many in a row have ended with no word from the service: it hangs up on an account that it does not serve
    pub refused: u32,
    /// the version it has named last
    pub version: String,
    word: bool,
}

enum Command {
    Request {
        generation: u64,
        id: u64,
        line: Vec<u8>,
        reply: oneshot::Sender<Result<Value, RpcError>>,
    },
}

enum Pending {
    Request(oneshot::Sender<Result<Value, RpcError>>),
    Hello,
    Subscribe,
}

impl BridgeState {
    #[cfg(target_os = "macos")]
    pub(crate) fn is_up(&self) -> bool {
        self.shared.up.load(Ordering::Acquire)
    }

    #[cfg(target_os = "macos")]
    pub(crate) fn attempts(&self) -> Attempts {
        self.shared.attempts.lock().unwrap().clone()
    }

    async fn rpc(&self, method: String, params: Value) -> Result<Value, RpcError> {
        if !self.shared.up.load(Ordering::Acquire) {
            return Err(service_down());
        }
        let generation = self.shared.generation.load(Ordering::Acquire);
        let id = self.next_id.fetch_add(1, Ordering::Relaxed);
        let (reply, response) = oneshot::channel();
        let params = if params.is_null() { json!({}) } else { params };
        let line = encode_request_line(id, &method, params)?;
        let command = Command::Request {
            generation,
            id,
            line,
            reply,
        };

        match tokio::time::timeout(timeout_for(&method), async {
            self.requests
                .send(command)
                .await
                .map_err(|_| service_down())?;
            response.await.map_err(|_| service_down())?
        })
        .await
        {
            Ok(result) => result,
            Err(_) => Err(RpcError {
                code: "timeout".into(),
                message: "The service did not answer in time.".into(),
                ..Default::default()
            }),
        }
    }
}

/// How long the window waits for an answer. Calls where the service itself waits for the network get more than its
/// own wait: an answer dropped here would say "failed" about something that then succeeds.
fn timeout_for(method: &str) -> Duration {
    Duration::from_secs(if method.starts_with("debug.") {
        70
    } else if method.starts_with("subs.") {
        45
    } else if method == "servers.ping" {
        25
    } else {
        10
    })
}

pub fn spawn<R: Runtime>(app: AppHandle<R>) -> BridgeState {
    let (requests, receiver) = mpsc::channel(128);
    let shared = Arc::new(Shared {
        up: AtomicBool::new(false),
        generation: AtomicU64::new(0),
        #[cfg(target_os = "macos")]
        attempts: Default::default(),
    });
    let next_id = Arc::new(AtomicU64::new(1));

    tauri::async_runtime::spawn(run_bridge(app, receiver, shared.clone(), next_id.clone(), open_service));

    BridgeState {
        requests,
        shared,
        next_id,
    }
}

#[tauri::command]
pub async fn rpc(
    state: State<'_, BridgeState>,
    method: String,
    params: Value,
) -> Result<Value, RpcError> {
    state.rpc(method, params).await
}

#[derive(Default)]
struct LineDecoder {
    current: Vec<u8>,
    limit: usize,
}

impl LineDecoder {
    fn new(limit: usize) -> Self {
        Self {
            current: Vec::with_capacity(4096),
            limit,
        }
    }

    fn feed(&mut self, bytes: &[u8]) -> Result<Vec<Vec<u8>>, RpcError> {
        let mut lines = Vec::new();
        for byte in bytes {
            if *byte == b'\n' {
                lines.push(std::mem::take(&mut self.current));
                continue;
            }
            if self.current.len() == self.limit {
                return Err(RpcError {
                    code: "protocol_error".into(),
                    message: "The service sent an oversized line.".into(),
                    ..Default::default()
                });
            }
            self.current.push(*byte);
        }
        Ok(lines)
    }
}

fn matching_response_id(pending: &HashMap<u64, Pending>, response: &Value) -> Option<u64> {
    let id = response.get("id").and_then(Value::as_u64)?;
    pending.contains_key(&id).then_some(id)
}

fn next_backoff(current: Duration) -> Duration {
    if current.is_zero() {
        return MIN_BACKOFF;
    }
    current.saturating_mul(2).min(MAX_BACKOFF)
}

fn service_down() -> RpcError {
    RpcError {
        code: "service_down".into(),
        message: "The Mistgate service is not available.".into(),
        ..Default::default()
    }
}

fn encode_request_line(id: u64, method: &str, params: Value) -> Result<Vec<u8>, RpcError> {
    let mut line = serde_json::to_vec(&json!({"id": id, "method": method, "params": params}))
        .map_err(|_| RpcError {
            code: "bad_params".into(),
            message: "The request could not be encoded.".into(),
            ..Default::default()
        })?;
    if line.len() > MAX_LINE_BYTES {
        return Err(RpcError {
            code: "bad_params".into(),
            message: "The request is too large.".into(),
            ..Default::default()
        });
    }
    line.push(b'\n');
    Ok(line)
}

async fn run_bridge<R: Runtime, S: AsyncRead + AsyncWrite>(
    app: AppHandle<R>,
    mut requests: mpsc::Receiver<Command>,
    shared: Arc<Shared>,
    next_id: Arc<AtomicU64>,
    open: impl Fn() -> Result<S, String>,
) {
    let mut backoff = MIN_BACKOFF;
    loop {
        match open() {
            Ok(service) => {
                // Any account may connect to the socket on macOS, and the service hangs up on one that it does not serve:
                // there it is up only once it has answered (run_connected).
                if cfg!(windows) {
                    set_service_state(&app, &shared, true);
                    backoff = MIN_BACKOFF;
                }
                #[cfg(target_os = "macos")]
                {
                    shared.attempts.lock().unwrap().word = false;
                }
                let mut pending = HashMap::new();
                let outcome =
                    run_connected(&app, &mut requests, &shared, &next_id, service, &mut pending, &mut backoff).await;
                #[cfg(target_os = "macos")]
                {
                    let mut attempts = shared.attempts.lock().unwrap();
                    attempts.any = true;
                    attempts.refused = if attempts.word { 0 } else { attempts.refused + 1 };
                }
                set_service_state(&app, &shared, false);
                fail_pending(&mut pending, service_down());
                if requests.is_closed() {
                    return;
                }
                if let Err(reason) = outcome {
                    log_bridge(&app, &format!("IPC disconnected: {reason}"));
                }
            }
            Err(reason) => {
                #[cfg(target_os = "macos")]
                {
                    let mut attempts = shared.attempts.lock().unwrap();
                    (attempts.any, attempts.refused) = (true, 0);
                }
                log_bridge(&app, &format!("IPC connection rejected: {reason}"));
            }
        }
        #[cfg(target_os = "macos")]
        crate::mac_service::look(&app);

        let keep_running = wait_while_down(&mut requests, backoff).await;
        if !keep_running {
            return;
        }
        backoff = next_backoff(backoff);
    }
}

async fn wait_while_down(requests: &mut mpsc::Receiver<Command>, delay: Duration) -> bool {
    let timer = tokio::time::sleep(delay);
    tokio::pin!(timer);
    loop {
        tokio::select! {
            _ = &mut timer => return true,
            command = requests.recv() => match command {
                Some(command) => fail_command(command, service_down()),
                None => return false,
            }
        }
    }
}

async fn run_connected<R: Runtime>(
    app: &AppHandle<R>,
    requests: &mut mpsc::Receiver<Command>,
    shared: &Shared,
    next_id: &AtomicU64,
    service: impl AsyncRead + AsyncWrite,
    pending: &mut HashMap<u64, Pending>,
    backoff: &mut Duration,
) -> Result<(), String> {
    let (mut reader, mut writer) = tokio::io::split(service);
    let hello_id = next_id.fetch_add(1, Ordering::Relaxed);
    let subscribe_id = next_id.fetch_add(1, Ordering::Relaxed);
    pending.insert(hello_id, Pending::Hello);
    pending.insert(subscribe_id, Pending::Subscribe);
    let hello_line = encode_request_line(hello_id, "hello", json!({"client": "0.0.1"}))
        .map_err(|error| error.message)?;
    writer
        .write_all(&hello_line)
        .await
        .map_err(|error| format!("could not send hello: {error}"))?;
    let subscribe_line = encode_request_line(
        subscribe_id,
        "subscribe",
        json!({"events": ["status", "traffic", "log", "subs", "settings", "diag", "routes", "bypass", "speed"]}),
    )
    .map_err(|error| error.message)?;
    writer
        .write_all(&subscribe_line)
        .await
        .map_err(|error| format!("could not subscribe to service events: {error}"))?;

    let mut handshakes_left = 2;
    let handshake_deadline = tokio::time::Instant::now() + REQUEST_TIMEOUT;
    let handshake_timer = tokio::time::sleep_until(handshake_deadline);
    tokio::pin!(handshake_timer);
    let mut decoder = LineDecoder::new(MAX_LINE_BYTES);
    let mut buffer = [0u8; 8192];

    loop {
        prune_closed_requests(pending);
        tokio::select! {
            result = reader.read(&mut buffer) => {
                let count = result.map_err(|error| format!("pipe read failed: {error}"))?;
                if count == 0 {
                    return Err("service closed the pipe".into());
                }
                #[cfg(target_os = "macos")]
                {
                    shared.attempts.lock().unwrap().word = true;
                }
                let lines = decoder.feed(&buffer[..count]).map_err(|error| error.message)?;
                for line in lines {
                    let message: Value = serde_json::from_slice(&line)
                        .map_err(|_| "service sent invalid JSON".to_string())?;
                    if let Some(event_name) = message.get("event").and_then(Value::as_str) {
                        emit_service_event(app, event_name, message.get("data").cloned().unwrap_or(Value::Null));
                        continue;
                    }
                    let Some(id) = matching_response_id(pending, &message) else {
                        continue;
                    };
                    let Some(entry) = pending.remove(&id) else {
                        continue;
                    };
                    match entry {
                        Pending::Request(reply) => {
                            let response = decode_rpc_response(&message);
                            let _ = reply.send(response);
                        }
                        Pending::Hello => {
                            let result = message.get("result").ok_or_else(|| "service hello failed".to_string())?;
                            if result.get("trusted").and_then(Value::as_bool) != Some(true)
                                || result.get("api").and_then(Value::as_u64) != Some(0)
                            {
                                return Err("service hello rejected this client or API version".into());
                            }
                            #[cfg(target_os = "macos")]
                            {
                                shared.attempts.lock().unwrap().version = result["service"].as_str().unwrap_or_default().into();
                            }
                            handshakes_left -= 1;
                        }
                        Pending::Subscribe => {
                            if message.get("error").is_some() {
                                return Err("service rejected event subscriptions".into());
                            }
                            handshakes_left -= 1;
                        }
                    }
                    if handshakes_left == 0 {
                        set_service_state(app, shared, true);
                        *backoff = MIN_BACKOFF;
                    }
                }
            }
            command = requests.recv() => {
                match command {
                    Some(Command::Request { generation, id, line, reply }) => {
                        if !shared.up.load(Ordering::Acquire)
                            || generation != shared.generation.load(Ordering::Acquire)
                        {
                            let _ = reply.send(Err(service_down()));
                            continue;
                        }
                        pending.insert(id, Pending::Request(reply));
                        if let Err(error) = writer.write_all(&line).await {
                            return Err(format!("pipe write failed: {error}"));
                        }
                    }
                    None => return Err("bridge request channel closed".into()),
                }
            }
            _ = &mut handshake_timer, if handshakes_left > 0 => {
                #[cfg(target_os = "macos")]
                {
                    shared.attempts.lock().unwrap().word = true; // it is silent, and has not hung up
                }
                return Err("service handshake timed out".into());
            }
        }
    }
}

fn decode_rpc_response(message: &Value) -> Result<Value, RpcError> {
    if let Some(error) = message.get("error") {
        Err(serde_json::from_value(error.clone()).unwrap_or(RpcError {
            code: "protocol_error".into(),
            message: "The service returned an invalid error.".into(),
            ..Default::default()
        }))
    } else if let Some(result) = message.get("result") {
        Ok(result.clone())
    } else {
        Err(RpcError {
            code: "protocol_error".into(),
            message: "The service returned an invalid response.".into(),
            ..Default::default()
        })
    }
}

fn prune_closed_requests(pending: &mut HashMap<u64, Pending>) {
    pending.retain(|_, entry| match entry {
        Pending::Request(reply) => !reply.is_closed(),
        Pending::Hello | Pending::Subscribe => true,
    });
}

fn fail_pending(pending: &mut HashMap<u64, Pending>, error: RpcError) {
    for (_, entry) in pending.drain() {
        if let Pending::Request(reply) = entry {
            let _ = reply.send(Err(error.clone()));
        }
    }
}

fn fail_command(command: Command, error: RpcError) {
    let Command::Request { reply, .. } = command;
    let _ = reply.send(Err(error));
}

fn emit_service_event<R: Runtime>(app: &AppHandle<R>, event: &str, data: Value) {
    let target = match event {
        "status" => "mg://status",
        "traffic" => "mg://traffic",
        "log" => "mg://log",
        "subs" => "mg://subs",
        "settings" => "mg://settings",
        "diag" => "mg://diag",
        "routes" => "mg://routes",
        "bypass" => "mg://bypass",
        "speed" => "mg://speed",
        _ => return,
    };
    let _ = app.emit(target, data);
}

fn set_service_state<R: Runtime>(app: &AppHandle<R>, shared: &Shared, up: bool) {
    if shared.up.swap(up, Ordering::AcqRel) != up {
        shared.generation.fetch_add(1, Ordering::AcqRel);
        let _ = app.emit("mg://service", json!({"up": up}));
        #[cfg(target_os = "macos")]
        crate::mac_service::look(app);
    }
}

// ponytail: bridge diagnostics reach the debugger and window event stream, but are not persisted locally.
pub(crate) fn log_bridge<R: Runtime>(app: &AppHandle<R>, message: &str) {
    use std::time::{SystemTime, UNIX_EPOCH};

    #[cfg(windows)]
    {
        use windows_sys::Win32::System::Diagnostics::Debug::OutputDebugStringW;

        let mut wide: Vec<u16> = format!("Mistgate bridge: {message}")
            .encode_utf16()
            .collect();
        wide.push(0);
        unsafe { OutputDebugStringW(wide.as_ptr()) };
    }
    #[cfg(not(windows))]
    {
        use std::io::Write;
        // not eprintln: it panics when nobody reads the output any more, and the bridge would end with it
        let _ = writeln!(std::io::stderr(), "Mistgate bridge: {message}");
    }
    let t_unix_ms = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap_or_default()
        .as_millis() as i64;
    let _ = app.emit(
        "mg://log",
        json!({"t_unix_ms": t_unix_ms, "level": "warn", "msg": message}),
    );
}

/// The installed service is root's. A debug build also takes the one that this developer runs without root (docs/ipc.md).
#[cfg(unix)]
fn open_service() -> Result<tokio::net::UnixStream, String> {
    let installed = open_socket(std::path::Path::new(SOCKET_PATH), 0);
    #[cfg(debug_assertions)]
    if installed.is_err() {
        if let Ok(own) = open_socket(&std::env::temp_dir().join("mistgate-client.sock"), own_account()) {
            return Ok(own);
        }
    }
    installed
}

/// A connection to the socket at path, if the kernel says that it was the account `owner` that opened it to callers.
#[cfg(unix)]
fn open_socket(path: &std::path::Path, owner: u32) -> Result<tokio::net::UnixStream, String> {
    let failed = |error: std::io::Error| format!("socket open failed: {error}");
    let socket = std::os::unix::net::UnixStream::connect(path).map_err(failed)?; // on this machine: it does not wait
    socket.set_nonblocking(true).map_err(failed)?;
    let socket = tokio::net::UnixStream::from_std(socket).map_err(failed)?;
    let peer = socket
        .peer_cred()
        .map_err(|error| format!("could not read the account of the service: {error}"))?;
    if peer.uid() != owner {
        return Err("the socket was answered by a program that is not the service".into());
    }
    Ok(socket)
}

#[cfg(unix)]
#[cfg_attr(not(debug_assertions), allow(dead_code))]
pub(crate) fn own_account() -> u32 {
    extern "C" {
        fn geteuid() -> u32;
    }
    unsafe { geteuid() }
}

#[cfg(windows)]
fn open_service() -> Result<tokio::net::windows::named_pipe::NamedPipeClient, String> {
    use std::os::windows::io::AsRawHandle;
    use windows_sys::Win32::Foundation::{CloseHandle, HANDLE};
    use windows_sys::Win32::System::Pipes::GetNamedPipeServerProcessId;
    use windows_sys::Win32::System::Threading::{
        OpenProcess, QueryFullProcessImageNameW, PROCESS_QUERY_LIMITED_INFORMATION,
    };

    let pipe = tokio::net::windows::named_pipe::ClientOptions::new()
        .open(PIPE_NAME)
        .map_err(|error| format!("pipe open failed: {error}"))?;
    let pipe_handle = pipe.as_raw_handle() as HANDLE;
    let mut server_pid = 0u32;
    if unsafe { GetNamedPipeServerProcessId(pipe_handle, &mut server_pid) } == 0 {
        return Err("could not read the pipe server process id".into());
    }
    // The installed service runs as LocalSystem: Windows does not let an ordinary program open that process, so its
    // path cannot be read. The pipe's owner says the same thing: only LocalSystem itself can be that owner.
    if pipe_owner_is_system(pipe_handle) {
        // The owner belongs to the pipe's name, not to the end that answered: an ordinary program may add an
        // instance of its own to the service's pipe, and its instance shows the same owner. What it cannot be is a
        // process of session 0, where services run and no user's program does.
        if session_of(server_pid) != Some(0) {
            return Err("the pipe was answered by a program that is not the service".into());
        }
        return Ok(pipe);
    }
    // a console service (development) runs as this user: its path can be read
    let process = unsafe { OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, 0, server_pid) };
    if process.is_null() {
        return Err("could not open the pipe server process".into());
    }
    let mut image = vec![0u16; 32768];
    let mut length = image.len() as u32;
    let query_result =
        unsafe { QueryFullProcessImageNameW(process, 0, image.as_mut_ptr(), &mut length) };
    unsafe {
        CloseHandle(process);
    }
    if query_result == 0 {
        return Err("could not read the pipe server image path".into());
    }
    let image_path = String::from_utf16_lossy(&image[..length as usize]);
    let window_path = std::env::current_exe()
        .map_err(|_| "could not read the window image path".to_string())?
        .to_string_lossy()
        .into_owned();

    #[cfg(debug_assertions)]
    let development_service = std::env::var("MISTGATE_DEV_SERVICE").ok();
    #[cfg(not(debug_assertions))]
    let development_service: Option<String> = None;

    if !server_path_allowed(&window_path, &image_path, development_service.as_deref()) {
        return Err("pipe server image is outside the trusted service path".into());
    }
    Ok(pipe)
}

/// The Windows session a process runs in, read from the system's list of processes: the service's own process
/// cannot be opened by an ordinary program (ProcessIdToSessionId is refused for it), the list can be read by anyone.
#[cfg(windows)]
fn session_of(pid: u32) -> Option<u32> {
    use windows_sys::Win32::System::RemoteDesktop::{WTSEnumerateProcessesW, WTSFreeMemory, WTS_PROCESS_INFOW};
    let mut list: *mut WTS_PROCESS_INFOW = std::ptr::null_mut();
    let mut count = 0u32;
    // null: this machine (WTS_CURRENT_SERVER_HANDLE)
    if unsafe { WTSEnumerateProcessesW(std::ptr::null_mut(), 0, 1, &mut list, &mut count) } == 0 || list.is_null() {
        return None;
    }
    let found = unsafe { std::slice::from_raw_parts(list, count as usize) }.iter().find(|p| p.ProcessId == pid).map(|p| p.SessionId);
    unsafe { WTSFreeMemory(list as _) };
    found
}

#[cfg(windows)]
fn pipe_owner_is_system(pipe: windows_sys::Win32::Foundation::HANDLE) -> bool {
    use std::ptr::null_mut;
    use windows_sys::Win32::Foundation::LocalFree;
    use windows_sys::Win32::Security::Authorization::{GetSecurityInfo, SE_KERNEL_OBJECT};
    use windows_sys::Win32::Security::{
        IsWellKnownSid, WinLocalSystemSid, OWNER_SECURITY_INFORMATION, PSECURITY_DESCRIPTOR, PSID,
    };

    let mut owner: PSID = null_mut();
    let mut descriptor: PSECURITY_DESCRIPTOR = null_mut();
    let status = unsafe {
        GetSecurityInfo(
            pipe,
            SE_KERNEL_OBJECT,
            OWNER_SECURITY_INFORMATION,
            &mut owner,
            null_mut(),
            null_mut(),
            null_mut(),
            &mut descriptor,
        )
    };
    if status != 0 {
        return false;
    }
    let system = !owner.is_null() && unsafe { IsWellKnownSid(owner, WinLocalSystemSid) } != 0;
    unsafe { LocalFree(descriptor) };
    system
}

#[cfg(any(windows, test))]
fn server_path_allowed(
    window_exe: &str,
    server_exe: &str,
    development_service: Option<&str>,
) -> bool {
    if let Some(development_service) = development_service {
        if normalize_windows_path(development_service) == normalize_windows_path(server_exe) {
            return true;
        }
    }
    let window_dir = windows_parent(window_exe);
    let server_dir = windows_parent(server_exe);
    windows_basename(server_exe).eq_ignore_ascii_case("mistgate-clientd.exe")
        && normalize_windows_path(&window_dir) == normalize_windows_path(&server_dir)
}

#[cfg(any(windows, test))]
fn normalize_windows_path(path: &str) -> String {
    path.replace('/', "\\")
        .trim_end_matches('\\')
        .to_ascii_lowercase()
}

#[cfg(any(windows, test))]
fn windows_basename(path: &str) -> &str {
    path.rsplit(['\\', '/']).next().unwrap_or(path)
}

#[cfg(any(windows, test))]
fn windows_parent(path: &str) -> String {
    path.rfind(['\\', '/'])
        .map(|index| path[..index].to_string())
        .unwrap_or_default()
}

#[cfg(test)]
mod tests {
    use super::{
        encode_request_line, matching_response_id, next_backoff, server_path_allowed, LineDecoder,
        Pending, MAX_LINE_BYTES,
    };
    use serde_json::json;
    use std::collections::HashMap;
    use std::time::Duration;

    #[test]
    fn response_matching_uses_the_request_id() {
        let (reply, _response) = tokio::sync::oneshot::channel();
        let pending = HashMap::from([(17, Pending::Request(reply))]);
        assert_eq!(
            matching_response_id(&pending, &json!({"id": 17, "result": {}})),
            Some(17)
        );
        assert_eq!(
            matching_response_id(&pending, &json!({"id": 18, "result": {}})),
            None
        );
        assert_eq!(
            matching_response_id(&pending, &json!({"event": "status", "data": {}})),
            None
        );
    }

    #[test]
    fn line_decoder_splits_partial_and_multiple_lines() {
        let mut decoder = LineDecoder::new(64);
        assert!(decoder.feed(b"{\"id\":").unwrap().is_empty());
        let lines = decoder.feed(b"1}\n{\"id\":2}\n").unwrap();
        assert_eq!(lines, vec![b"{\"id\":1}".to_vec(), b"{\"id\":2}".to_vec()]);
    }

    #[test]
    fn line_decoder_enforces_the_contract_limit() {
        let mut decoder = LineDecoder::new(MAX_LINE_BYTES);
        assert!(decoder.feed(&vec![b'x'; MAX_LINE_BYTES]).is_ok());
        assert!(decoder.feed(b"x").is_err());
    }

    #[test]
    fn request_lines_are_framed_and_capped() {
        let line = encode_request_line(2, "status", json!({})).unwrap();
        assert_eq!(line.last(), Some(&b'\n'));
        let oversized = json!({"payload": "x".repeat(MAX_LINE_BYTES)});
        assert_eq!(
            encode_request_line(3, "connect", oversized)
                .unwrap_err()
                .code,
            "bad_params"
        );
    }

    #[test]
    fn reconnect_backoff_grows_to_five_seconds() {
        let mut backoff = Duration::ZERO;
        let expected = [200, 400, 800, 1600, 3200, 5000, 5000];
        for millis in expected {
            backoff = next_backoff(backoff);
            assert_eq!(backoff, Duration::from_millis(millis));
        }
    }

    #[test]
    fn server_process_path_is_checked() {
        assert!(server_path_allowed(
            r"C:\Mistgate\Mistgate.exe",
            r"c:/mistgate/MISTGATE-CLIENTD.EXE",
            None,
        ));
        assert!(!server_path_allowed(
            r"C:\Mistgate\Mistgate.exe",
            r"C:\Other\mistgate-clientd.exe",
            None,
        ));
        assert!(server_path_allowed(
            r"C:\Mistgate\Mistgate.exe",
            r"D:\dev\mistgate-service.exe",
            Some(r"d:/DEV/MISTGATE-SERVICE.EXE"),
        ));
    }
}

/// The bridge against a socket, as on macOS.
#[cfg(all(test, unix))]
mod socket_tests {
    use super::*;
    use std::path::{Path, PathBuf};
    use std::sync::mpsc as events;
    use tauri::Listener;
    use tokio::io::{AsyncBufReadExt, BufReader};
    use tokio::net::{UnixListener, UnixStream};
    use tokio::time::timeout;

    const SOON: Duration = Duration::from_secs(10);

    struct Window {
        _app: tauri::App<tauri::test::MockRuntime>,
        bridge: BridgeState,
        heard: events::Receiver<(&'static str, String)>,
    }

    impl Window {
        fn open<S: AsyncRead + AsyncWrite + Send + 'static>(open: impl Fn() -> Result<S, String> + Send + 'static) -> Self {
            let app = tauri::test::mock_app();
            let (tell, heard) = events::channel();
            for name in ["mg://service", "mg://status"] {
                let tell = tell.clone();
                app.listen_any(name, move |event| {
                    let _ = tell.send((name, event.payload().to_string()));
                });
            }
            let (requests, receiver) = mpsc::channel(8);
            let shared = Arc::new(Shared { up: AtomicBool::new(false), generation: AtomicU64::new(0), #[cfg(target_os = "macos")] attempts: Default::default() });
            let next_id = Arc::new(AtomicU64::new(1));
            tokio::spawn(run_bridge(app.handle().clone(), receiver, shared.clone(), next_id.clone(), open));
            Window { _app: app, bridge: BridgeState { requests, shared, next_id }, heard }
        }

        async fn hears(&self, name: &str, payload: Value) {
            timeout(SOON, async {
                loop {
                    match self.heard.try_recv() {
                        Ok((heard, text)) => {
                            assert_eq!((heard, serde_json::from_str::<Value>(&text).unwrap()), (name, payload.clone()));
                            return;
                        }
                        Err(_) => tokio::time::sleep(Duration::from_millis(5)).await,
                    }
                }
            })
            .await
            .unwrap_or_else(|_| panic!("no {name} {payload}"));
        }

        fn heard_nothing(&self) {
            if let Ok(event) = self.heard.try_recv() {
                panic!("the window was told {event:?}");
            }
        }
    }

    /// A socket in a folder of its own: the path of one has room for 104 bytes only.
    struct Place(PathBuf);
    impl Place {
        fn new(name: &str) -> (Self, UnixListener) {
            let folder = PathBuf::from(format!("/tmp/mg-{name}-{}", std::process::id()));
            std::fs::create_dir(&folder).unwrap();
            let place = Place(folder);
            let listener = UnixListener::bind(place.socket()).unwrap();
            (place, listener)
        }
        fn socket(&self) -> PathBuf {
            self.0.join("s")
        }
    }
    impl Drop for Place {
        fn drop(&mut self) {
            let _ = std::fs::remove_dir_all(&self.0);
        }
    }

    async fn accept(listener: &UnixListener) -> BufReader<UnixStream> {
        BufReader::new(timeout(SOON, listener.accept()).await.expect("the window did not connect").unwrap().0)
    }

    async fn asked(service: &mut BufReader<UnixStream>, method: &str) -> u64 {
        let mut line = String::new();
        timeout(SOON, service.read_line(&mut line)).await.expect("the window asked nothing").unwrap();
        let request: Value = serde_json::from_str(&line).unwrap();
        assert_eq!(request["method"], method);
        request["id"].as_u64().unwrap()
    }

    async fn say(service: &mut BufReader<UnixStream>, message: Value) {
        service.write_all(format!("{message}\n").as_bytes()).await.unwrap();
    }

    async fn welcome(service: &mut BufReader<UnixStream>) {
        let hello = asked(service, "hello").await;
        let subscribe = asked(service, "subscribe").await;
        say(service, json!({"id": hello, "result": {"trusted": true, "api": 0}})).await;
        say(service, json!({"id": subscribe, "result": {}})).await;
    }

    #[tokio::test]
    async fn the_window_talks_to_the_service_and_finds_it_again() {
        let (place, listener) = Place::new("talk");
        let path = place.socket();
        let window = Window::open(move || open_socket(&path, own_account()));

        let mut service = accept(&listener).await;
        let hello = asked(&mut service, "hello").await;
        let subscribe = asked(&mut service, "subscribe").await;
        say(&mut service, json!({"id": hello, "result": {"trusted": true, "api": 0, "service": "1.2.3"}})).await;
        tokio::time::sleep(Duration::from_millis(50)).await;
        window.heard_nothing(); // not up before it has answered both
        assert_eq!(window.bridge.rpc("status".into(), Value::Null).await.unwrap_err().code, "service_down");
        say(&mut service, json!({"id": subscribe, "result": {}})).await;
        window.hears("mg://service", json!({"up": true})).await;
        #[cfg(target_os = "macos")]
        assert_eq!((window.bridge.is_up(), window.bridge.attempts().version.as_str()), (true, "1.2.3"));

        say(&mut service, json!({"event": "status", "data": {"state": "off"}})).await;
        window.hears("mg://status", json!({"state": "off"})).await;

        let answer = tokio::spawn({
            let bridge = window.bridge.clone();
            async move { bridge.rpc("status".into(), Value::Null).await }
        });
        let id = asked(&mut service, "status").await;
        say(&mut service, json!({"id": id, "result": {"state": "off"}})).await;
        assert_eq!(answer.await.unwrap().unwrap(), json!({"state": "off"}));

        // the service goes with a question unanswered, and comes back
        let answer = tokio::spawn({
            let bridge = window.bridge.clone();
            async move { bridge.rpc("status".into(), Value::Null).await }
        });
        asked(&mut service, "status").await;
        drop(service);
        assert_eq!(answer.await.unwrap().unwrap_err().code, "service_down");
        window.hears("mg://service", json!({"up": false})).await;
        welcome(&mut accept(&listener).await).await;
        window.hears("mg://service", json!({"up": true})).await;
    }

    /// Another program that answers in the service's place learns nothing: the window does not say a word to it.
    #[tokio::test]
    async fn a_socket_of_another_account_is_not_the_service() {
        let (place, listener) = Place::new("other");
        assert!(open_socket(&place.socket(), own_account() + 1).unwrap_err().contains("not the service"));
        let mut line = String::new();
        assert_eq!(timeout(SOON, accept(&listener).await.read_line(&mut line)).await.unwrap().unwrap(), 0, "{line}");
        drop(listener);
        // A process that another test starts at this moment holds a copy of the socket until it runs its own program.
        // Asked seldom: the calls nobody takes fill the queue (128 on macOS), and a full one refuses as a closed socket does
        let refused = async {
            loop {
                match open_socket(&place.socket(), own_account()) {
                    Ok(_) => tokio::time::sleep(Duration::from_millis(200)).await,
                    Err(error) => return error,
                }
            }
        };
        let error = timeout(SOON, refused).await.expect("a socket that nobody answers");
        assert!(error.contains("refused"), "{error}");
    }

    /// The service hangs up on an account that it does not serve: the window must not say that it is there, nor ask all the time.
    #[tokio::test]
    async fn a_service_that_hangs_up_is_not_there() {
        let (place, listener) = Place::new("hangs");
        let path = place.socket();
        let window = Window::open(move || open_socket(&path, own_account()));
        let mut calls = 0;
        let _ = timeout(Duration::from_millis(1300), async {
            loop {
                drop(accept(&listener).await);
                calls += 1;
            }
        })
        .await;
        window.heard_nothing();
        assert!((1..=3).contains(&calls), "{calls} calls in 1.3 s: the pauses must grow"); // at 0, 0.2 and 0.6 s
        #[cfg(target_os = "macos")]
        {
            let refused = || window.bridge.attempts().refused;
            let until = |want: u32| async move {
                let counted = async { while refused() != want { tokio::time::sleep(Duration::from_millis(5)).await } };
                timeout(SOON, counted).await.unwrap_or_else(|_| panic!("{} refusals are counted, not {want}", refused()));
            };
            until(calls).await;
            // one that says something and then ends has not refused the window
            let mut service = accept(&listener).await;
            asked(&mut service, "hello").await;
            asked(&mut service, "subscribe").await;
            say(&mut service, json!({"event": "status", "data": {}})).await;
            drop(service);
            until(0).await;
            drop(accept(&listener).await);
            until(1).await;
            drop(listener); // and one that is not there has not either
            until(0).await;
        }
    }

    /// A service that takes no calls: macOS refuses the next one at once (Linux would let it wait), so that the window never hangs
    /// in open_socket. It says that there is no service, and finds it when there is room again.
    #[cfg(target_os = "macos")]
    #[tokio::test]
    async fn a_service_with_a_full_queue_is_not_there_yet() {
        use std::os::fd::AsRawFd;
        extern "C" {
            fn listen(socket: i32, backlog: i32) -> i32;
        }
        let (place, listener) = Place::new("full");
        assert_eq!(unsafe { listen(listener.as_raw_fd(), 2) }, 0); // a short queue: this process may open 256 files
        let (path, (tell, told)) = (place.socket(), events::channel());
        std::thread::spawn(move || {
            let mut waiting = Vec::new();
            let (error, took) = loop {
                let from = std::time::Instant::now();
                match std::os::unix::net::UnixStream::connect(&path) {
                    Ok(call) => waiting.push(call),
                    Err(error) => break (error, from.elapsed()),
                }
            };
            let _ = tell.send((waiting, error, took));
        });
        let (waiting, error, took) = told.recv_timeout(SOON).expect("a call to a full queue hangs");
        assert_eq!(error.kind(), std::io::ErrorKind::ConnectionRefused, "{error}");
        assert!(took < Duration::from_secs(1) && !waiting.is_empty(), "{took:?}, {} calls", waiting.len());

        let (path, tries) = (place.socket(), Arc::new(AtomicU64::new(0)));
        let window = Window::open({
            let tries = tries.clone();
            move || {
                tries.fetch_add(1, Ordering::Relaxed);
                open_socket(&path, own_account())
            }
        });
        let again = async {
            while tries.load(Ordering::Relaxed) < 2 {
                tokio::time::sleep(Duration::from_millis(5)).await;
            }
        };
        timeout(SOON, again).await.expect("it does not try again");
        window.heard_nothing();
        assert_eq!(window.bridge.rpc("status".into(), Value::Null).await.unwrap_err().code, "service_down");

        for _ in &waiting {
            accept(&listener).await;
        }
        welcome(&mut accept(&listener).await).await;
        window.hears("mg://service", json!({"up": true})).await;
    }

    /// Against the real service, installed and root's. .github/macos-service.sh starts this program from the app's own place,
    /// which is how the service knows the window.
    #[tokio::test]
    #[ignore = "needs the installed service"]
    async fn the_installed_service_answers_the_window() {
        assert!(open_socket(Path::new(SOCKET_PATH), own_account()).is_err(), "the check of the account lets another one in");
        let window = Window::open(open_service);
        window.hears("mg://service", json!({"up": true})).await;
        assert_eq!(window.bridge.rpc("status".into(), Value::Null).await.unwrap()["state"], "off");
    }
}
