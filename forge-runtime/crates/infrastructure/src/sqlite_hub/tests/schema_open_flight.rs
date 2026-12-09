use super::{Admission, HubStoreError, admit};
use crate::sqlite_hub::schema::location;

#[test]
fn overlapping_opens_share_only_the_same_path_terminal_failure() {
    let root = tempfile::tempdir().unwrap();
    let first = root.path().join("hub.sqlite3");
    let alias = root.path().join("./hub.sqlite3");
    let other = root.path().join("other.sqlite3");
    let key = location::open_key(&first).unwrap();
    let Admission::Leader(leader) = admit(key.clone()) else {
        panic!("first open must lead");
    };
    let Admission::Follower(peer) = admit(location::open_key(&alias).unwrap()) else {
        panic!("a second open for the same path must wait");
    };
    let Admission::Leader(independent) = admit(location::open_key(&other).unwrap()) else {
        panic!("another database must be independent");
    };
    independent.finish(Ok(()));

    let error = HubStoreError::Unavailable {
        message: "external writer exhausted the real SQLite budget".into(),
    };
    let worker = std::thread::spawn(move || peer.wait());
    leader.finish(Err(error.clone()));
    assert_eq!(worker.join().unwrap(), Err(error));
    assert!(
        matches!(admit(key), Admission::Leader(_)),
        "no cached failure"
    );
}

#[test]
fn unfinished_open_wakes_same_path_waiters_without_caching_a_result() {
    let root = tempfile::tempdir().unwrap();
    let key = root.path().join("unwinding.sqlite3");
    let Admission::Leader(leader) = admit(key.clone()) else {
        panic!("first open must lead");
    };
    let Admission::Follower(peer) = admit(key.clone()) else {
        panic!("a second open for the same path must wait");
    };
    drop(leader);
    assert!(matches!(
        peer.wait(),
        Err(HubStoreError::Unavailable { .. })
    ));
    assert!(matches!(admit(key), Admission::Leader(_)));
}
