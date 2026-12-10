//! Configuration, mirroring `config_handling.py` and the environment handling of
//! `osauthlib.config`.

use std::env;
use std::fs;
use std::process;

pub const DEV_MODE_ENVIRONMENT_VAR: &str = "OPENSLIDES_DEVELOPMENT";
/// Secret used as database password in development mode (see DEV_SECRET).
const DEV_SECRET: &str = "openslides";

const AUTH_DEV_COOKIE_SECRET: &str = "auth-dev-cookie-key";
const AUTH_COOKIE_KEY_FILE: &str = "AUTH_COOKIE_KEY_FILE";
const DEFAULT_AUTH_COOKIE_KEY_FILE: &str = "/run/secrets/auth_cookie_key";

/// Values of `OPENSLIDES_DEVELOPMENT` that enable development mode.
const DEV_MODE_TRUE: &[&str] = &["1", "on", "true"];

#[derive(Debug, Clone)]
pub struct Config {
    pub database_host: String,
    pub database_port: u16,
    pub database_name: String,
    pub database_user: String,
    pub database_password: String,
    pub media_block_size: usize,
    pub media_client_cache_duration: i64,
    pub autoupdate_host: String,
    pub autoupdate_port: u16,
    pub message_bus_host: String,
    pub message_bus_port: u16,
    pub cookie_secret: String,
    pub dev_mode: bool,
}

fn is_dev_mode() -> bool {
    match env::var(DEV_MODE_ENVIRONMENT_VAR) {
        Ok(value) => DEV_MODE_TRUE.contains(&value.to_lowercase().as_str()),
        Err(_) => false,
    }
}

fn critical(message: impl AsRef<str>) -> ! {
    tracing::error!("{}", message.as_ref());
    process::exit(1);
}

/// Reads a value from the environment or falls back to the default. An empty
/// value is treated like in the Python service: the service exits with an error.
fn env_or_default(key: &str, default: &str) -> String {
    match env::var(key) {
        Ok(value) => {
            if value.is_empty() {
                critical(format!("Did not find an environment variable for '{key}'"));
            }
            value
        }
        Err(_) => default.to_string(),
    }
}

fn env_parse<T: std::str::FromStr>(key: &str, default: &str) -> T {
    let value = env_or_default(key, default);
    value.parse().unwrap_or_else(|_| {
        critical(format!(
            "Environment variable '{key}' does not have a valid type (value: '{value}')"
        ))
    })
}

/// For values ending on `_FILE`: in dev mode the dev secret is used, otherwise
/// the secret is read from the file pointed to by the environment variable.
fn secret_from_file(key: &str, default_path: &str) -> String {
    let path = env_or_default(key, default_path);
    if is_dev_mode() {
        return DEV_SECRET.to_string();
    }
    fs::read_to_string(&path)
        .unwrap_or_else(|e| critical(format!("Could not read secret file '{path}': {e}")))
}

fn read_secret_file(key_env: &str, default_path: &str) -> String {
    let path = env::var(key_env).unwrap_or_else(|_| default_path.to_string());
    let content = fs::read_to_string(&path)
        .unwrap_or_else(|e| critical(format!("Could not read secret file '{path}': {e}")));
    if content.is_empty() {
        critical(format!("No secret defined in {path} ({key_env})"));
    }
    content
}

impl Config {
    pub fn from_env() -> Config {
        let dev_mode = is_dev_mode();
        let cookie_secret = if dev_mode {
            AUTH_DEV_COOKIE_SECRET.to_string()
        } else {
            read_secret_file(AUTH_COOKIE_KEY_FILE, DEFAULT_AUTH_COOKIE_KEY_FILE)
        };

        Config {
            database_host: env_or_default("MEDIA_DATABASE_HOST", "postgres"),
            database_port: env_parse("MEDIA_DATABASE_PORT", "5432"),
            database_name: env_or_default("MEDIA_DATABASE_NAME", "openslides"),
            database_user: env_or_default("MEDIA_DATABASE_USER", "openslides"),
            database_password: secret_from_file(
                "MEDIA_DATABASE_PASSWORD_FILE",
                "/run/secrets/postgres_password",
            ),
            media_block_size: env_parse("MEDIA_BLOCK_SIZE", "4096"),
            media_client_cache_duration: env_parse("MEDIA_CLIENT_CACHE_DURATION", "86400"),
            autoupdate_host: env_or_default("AUTOUPDATE_HOST", "autoupdate"),
            autoupdate_port: env_parse("AUTOUPDATE_PORT", "9012"),
            message_bus_host: env_or_default("MESSAGE_BUS_HOST", "localhost"),
            message_bus_port: env_parse("MESSAGE_BUS_PORT", "6379"),
            cookie_secret,
            dev_mode,
        }
    }

    pub fn autoupdate_url(&self, user_id: i64) -> String {
        format!(
            "http://{}:{}/internal/autoupdate?user_id={user_id}&single=1",
            self.autoupdate_host, self.autoupdate_port
        )
    }

    pub fn message_bus_url(&self) -> String {
        format!(
            "redis://{}:{}",
            self.message_bus_host, self.message_bus_port
        )
    }
}
