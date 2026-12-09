use std::{
    fs::{self, OpenOptions},
    io::{ErrorKind, Write as _},
    path::{Path, PathBuf},
};

use rusqlite::{Connection, OpenFlags};

use super::location::{backup_before_upgrade, restrict};

pub(in crate::sqlite_hub) fn create(connection: &Connection, source: &Path) -> PathBuf {
    restrict(source).expect("restrict isolated fixture database");
    backup_before_upgrade(connection, source, 8).expect("create production v8 checkpoint");

    let root = source.parent().expect("source parent").join("backups");
    assert_private_directory(&root);
    let mut entries = fs::read_dir(&root).expect("list production checkpoint directory");
    let checkpoint = entries
        .next()
        .expect("one production checkpoint")
        .expect("read checkpoint directory entry")
        .path();
    assert!(
        entries.next().is_none(),
        "expected a single checkpoint entry"
    );
    assert!(
        checkpoint
            .file_name()
            .and_then(|name| name.to_str())
            .and_then(|name| name.strip_prefix("hub-v8-before-upgrade-"))
            .and_then(|name| name.strip_suffix(".sqlite3"))
            .is_some_and(|stamp| {
                !stamp.is_empty() && stamp.bytes().all(|byte| byte.is_ascii_digit())
            }),
        "unexpected production checkpoint name: {}",
        checkpoint.display()
    );
    assert_private_file(&checkpoint);
    assert_no_sidecars(&checkpoint);
    checkpoint
}

pub(in crate::sqlite_hub) fn restore(checkpoint: &Path, destination: &Path) {
    assert_private_file(checkpoint);
    assert_no_sidecars(checkpoint);
    let parent = destination.parent().expect("restore destination parent");
    assert_private_directory(parent);
    assert_ne!(
        fs::canonicalize(checkpoint.parent().expect("checkpoint parent"))
            .expect("canonical checkpoint directory"),
        fs::canonicalize(parent).expect("canonical restore directory"),
        "restore must use a distinct private directory"
    );
    assert_no_sidecars(destination);

    let bytes = fs::read(checkpoint).expect("read production checkpoint bytes");
    let mut options = OpenOptions::new();
    options.write(true).create_new(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt as _;
        options.mode(0o600);
    }
    let mut output = options
        .open(destination)
        .expect("exclusively create restored checkpoint");
    output
        .write_all(&bytes)
        .expect("copy exact checkpoint bytes");
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt as _;
        output
            .set_permissions(fs::Permissions::from_mode(0o600))
            .expect("restrict restored checkpoint permissions");
    }
    drop(output);
    assert!(
        fs::read(destination).expect("reread restored checkpoint") == bytes,
        "restored checkpoint differs from production checkpoint"
    );
    assert_private_file(destination);
    assert_no_sidecars(destination);
}

pub(in crate::sqlite_hub) fn open_read_only(path: &Path) -> Connection {
    assert_private_file(path);
    assert_no_sidecars(path);
    let flags = OpenFlags::SQLITE_OPEN_READ_ONLY | OpenFlags::SQLITE_OPEN_NO_MUTEX;
    let connection =
        Connection::open_with_flags(path, flags).expect("open raw read-only checkpoint");
    // Force a real database read before checking for auxiliary files.
    connection
        .pragma_query_value(None, "user_version", |row| row.get::<_, i64>(0))
        .expect("read checkpoint header without migrating");
    assert_no_sidecars(path);
    connection
}

fn assert_private_file(path: &Path) {
    let metadata = fs::symlink_metadata(path).expect("inspect checkpoint file");
    assert!(metadata.is_file(), "checkpoint must be a regular file");
    assert_mode(&metadata, 0o600);
}

fn assert_private_directory(path: &Path) {
    let metadata = fs::symlink_metadata(path).expect("inspect checkpoint directory");
    assert!(
        metadata.is_dir(),
        "checkpoint directory must not be a symlink"
    );
    assert_mode(&metadata, 0o700);
}

#[cfg(unix)]
fn assert_mode(metadata: &fs::Metadata, mode: u32) {
    use std::os::unix::fs::PermissionsExt as _;
    assert_eq!(metadata.permissions().mode() & 0o7777, mode);
}

#[cfg(not(unix))]
fn assert_mode(_metadata: &fs::Metadata, _mode: u32) {}

fn assert_no_sidecars(path: &Path) {
    for suffix in ["-journal", "-shm", "-wal"] {
        let mut sidecar = path.as_os_str().to_os_string();
        sidecar.push(suffix);
        assert!(
            fs::symlink_metadata(&sidecar).is_err_and(|error| error.kind() == ErrorKind::NotFound),
            "unexpected or unreadable SQLite sidecar: {}",
            Path::new(&sidecar).display()
        );
    }
}
