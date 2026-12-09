use std::{
    io::{BufRead, BufReader, Read, Write},
    net::{TcpListener, TcpStream},
    sync::{
        Arc,
        atomic::{AtomicBool, AtomicUsize, Ordering},
    },
    thread::{self, JoinHandle},
    time::Duration,
};

use crate::e2e_support::final_stream;

pub(super) struct Responses {
    pub(super) endpoint: String,
    stop: Arc<AtomicBool>,
    requests: Arc<AtomicUsize>,
    worker: Option<JoinHandle<()>>,
}

impl Responses {
    pub(super) fn start() -> Self {
        let listener = TcpListener::bind("127.0.0.1:0").expect("bind loopback Responses");
        listener
            .set_nonblocking(true)
            .expect("nonblocking listener");
        let endpoint = format!("http://{}/v1", listener.local_addr().unwrap());
        let stop = Arc::new(AtomicBool::new(false));
        let requests = Arc::new(AtomicUsize::new(0));
        let stopped = Arc::clone(&stop);
        let captured = Arc::clone(&requests);
        let worker = thread::spawn(move || serve(&listener, &stopped, &captured));
        Self {
            endpoint,
            stop,
            requests,
            worker: Some(worker),
        }
    }

    pub(super) fn finish(mut self) -> usize {
        self.join();
        self.requests.load(Ordering::SeqCst)
    }

    fn join(&mut self) {
        self.stop.store(true, Ordering::SeqCst);
        if let Some(worker) = self.worker.take() {
            worker.join().expect("loopback Responses worker");
        }
    }
}

impl Drop for Responses {
    fn drop(&mut self) {
        self.join();
    }
}

fn serve(listener: &TcpListener, stop: &AtomicBool, requests: &AtomicUsize) {
    let body = final_stream("exact lookup answer");
    loop {
        match listener.accept() {
            Ok((mut stream, _)) => {
                requests.fetch_add(1, Ordering::SeqCst);
                respond(&mut stream, &body);
            }
            Err(error) if error.kind() == std::io::ErrorKind::WouldBlock => {
                // Drain queued connections before observing shutdown.
                if stop.load(Ordering::SeqCst) {
                    break;
                }
                thread::sleep(Duration::from_millis(5));
            }
            Err(error) => panic!("accept loopback Responses: {error}"),
        }
    }
}

fn respond(stream: &mut TcpStream, body: &str) {
    stream
        .set_read_timeout(Some(Duration::from_secs(5)))
        .unwrap();
    stream
        .set_write_timeout(Some(Duration::from_secs(5)))
        .unwrap();
    let mut reader = BufReader::new(&mut *stream);
    let length = read_headers(&mut reader);
    let mut request = vec![0; length];
    reader
        .read_exact(&mut request)
        .expect("bounded request body");
    serde_json::from_slice::<serde_json::Value>(&request).expect("Responses request JSON");
    let response = format!(
        "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{body}",
        body.len()
    );
    stream
        .write_all(response.as_bytes())
        .expect("fixture response");
}

fn read_headers(reader: &mut BufReader<&mut TcpStream>) -> usize {
    let mut length = None;
    let mut total = 0;
    loop {
        let mut line = String::new();
        let count = reader
            .take(8 * 1024)
            .read_line(&mut line)
            .expect("request header");
        assert!(count > 0 && line.ends_with('\n'), "bounded complete header");
        total += count;
        assert!(total <= 64 * 1024, "bounded request headers");
        if line == "\r\n" {
            break;
        }
        if let Some((name, value)) = line.split_once(':')
            && name.eq_ignore_ascii_case("content-length")
        {
            length = Some(value.trim().parse::<usize>().expect("request length"));
        }
    }
    let length = length.expect("request content length");
    assert!(length <= 1024 * 1024, "bounded fixture request");
    length
}
