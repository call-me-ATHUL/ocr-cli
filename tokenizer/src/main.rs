use std::io::{self, Read};

#[derive(Debug)]
struct TokenRange {
    start: usize,
}

fn main() {
    if let Err(message) = run() {
        eprintln!("ocr-tokenize: {message}");
        std::process::exit(2);
    }
}

fn run() -> Result<(), String> {
    let mut args = std::env::args().skip(1);
    if args.next().as_deref() != Some("--max-tokens") {
        return Err("usage: ocr-tokenize --max-tokens N (UTF-8 text on stdin)".into());
    }
    let max_tokens = args
        .next()
        .ok_or_else(|| "missing value for --max-tokens".to_string())?
        .parse::<usize>()
        .map_err(|_| "--max-tokens must be a positive integer".to_string())?;
    if max_tokens == 0 {
        return Err("--max-tokens must be greater than zero".into());
    }
    if args.next().is_some() {
        return Err("unexpected argument".into());
    }

    let mut bytes = Vec::new();
    io::stdin()
        .read_to_end(&mut bytes)
        .map_err(|error| format!("failed to read stdin: {error}"))?;
    let text = String::from_utf8(bytes).map_err(|_| "input must be valid UTF-8".to_string())?;
    let ranges = tokenize(&text);

    println!("count={}", ranges.len());
    for (index, group) in ranges.chunks(max_tokens).enumerate() {
        let start = group.first().expect("nonempty chunk").start;
        let end = ranges
            .get((index + 1) * max_tokens)
            .map(|token| token.start)
            .unwrap_or(text.len());
        println!("chunk={start}:{end}:{}", group.len());
    }
    Ok(())
}

fn tokenize(text: &str) -> Vec<TokenRange> {
    let mut tokens = Vec::new();
    let mut chars = text.char_indices().peekable();

    while let Some((start, current)) = chars.next() {
        if current.is_whitespace() {
            continue;
        }

        let word = current.is_alphanumeric() || is_combining_mark(current);
        if word {
            while let Some(&(_, next)) = chars.peek() {
                if !(next.is_alphanumeric() || is_combining_mark(next)) {
                    break;
                }
                chars.next();
            }
        }
        tokens.push(TokenRange { start });
    }

    tokens
}

fn is_combining_mark(character: char) -> bool {
    matches!(character as u32,
        0x0300..=0x036f |
        0x1ab0..=0x1aff |
        0x1dc0..=0x1dff |
        0x20d0..=0x20ff |
        0xfe20..=0xfe2f
    )
}
