// Programs run with the administrator's rights: the installer inside the setup program, and the service's own "install"
// behind the window's "Fix it". What is run so must not be replaceable by a program of the user.
use std::os::windows::ffi::OsStrExt;
use std::path::Path;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use windows_sys::Win32::Foundation::{CloseHandle, GetLastError, ERROR_CANCELLED, ERROR_SHARING_VIOLATION, INVALID_HANDLE_VALUE, WAIT_OBJECT_0};
use windows_sys::Win32::Storage::FileSystem::{CreateFileW, FILE_FLAG_BACKUP_SEMANTICS, OPEN_EXISTING};
use windows_sys::Win32::System::Threading::{GetExitCodeProcess, WaitForSingleObject, INFINITE};
use windows_sys::Win32::UI::Shell::{IsUserAnAdmin, ShellExecuteExW, SEE_MASK_NOCLOSEPROCESS, SHELLEXECUTEINFOW};

const FILE_WRITE_DATA: u32 = 0x2; // of a folder: to put a file into it
const FILE_DELETE_CHILD: u32 = 0x40;
const DELETE: u32 = 0x1_0000;
const WRITE_DAC: u32 = 0x4_0000;
const WRITE_OWNER: u32 = 0x8_0000;

pub fn wide(text: &std::ffi::OsStr) -> Vec<u16> {
    text.encode_wide().chain(Some(0)).collect()
}

/// Whether Windows gives this program the right to the file or folder. One that another program keeps from being opened
/// counts too: Windows looks at the rights first, so they were there, and that program may let go of it later.
fn may(path: &Path, right: u32) -> bool {
    unsafe {
        let handle = CreateFileW(wide(path.as_os_str()).as_ptr(), right, 7, std::ptr::null(), OPEN_EXISTING, FILE_FLAG_BACKUP_SEMANTICS, std::ptr::null_mut());
        if handle == INVALID_HANDLE_VALUE {
            return GetLastError() == ERROR_SHARING_VIOLATION;
        }
        CloseHandle(handle);
        true
    }
}

/// Whether a program without the administrator's rights could swap the folder for its own. The service in it runs
/// as the system, so such a folder would hand the system to any program of the user. Asked of Windows directly:
/// may this (unelevated) program delete or rename what lies in any folder above? The folder's own contents are
/// closed by the installer (installer.nsh).
/// ponytail: a setup started as administrator cannot ask this way and lets every folder through; the installer's
/// own closing of the folder still holds there.
#[cfg_attr(not(feature = "setup"), allow(dead_code))]
pub fn open_to_user(path: &str) -> bool {
    if unsafe { IsUserAnAdmin() } != 0 {
        return false;
    }
    swappable(Path::new(path))
}

fn swappable(path: &Path) -> bool {
    path.ancestors().skip(1).filter(|above| above.exists()).any(|above| may(above, FILE_DELETE_CHILD))
}

/// Whether a program of the user could change the file, or put a library beside it that it would load.
fn changeable(file: &Path) -> bool {
    let Some(folder) = file.parent() else { return true };
    let any = |path: &Path, rights: &[u32]| rights.iter().any(|&right| may(path, right));
    any(file, &[FILE_WRITE_DATA, DELETE, WRITE_DAC, WRITE_OWNER])
        || any(folder, &[FILE_WRITE_DATA, DELETE, WRITE_DAC, WRITE_OWNER])
        || swappable(file)
}

#[cfg_attr(not(feature = "setup"), allow(dead_code))] // the codes are for the setup program
pub enum Ran {
    Ended(u32),
    Denied(u32),
    NotStarted(u32),
}

/// Runs a program with Windows' permission prompt and waits for its end, at most for the time given (counted from the
/// person's answer).
pub fn run_as_admin(file: &Path, args: &str, limit: Option<Duration>) -> Ran {
    let (verb, exe, args) = (wide("runas".as_ref()), wide(file.as_os_str()), wide(args.as_ref()));
    unsafe {
        let mut run: SHELLEXECUTEINFOW = std::mem::zeroed();
        run.cbSize = std::mem::size_of::<SHELLEXECUTEINFOW>() as u32;
        run.fMask = SEE_MASK_NOCLOSEPROCESS;
        run.lpVerb = verb.as_ptr();
        run.lpFile = exe.as_ptr();
        run.lpParameters = args.as_ptr();
        if ShellExecuteExW(&mut run) == 0 || run.hProcess.is_null() {
            let error = GetLastError();
            return if error == ERROR_CANCELLED { Ran::Denied(error) } else { Ran::NotStarted(error) };
        }
        let mut code = 1u32;
        if WaitForSingleObject(run.hProcess, limit.map_or(INFINITE, |limit| limit.as_millis() as u32)) == WAIT_OBJECT_0 {
            GetExitCodeProcess(run.hProcess, &mut code);
        }
        CloseHandle(run.hProcess);
        Ran::Ended(code)
    }
}

/// "Fix it" on "The service does not answer": the service's own program registers and starts it ("install" does both, over
/// what is there as well). "started" says that Windows took it; that the service answers, the window hears from the bridge.
pub fn fix_service() -> &'static str {
    static BUSY: AtomicBool = AtomicBool::new(false);
    let Some(service) = std::env::current_exe().ok().and_then(|exe| Some(exe.parent()?.join("mistgate-clientd.exe"))) else {
        return "failed";
    };
    // a window that is an administrator's already gives the program no more than it has itself
    let elevated = unsafe { IsUserAnAdmin() } != 0;
    if !service.is_file() || !elevated && changeable(&service) || BUSY.swap(true, Ordering::SeqCst) {
        return "failed";
    }
    let ran = run_as_admin(&service, "install", Some(Duration::from_secs(60)));
    BUSY.store(false, Ordering::SeqCst);
    match ran {
        Ran::Ended(0) => "started",
        Ran::Denied(_) => "denied",
        Ran::Ended(_) | Ran::NotStarted(_) => "failed",
    }
}

#[cfg(test)]
mod tests {
    use super::{changeable, may, FILE_WRITE_DATA};
    use std::os::windows::fs::OpenOptionsExt;
    use std::path::Path;

    #[test]
    fn a_file_the_user_can_change_is_not_run() {
        let dir = std::env::temp_dir().join(format!("mistgate-elevate-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let file = dir.join("mistgate-clientd.exe");
        std::fs::write(&file, b"x").unwrap();
        assert!(changeable(&file));
        // held by a program that lets others only read: it is no less the user's
        let held = std::fs::OpenOptions::new().read(true).share_mode(1).open(&file).unwrap();
        assert!(may(&file, FILE_WRITE_DATA));
        drop(held);
        let _ = std::fs::remove_dir_all(&dir);
    }

    #[test]
    fn a_file_of_windows_may_be_run() {
        // CI runs as an administrator, who may change much; the system's own files belong to TrustedInstaller
        if unsafe { windows_sys::Win32::UI::Shell::IsUserAnAdmin() } == 0 {
            assert!(!changeable(Path::new(r"C:\Windows\System32\whoami.exe")));
        }
    }
}
