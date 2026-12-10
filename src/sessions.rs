//! Tracking of logged out sessions via the Redis message bus, mirroring
//! `osauthlib.session_handler` / `osauthlib.message_bus`.

use std::collections::HashMap;
use std::time::{SystemTime, UNIX_EPOCH};

const LOGOUT_TOPIC: &str = "logout";
/// Sessions are considered invalid for PRUNE_TIME after logout.
const PRUNE_TIME_MS: i64 = 660_000;

#[derive(Debug)]
pub struct SessionsError {
    pub message: String,
}

impl From<redis::RedisError> for SessionsError {
    fn from(e: redis::RedisError) -> Self {
        SessionsError {
            message: format!("Could not read from the message bus: {e}"),
        }
    }
}

struct Inner {
    last_id: String,
    invalid_sessions: HashMap<String, i64>,
}

pub struct SessionTracker {
    redis_url: String,
    manager: tokio::sync::Mutex<Option<redis::aio::ConnectionManager>>,
    state: tokio::sync::Mutex<Inner>,
}

fn now_ms() -> i64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_millis() as i64)
        .unwrap_or(0)
}

impl SessionTracker {
    pub fn new(redis_url: &str) -> Self {
        SessionTracker {
            redis_url: redis_url.to_string(),
            manager: tokio::sync::Mutex::new(None),
            state: tokio::sync::Mutex::new(Inner {
                last_id: "0-0".to_string(),
                invalid_sessions: HashMap::new(),
            }),
        }
    }

    /// Lazily connects to Redis (like the lazy `redis.Redis()` in Python).
    async fn manager(&self) -> Result<redis::aio::ConnectionManager, SessionsError> {
        let mut guard = self.manager.lock().await;
        if let Some(manager) = guard.as_ref() {
            return Ok(manager.clone());
        }
        let client = redis::Client::open(self.redis_url.clone()).map_err(|e| SessionsError {
            message: format!("Could not open Redis connection: {e}"),
        })?;
        let manager = redis::aio::ConnectionManager::new(client)
            .await
            .map_err(|e| SessionsError {
                message: format!("Could not connect to Redis: {e}"),
            })?;
        *guard = Some(manager.clone());
        Ok(manager)
    }

    pub async fn is_session_invalid(&self, session_id: &str) -> Result<bool, SessionsError> {
        self.update_invalid_sessions().await?;
        Ok(self
            .state
            .lock()
            .await
            .invalid_sessions
            .contains_key(session_id))
    }

    async fn update_invalid_sessions(&self) -> Result<(), SessionsError> {
        let min_timestamp = now_ms() - PRUNE_TIME_MS;

        // Prune old entries.
        {
            let mut state = self.state.lock().await;
            state
                .invalid_sessions
                .retain(|_, timestamp| *timestamp >= min_timestamp);
        }

        // Determine the stream id to read from: either the last read id or
        // (if more recent) the id from PRUNE_TIME ago.
        let start_id = {
            let state = self.state.lock().await;
            let last_timestamp: i64 = state
                .last_id
                .split('-')
                .next()
                .and_then(|ts| ts.parse().ok())
                .unwrap_or(0);
            if min_timestamp > last_timestamp {
                min_timestamp.to_string()
            } else {
                state.last_id.clone()
            }
        };

        let mut manager = self.manager().await?;
        let reply: redis::Value = redis::cmd("XREAD")
            .arg("STREAMS")
            .arg(LOGOUT_TOPIC)
            .arg(&start_id)
            .query_async(&mut manager)
            .await?;

        // Response format: [[stream, [[id, [field, value, ...]], ...]], ...]
        let entries: Vec<redis::Value> = match reply {
            redis::Value::Nil => Vec::new(),
            redis::Value::Array(streams) => streams
                .into_iter()
                .find_map(|stream| match stream {
                    redis::Value::Array(items) if items.len() == 2 => items.into_iter().nth(1),
                    _ => None,
                })
                .and_then(|entries| match entries {
                    redis::Value::Array(entries) => Some(entries),
                    _ => None,
                })
                .unwrap_or_default(),
            _ => Vec::new(),
        };

        if !entries.is_empty() {
            let mut state = self.state.lock().await;
            let mut last_entry_id = start_id;
            for entry in entries {
                let redis::Value::Array(fields) = entry else {
                    continue;
                };
                let mut iter = fields.into_iter();
                let Some(redis::Value::BulkString(id)) = iter.next() else {
                    continue;
                };
                let id = String::from_utf8_lossy(&id).into_owned();
                let session_id = loop {
                    match (iter.next(), iter.next()) {
                        (
                            Some(redis::Value::BulkString(key)),
                            Some(redis::Value::BulkString(value)),
                        ) => {
                            if key == b"sessionId" {
                                break String::from_utf8_lossy(&value).into_owned();
                            }
                        }
                        _ => break String::new(),
                    }
                };
                if session_id.is_empty() {
                    continue;
                }
                let timestamp: i64 = id
                    .split('-')
                    .next()
                    .and_then(|ts| ts.parse().ok())
                    .unwrap_or(0);
                state.invalid_sessions.insert(session_id, timestamp);
                last_entry_id = id;
            }
            state.last_id = last_entry_id;
        }

        Ok(())
    }
}
