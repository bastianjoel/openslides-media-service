//! Authentication via the refresh-id cookie, mirroring the parts of
//! `osauthlib` used by the media service (`AuthHandler.authenticate_only_refresh_id`
//! and `Validator.verify_only_cookie`).

use base64::Engine;
use hmac::{Hmac, Mac};
use serde_json::Value;
use sha2::Sha256;

use crate::error::HttpError;
use crate::sessions::SessionTracker;

pub const COOKIE_NAME: &str = "refreshId";
pub const ANONYMOUS_USER: i64 = 0;

#[derive(Debug)]
pub enum AuthError {
    /// Wrong format, invalid or expired credentials (maps to a redirect or
    /// "Could not parse auth cookie").
    Credentials,
    /// The session was logged out.
    Session(String),
    /// Infrastructure error (e.g. message bus not reachable) -> HTTP 500.
    Server(String),
}

impl From<crate::sessions::SessionsError> for AuthError {
    fn from(e: crate::sessions::SessionsError) -> Self {
        AuthError::Server(e.message)
    }
}

/// Tries to check and read a user_id from a given refresh_id. An empty
/// refresh_id results in the anonymous user (like in osauthlib).
pub async fn authenticate_only_refresh_id(
    refresh_id: &str,
    cookie_secret: &str,
    sessions: &SessionTracker,
) -> Result<i64, AuthError> {
    tracing::debug!("Try to authenticate only with RefreshId: {refresh_id}");
    if refresh_id.is_empty() {
        tracing::debug!("No refresh_id given");
        return Ok(ANONYMOUS_USER);
    }

    // The cookie must be formatted as "bearer <jwt>".
    if refresh_id.len() < 7 || !refresh_id.starts_with("bearer ") {
        return Err(AuthError::Credentials);
    }
    let encoded_jwt = &refresh_id[7..];

    let claims = match decode_hs256(encoded_jwt, cookie_secret) {
        Ok(claims) => claims,
        Err(JwtError::Expired) => return Err(AuthError::Credentials),
        Err(JwtError::InvalidSignature) => return Err(AuthError::Credentials),
        Err(JwtError::Invalid) => return Err(AuthError::Credentials),
    };

    // Check whether the session was logged out.
    if let Some(session_id) = claims.get("sessionId").and_then(Value::as_str) {
        if sessions.is_session_invalid(session_id).await? {
            return Err(AuthError::Session("The session is invalid".into()));
        }
    }

    // The user_id must be an integer.
    match claims.get("userId") {
        Some(Value::Number(number)) if number.is_i64() || number.is_u64() => {
            Ok(number.as_i64().unwrap_or(i64::MAX))
        }
        _ => Err(AuthError::Credentials),
    }
}

/// Maps an authentication error to the appropriate HTTP error for the
/// authenticated endpoints.
pub fn auth_error_to_http(error: AuthError) -> HttpError {
    match error {
        AuthError::Credentials => HttpError::server("Could not parse auth cookie"),
        AuthError::Session(message) => HttpError::server(message),
        AuthError::Server(message) => HttpError::server(message),
    }
}

/// Extracts the (percent-decoded) refresh id cookie from a Cookie header.
pub fn extract_refresh_id_cookie(cookie_header: &str) -> String {
    for part in cookie_header.split(';') {
        let part = part.trim();
        if let Some((name, value)) = part.split_once('=') {
            if name.trim() == COOKIE_NAME {
                return percent_encoding::percent_decode_str(value.trim())
                    .decode_utf8_lossy()
                    .into_owned();
            }
        }
    }
    String::new()
}

// ---------------------------------------------------------------------------
// Minimal HS256 JWT verification (equivalent to PyJWT's
// `jwt.decode(token, secret, algorithms=["HS256"])`).
// ---------------------------------------------------------------------------

#[derive(Debug)]
pub enum JwtError {
    Expired,
    InvalidSignature,
    Invalid,
}

fn b64url_decode(input: &str) -> Result<Vec<u8>, JwtError> {
    base64::engine::general_purpose::URL_SAFE_NO_PAD
        .decode(input)
        .or_else(|_| base64::engine::general_purpose::URL_SAFE.decode(input))
        .map_err(|_| JwtError::Invalid)
}

fn constant_time_eq(a: &[u8], b: &[u8]) -> bool {
    if a.len() != b.len() {
        return false;
    }
    let mut diff = 0u8;
    for (x, y) in a.iter().zip(b) {
        diff |= x ^ y;
    }
    diff == 0
}

pub fn decode_hs256(token: &str, secret: &str) -> Result<Value, JwtError> {
    let parts: Vec<&str> = token.split('.').collect();
    if parts.len() != 3 || parts.iter().any(|part| part.is_empty()) {
        return Err(JwtError::Invalid);
    }

    // Header must declare the HS256 algorithm.
    let header: Value =
        serde_json::from_slice(&b64url_decode(parts[0])?).map_err(|_| JwtError::Invalid)?;
    if header.get("alg").and_then(Value::as_str) != Some("HS256") {
        return Err(JwtError::Invalid);
    }

    // Verify the signature over the exact "header.payload" string.
    let signing_input = format!("{}.{}", parts[0], parts[1]);
    let mut mac =
        Hmac::<Sha256>::new_from_slice(secret.as_bytes()).map_err(|_| JwtError::Invalid)?;
    mac.update(signing_input.as_bytes());
    let expected = b64url_decode(parts[2])?;
    if !constant_time_eq(&mac.finalize().into_bytes(), &expected) {
        return Err(JwtError::InvalidSignature);
    }

    let claims: Value =
        serde_json::from_slice(&b64url_decode(parts[1])?).map_err(|_| JwtError::Invalid)?;

    // Validate exp/nbf if present.
    let now = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_secs() as i64)
        .unwrap_or(0);
    if let Some(exp) = claims.get("exp").and_then(Value::as_i64) {
        if now >= exp {
            return Err(JwtError::Expired);
        }
    }
    if let Some(nbf) = claims.get("nbf").and_then(Value::as_i64) {
        if now < nbf {
            return Err(JwtError::Invalid);
        }
    }

    Ok(claims)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn hmac_sha256(secret: &[u8], data: &str) -> String {
        use base64::Engine;
        let mut mac = Hmac::<Sha256>::new_from_slice(secret).unwrap();
        mac.update(data.as_bytes());
        base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(mac.finalize().into_bytes())
    }

    fn make_token(secret: &str, claims: &str, alg: &str) -> String {
        use base64::Engine;
        let header = base64::engine::general_purpose::URL_SAFE_NO_PAD
            .encode(format!(r#"{{"alg":"{alg}","typ":"JWT"}}"#));
        let payload = base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(claims);
        let sig = hmac_sha256(secret.as_bytes(), &format!("{header}.{payload}"));
        format!("{header}.{payload}.{sig}")
    }

    #[test]
    fn valid_token() {
        let token = make_token("secret", r#"{"userId": 1}"#, "HS256");
        let claims = decode_hs256(&token, "secret").unwrap();
        assert_eq!(claims["userId"], 1);
    }

    #[test]
    fn wrong_secret() {
        let token = make_token("secret", r#"{"userId": 1}"#, "HS256");
        assert!(matches!(
            decode_hs256(&token, "other"),
            Err(JwtError::InvalidSignature)
        ));
    }

    #[test]
    fn wrong_algorithm() {
        let token = make_token("secret", r#"{"userId": 1}"#, "HS512");
        assert!(matches!(
            decode_hs256(&token, "secret"),
            Err(JwtError::Invalid)
        ));
    }

    #[test]
    fn expired_token() {
        let token = make_token("secret", r#"{"userId": 1, "exp": 1}"#, "HS256");
        assert!(matches!(
            decode_hs256(&token, "secret"),
            Err(JwtError::Expired)
        ));
    }

    #[tokio::test]
    async fn empty_cookie_is_anonymous() {
        let sessions = SessionTracker::new("redis://localhost:1");
        assert_eq!(
            authenticate_only_refresh_id("", "secret", &sessions)
                .await
                .unwrap(),
            ANONYMOUS_USER
        );
    }

    #[test]
    fn extract_cookie() {
        let header = format!("{COOKIE_NAME}=bearer abc.def.ghi; other=1");
        assert_eq!(extract_refresh_id_cookie(&header), "bearer abc.def.ghi");
    }
}
