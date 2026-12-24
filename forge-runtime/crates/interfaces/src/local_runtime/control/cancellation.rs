//! Each active Run has one private, short-lived local mailbox. Sending a
//! datagram never targets an OS process ID and cannot signal an unrelated Run.
use super::{Error, Result};
use crate::runtime_domain::Cancellation;
use std::path::Path;

#[cfg(unix)]
pub(super) use unix::{Listener, request};

#[cfg(unix)]
mod unix {
    use super::{Cancellation, Error, Path, Result};
    use std::{
        fs::{self, File, Metadata, OpenOptions},
        io,
        os::unix::{
            fs::{DirBuilderExt, FileTypeExt, MetadataExt, OpenOptionsExt},
            net::UnixDatagram,
        },
        path::PathBuf,
        time::Duration,
    };

    struct Address {
        _dir: File,
        path: PathBuf,
    }

    #[cfg(not(target_os = "linux"))]
    fn short_address(db: &Path, run: &str) -> io::Result<(PathBuf, String)> {
        use sha2::{Digest, Sha256};
        let uid = nix::unistd::geteuid().as_raw();
        let file = db.symlink_metadata()?;
        let mut hash = Sha256::new();
        hash.update(file.dev().to_be_bytes());
        hash.update(file.ino().to_be_bytes());
        hash.update(run.as_bytes());
        Ok((
            PathBuf::from(format!("/tmp/.forge-rt-{uid}")),
            format!("{:x}", hash.finalize()),
        ))
    }

    impl Address {
        fn new(database: &Path, run: &str, create: bool) -> io::Result<Self> {
            #[cfg(target_os = "linux")]
            let path = database
                .parent()
                .ok_or(io::ErrorKind::InvalidInput)?
                .join(".runtime-control");
            // On other Unix hosts the absolute state path can exceed the
            // kernel socket name limit even for a default user profile.
            #[cfg(not(target_os = "linux"))]
            let (path, run) = short_address(database, run)?;
            if create {
                match fs::DirBuilder::new().mode(0o700).create(&path) {
                    Err(e) if e.kind() != io::ErrorKind::AlreadyExists => return Err(e),
                    _ => {}
                }
            }
            let dir = OpenOptions::new()
                .read(true)
                .custom_flags(libc::O_DIRECTORY | libc::O_NOFOLLOW)
                .open(&path)?;
            let meta = dir.metadata()?;
            if meta.uid() != nix::unistd::geteuid().as_raw() || meta.mode() & 0o077 != 0 {
                return Err(io::ErrorKind::PermissionDenied.into());
            }
            // Pin the private directory and keep long state paths out of sun_path.
            #[cfg(target_os = "linux")]
            let path = PathBuf::from(format!(
                "/proc/self/fd/{}",
                std::os::fd::AsRawFd::as_raw_fd(&dir)
            ));
            Ok(Self {
                _dir: dir,
                path: path.join(run),
            })
        }

        fn remove_stale(&self) -> io::Result<()> {
            match self.path.symlink_metadata() {
                Ok(meta) if owned_socket(&meta) => fs::remove_file(&self.path),
                Ok(_) => Err(io::ErrorKind::AlreadyExists.into()),
                Err(err) if err.kind() == io::ErrorKind::NotFound => Ok(()),
                Err(err) => Err(err),
            }
        }
    }

    fn owned_socket(meta: &Metadata) -> bool {
        meta.file_type().is_socket()
            && meta.nlink() == 1
            && meta.uid() == nix::unistd::geteuid().as_raw()
    }

    pub(in crate::local_runtime::control) struct Listener {
        address: Address,
        socket: UnixDatagram,
        metadata: Metadata,
    }

    impl Listener {
        // Caller holds the Hub execution guard, including during stale cleanup.
        pub fn bind(db: &Path, run: &str) -> Result<Self> {
            let address = Address::new(db, run, true).map_err(|_| Error::Unavailable)?;
            address.remove_stale().map_err(|_| Error::Unavailable)?;
            let socket = UnixDatagram::bind(&address.path).map_err(|_| Error::Unavailable)?;
            socket
                .set_nonblocking(true)
                .map_err(|_| Error::Unavailable)?;
            let metadata = address
                .path
                .symlink_metadata()
                .map_err(|_| Error::Unavailable)?;
            Ok(Self {
                address,
                socket,
                metadata,
            })
        }

        pub async fn listen(&self, cancellation: Cancellation) {
            let mut bytes = [0; 7];
            loop {
                match self.socket.recv(&mut bytes) {
                    Ok(6) if &bytes[..6] == b"cancel" => break,
                    Err(e) if e.kind() != io::ErrorKind::WouldBlock => break,
                    _ => tokio::time::sleep(Duration::from_millis(25)).await,
                }
            }
            cancellation.cancel();
        }
    }

    impl Drop for Listener {
        fn drop(&mut self) {
            let path = &self.address.path;
            if path.symlink_metadata().is_ok_and(|m| {
                owned_socket(&m) && m.ino() == self.metadata.ino() && m.dev() == self.metadata.dev()
            }) {
                let _ = fs::remove_file(path);
            }
        }
    }

    pub(in crate::local_runtime::control) fn request(db: &Path, run: &str) -> Result<()> {
        let address = Address::new(db, run, false).map_err(|_| Error::Unavailable)?;
        if !address
            .path
            .symlink_metadata()
            .is_ok_and(|m| owned_socket(&m))
        {
            return Err(Error::Conflict);
        }
        let socket = UnixDatagram::unbound().map_err(|_| Error::Unavailable)?;
        socket
            .set_nonblocking(true)
            .map_err(|_| Error::Unavailable)?;
        socket
            .send_to(b"cancel", &address.path)
            .map_err(|_| Error::Conflict)?;
        Ok(())
    }
}

#[cfg(not(unix))]
pub(super) struct Listener;
#[cfg(not(unix))]
impl Listener {
    pub fn bind(_: &Path, _: &str) -> Result<Self> {
        Err(Error::Unavailable)
    }
    pub async fn listen(&self, _: Cancellation) {}
}
#[cfg(not(unix))]
pub(super) fn request(_: &Path, _: &str) -> Result<()> {
    Err(Error::Unavailable)
}
