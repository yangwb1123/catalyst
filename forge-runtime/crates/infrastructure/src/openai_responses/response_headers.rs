use reqwest::{Response, header};

pub(super) fn has_event_stream_content_type(response: &Response) -> bool {
    let mut values = response.headers().get_all(header::CONTENT_TYPE).iter();
    let Some(value) = values.next() else {
        return false;
    };
    if values.next().is_some() {
        return false;
    }
    value
        .to_str()
        .ok()
        .is_some_and(is_event_stream_content_type)
}

pub(super) fn is_event_stream_content_type(value: &str) -> bool {
    if value.contains(',') {
        return false;
    }
    let mut parts = value.split(';');
    if !parts
        .next()
        .is_some_and(|media_type| media_type.trim().eq_ignore_ascii_case("text/event-stream"))
    {
        return false;
    }
    let mut saw_charset = false;
    for parameter in parts {
        let Some((name, value)) = parameter.trim().split_once('=') else {
            return false;
        };
        if saw_charset || !name.trim().eq_ignore_ascii_case("charset") {
            return false;
        }
        let value = value.trim();
        let value = if let Some(quoted) = value.strip_prefix('"') {
            let Some(quoted) = quoted.strip_suffix('"') else {
                return false;
            };
            if quoted.contains('"') {
                return false;
            }
            quoted
        } else {
            if value.contains('"') {
                return false;
            }
            value
        };
        if !value.eq_ignore_ascii_case("utf-8") {
            return false;
        }
        saw_charset = true;
    }
    true
}
