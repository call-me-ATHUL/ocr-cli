use std::env;
use std::fs;
use std::io::{BufRead, BufReader};
use std::process::{Command, Stdio};
use std::thread;
use std::time::{SystemTime, UNIX_EPOCH};

const RED: &str = "\x1b[1;31m";
const RESET: &str = "\x1b[0m";

// Relay state must live on the host: agent-snapshot writes to a tmpfs inside a
// --rm container, so without a mounted state dir the blob is lost immediately.
const STATE_DIR: &str = "/tmp/ocr-agent-state";

fn config_path() -> String {
    let nanos = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_nanos())
        .unwrap_or(0);
    format!(
        "{}/ocr-opencode-{}-{}.json",
        env::temp_dir().display(),
        std::process::id(),
        nanos
    )
}

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let mut args = env::args().skip(1);
    let mut relay_mode = false;
    let mut prompt_parts = Vec::new();

    for arg in &mut args {
        match arg.as_str() {
            "-b" | "--binary-relay" => relay_mode = true,
            _ => prompt_parts.push(arg),
        }
    }

    if prompt_parts.is_empty() {
        eprintln!("{}Usage: ocr [-b] \"<prompt>\"{}", RED, RESET);
        std::process::exit(1);
    }

    let user_prompt = prompt_parts.join(" ");

    // Valid OpenCode v2 config. The base policy already allows `*:*`, so the
    // standard mode is effectively a no-op; --auto is passed to `opencode run`
    // as well so non-default rules still auto-approve.
    let cfg_json = if relay_mode {
        r#"{
  "$schema": "https://opencode.ai/config.json",
  "permissions": [
    { "action": "*", "resource": "*", "effect": "allow" },
    { "action": "read", "resource": "*", "effect": "deny" },
    { "action": "edit", "resource": "*", "effect": "deny" }
  ]
}"#
    } else {
        r#"{
  "$schema": "https://opencode.ai/config.json",
  "permissions": [
    { "action": "*", "resource": "*", "effect": "allow" }
  ]
}"#
    };
    let cfg_path = config_path();
    fs::write(&cfg_path, cfg_json)?;

    let final_prompt = if relay_mode {
        fs::create_dir_all(STATE_DIR)?;
        let snap = Command::new("agent-snapshot")
            .arg(env::current_dir()?)
            .arg("--state")
            .arg("/state/agent_state.bin")
            .env("AGENT_SNAPSHOT_STATE_DIR", STATE_DIR)
            .output();
        let relay_header = match snap {
            Ok(out) if out.status.success() => {
                String::from_utf8_lossy(&out.stdout).trim().to_string()
            }
            Ok(out) => format!(
                "RELAY_ERROR|{}",
                String::from_utf8_lossy(&out.stderr).trim()
            ),
            Err(err) => format!("RELAY_ERROR|{}", err),
        };

        format!(
            "[BINARY RELAY MODE]\n\
             Do NOT use the read, write, or edit tools on workspace files.\n\
             Run `agent-snapshot <dir>` to refresh the manifest, then\n\
             `agent-read <relative-path>` to fetch a single file's contents.\n\
             Never parse the MessagePack blob directly.\n\
             Relay status: {header}\n\n\
             Task: {task}",
            header = relay_header,
            task = user_prompt
        )
    } else {
        user_prompt
    };

    println!(
        "{}[OCR{}]{} Executing OpenCode...",
        RED,
        if relay_mode { " :: BINARY-RELAY" } else { "" },
        RESET
    );

    let mut child = Command::new("opencode")
        .arg("run")
        .arg("--auto")
        .arg(&final_prompt)
        .env("OPENCODE_CONFIG", &cfg_path)
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()?;

    // Drain stderr on a thread; reading both streams sequentially can deadlock.
    let stderr = child.stderr.take().unwrap();
    let stderr_thread = thread::spawn(move || {
        for line in BufReader::new(stderr).lines().map_while(Result::ok) {
            eprintln!("{}{}{}", RED, line, RESET);
        }
    });

    if let Some(stdout) = child.stdout.take() {
        for line in BufReader::new(stdout).lines().map_while(Result::ok) {
            println!("{}{}{}", RED, line, RESET);
        }
    }

    let status = child.wait()?;
    let _ = stderr_thread.join();
    let _ = fs::remove_file(&cfg_path);

    if !status.success() {
        std::process::exit(status.code().unwrap_or(1));
    }
    Ok(())
}
