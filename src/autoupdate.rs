//! Permission checks via the autoupdate service, mirroring `auth.py`
//! (`check_file_id` / `check_meeting_mediafile_id`).

use bytes::Bytes;
use http_body_util::BodyExt;
use hyper::HeaderMap;
use hyper_util::client::legacy::Client;
use hyper_util::rt::TokioExecutor;
use serde_json::{json, Value};

use crate::config::Config;
use crate::error::HttpError;

pub const AUTHENTICATION_HEADER: &str = "authentication";

/// Headers that must not be forwarded to the autoupdate service. The Python
/// service drops all headers containing "content"; additionally hop-by-hop
/// headers are stripped because they would break the outgoing request.
fn is_forwardable_header(name: &str) -> bool {
    !name.contains("content")
        && !matches!(
            name,
            "host"
                | "connection"
                | "transfer-encoding"
                | "keep-alive"
                | "upgrade"
                | "te"
                | "trailer"
                | "expect"
                | "proxy-connection"
        )
}

pub struct FileCheck {
    pub ok: bool,
    pub file_id: Option<i32>,
    pub filename: Option<String>,
    pub auth_header: Option<String>,
}

pub struct AutoupdateClient {
    http: Client<hyper_util::client::legacy::connect::HttpConnector, http_body_util::Full<Bytes>>,
}

impl AutoupdateClient {
    pub fn new() -> Self {
        AutoupdateClient {
            http: Client::builder(TokioExecutor::new())
                .build(hyper_util::client::legacy::connect::HttpConnector::new()),
        }
    }

    /// Checks the permissions for a global mediafile id.
    pub async fn check_file_id(
        &self,
        config: &Config,
        user_id: i64,
        file_id: i32,
        request_headers: &HeaderMap,
    ) -> Result<FileCheck, HttpError> {
        let payload = json!([{
            "collection": "mediafile",
            "fields": {"id": null, "filename": null},
            "ids": [file_id],
        }]);
        let (content, auth_header) = self
            .send(config, user_id, request_headers, payload)
            .await
            .map_err(HttpError::server)?;

        // Expects: {ok: bool, filename: Optional[str]}
        let prefix = format!("mediafile/{file_id}");
        if content
            .get(format!("{prefix}/id"))
            .and_then(Value::as_i64)
            .is_none_or(|v| v != i64::from(file_id))
        {
            return Ok(FileCheck {
                ok: false,
                file_id: None,
                filename: None,
                auth_header,
            });
        }

        let Some(filename) = content.get(format!("{prefix}/filename")) else {
            return Err(HttpError::server(
                "The autoupdate did not provide a filename",
            ));
        };
        let filename = filename.as_str().map(str::to_string).unwrap_or_default();
        Ok(FileCheck {
            ok: true,
            file_id: Some(file_id),
            filename: Some(filename),
            auth_header,
        })
    }

    /// Resolves a meeting mediafile id to a global file id and filename.
    pub async fn check_meeting_mediafile_id(
        &self,
        config: &Config,
        user_id: i64,
        meeting_mediafile_id: i32,
        request_headers: &HeaderMap,
    ) -> Result<FileCheck, HttpError> {
        let payload = json!([{
            "collection": "meeting_mediafile",
            "fields": {
                "id": null,
                "mediafile_id": {
                    "type": "relation",
                    "collection": "mediafile",
                    "fields": {
                        "id": null,
                        "filename": null
                    }
                }
            },
            "ids": [meeting_mediafile_id],
        }]);
        let (content, auth_header) = self
            .send(config, user_id, request_headers, payload)
            .await
            .map_err(HttpError::server)?;

        let mmf_prefix = format!("meeting_mediafile/{meeting_mediafile_id}");
        if content
            .get(format!("{mmf_prefix}/id"))
            .and_then(Value::as_i64)
            .is_none_or(|v| v != i64::from(meeting_mediafile_id))
        {
            return Ok(FileCheck {
                ok: false,
                file_id: None,
                filename: None,
                auth_header,
            });
        }

        let Some(mediafile_id) = content
            .get(format!("{mmf_prefix}/mediafile_id"))
            .and_then(Value::as_i64)
            .filter(|id| *id != 0)
            .and_then(|id| i32::try_from(id).ok())
        else {
            return Err(HttpError::server(
                "The autoupdate did not provide a mediafile_id",
            ));
        };

        let Some(filename) = content
            .get(format!("mediafile/{mediafile_id}/filename"))
            .and_then(Value::as_str)
            .filter(|name| !name.is_empty())
        else {
            return Err(HttpError::server(
                "The autoupdate did not provide a filename",
            ));
        };

        Ok(FileCheck {
            ok: true,
            file_id: Some(mediafile_id),
            filename: Some(filename.to_string()),
            auth_header,
        })
    }

    /// Sends the check request to the autoupdate service and returns the
    /// parsed JSON object and the (possibly refreshed) authentication header.
    async fn send(
        &self,
        config: &Config,
        user_id: i64,
        request_headers: &HeaderMap,
        payload: Value,
    ) -> Result<(Value, Option<String>), String> {
        let url = config.autoupdate_url(user_id);
        tracing::debug!("Send check request: {url}: {payload}");

        let mut builder = hyper::Request::builder()
            .method(hyper::Method::POST)
            .uri(url.as_str());
        for (name, value) in request_headers.iter() {
            let name = name.as_str();
            if !is_forwardable_header(name) {
                continue;
            }
            if let (Ok(name), Ok(value)) = (
                hyper::header::HeaderName::from_bytes(name.as_bytes()),
                hyper::header::HeaderValue::from_bytes(value.as_bytes()),
            ) {
                builder = builder.header(name, value);
            }
        }
        let request = builder
            .header(hyper::header::CONTENT_TYPE, "application/json")
            .body(http_body_util::Full::from(payload.to_string()))
            .map_err(|e| format!("The server didn't respond ({e})"))?;

        let response = self
            .http
            .request(request)
            .await
            .map_err(|e| format!("The server didn't respond ({e})"))?;

        let status = response.status();
        let auth_header = response
            .headers()
            .get(AUTHENTICATION_HEADER)
            .and_then(|value| value.to_str().ok())
            .map(str::to_string);

        let body = response
            .into_body()
            .collect()
            .await
            .map_err(|e| format!("The server didn't respond ({e})"))?
            .to_bytes();

        if status != hyper::StatusCode::OK {
            return Err(format!(
                "The server responded with an unexpected code {}: {}",
                status.as_u16(),
                String::from_utf8_lossy(&body)
            ));
        }

        let content: Value = serde_json::from_slice(&body)
            .map_err(|_| "The Response does not contain valid JSON.".to_string())?;
        if !content.is_object() {
            return Err("The returned content is not a dict.".to_string());
        }
        Ok((content, auth_header))
    }
}
