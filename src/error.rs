//! HTTP errors, mirroring `exceptions.py`.

use axum::http::StatusCode;
use axum::response::{IntoResponse, Response};
use axum::Json;
use serde_json::json;

#[derive(Debug)]
pub struct HttpError {
    pub message: String,
    pub status: StatusCode,
}

impl std::fmt::Display for HttpError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "{}", self.message)
    }
}

impl HttpError {
    pub fn server(message: impl Into<String>) -> Self {
        HttpError {
            message: message.into(),
            status: StatusCode::INTERNAL_SERVER_ERROR,
        }
    }

    pub fn not_found(message: impl Into<String>) -> Self {
        HttpError {
            message: message.into(),
            status: StatusCode::NOT_FOUND,
        }
    }

    pub fn bad_request(message: impl Into<String>) -> Self {
        HttpError {
            message: message.into(),
            status: StatusCode::BAD_REQUEST,
        }
    }

    /// Logs the request like the Flask errorhandler in `mediaserver.py` and
    /// returns the JSON error response.
    pub fn into_error_response(self, path: &str) -> Response {
        tracing::error!(
            "Request to {path} resulted in {}: {}",
            self.status.as_u16(),
            self.message
        );
        let body = Json(json!({ "message": format!("Media-Server: {}", self.message) }));
        (self.status, body).into_response()
    }
}

impl From<HttpError> for Response {
    fn from(error: HttpError) -> Self {
        error.into_error_response("")
    }
}
