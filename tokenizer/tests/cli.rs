use std::io::Write;
use std::process::{Command, Stdio};

fn run(input: &[u8], max_tokens: &str) -> std::process::Output {
    let mut child = Command::new(env!("CARGO_BIN_EXE_ocr-tokenize"))
        .args(["--max-tokens", max_tokens])
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .expect("start tokenizer process");
    child.stdin.take().unwrap().write_all(input).unwrap();
    child.wait_with_output().unwrap()
}

#[test]
fn segments_unicode_text_into_portable_tokens_and_byte_ranges() {
    let out = run("Hi, 世界! e\u{301} end.".as_bytes(), "3");
    assert!(out.status.success());
    assert_eq!(String::from_utf8(out.stdout).unwrap(), "count=7\nchunk=0:10:3\nchunk=10:19:3\nchunk=19:20:1\n");
}

#[test]
fn empty_input_has_zero_chunks() {
    let out = run(b" \n\t", "8");
    assert!(out.status.success());
    assert_eq!(String::from_utf8(out.stdout).unwrap(), "count=0\n");
}

#[test]
fn invalid_chunk_limit_is_rejected() {
    let out = run(b"some text", "0");
    assert!(!out.status.success());
    assert!(String::from_utf8(out.stderr).unwrap().contains("must be greater than zero"));
}

#[test]
fn invalid_utf8_is_rejected_without_panicking() {
    let out = run(&[0xff, 0xfe], "8");
    assert!(!out.status.success());
    assert!(String::from_utf8(out.stderr).unwrap().contains("valid UTF-8"));
}
