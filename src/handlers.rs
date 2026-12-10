//! Request handlers, mirroring `mediaserver.py`.

use std::sync::Arc;

use axum::body::Body;
use axum::extract::{Path, State};
use axum::http::{header, HeaderMap, HeaderValue, StatusCode};
use axum::response::{IntoResponse, Redirect, Response};
use base64::Engine;
use bytes::Bytes;
use serde_json::Value;
use tokio_util::io::ReaderStream;

use crate::auth::{self, authenticate_only_refresh_id, extract_refresh_id_cookie, AuthError};
use crate::autoupdate::AUTHENTICATION_HEADER;
use crate::error::HttpError;
use crate::AppState;

/// Flask's <int:> converter: optional minus sign followed by digits.
fn parse_id(raw: &str) -> Option<i32> {
    let digits = raw.strip_prefix('-').unwrap_or(raw);
    if digits.is_empty() || !digits.bytes().all(|byte| byte.is_ascii_digit()) {
        return None;
    }
    raw.parse::<i32>().ok()
}

/// Returns the authenticated user id, or the response to return instead
/// (redirect for invalid logins, 500 for infrastructure errors).
async fn authenticated_user(state: &Arc<AppState>, headers: &HeaderMap) -> Result<i64, Response> {
    let cookie = headers
        .get(header::COOKIE)
        .and_then(|value| value.to_str().ok())
        .map(extract_refresh_id_cookie)
        .unwrap_or_default();

    match authenticate_only_refresh_id(&cookie, &state.config.cookie_secret, &state.sessions).await
    {
        Ok(user_id) => Ok(user_id),
        Err(AuthError::Credentials) => {
            // check_login_valid(): an invalid login redirects to "/".
            Err(Redirect::to("/").into_response())
        }
        Err(error) => Err(auth::auth_error_to_http(error).into_error_response("")),
    }
}

/// GET /system/media/get/{file_id}
pub async fn serve(
    state: State<Arc<AppState>>,
    headers: HeaderMap,
    Path(id): Path<String>,
) -> Response {
    let Some(file_id) = parse_id(&id) else {
        return not_found_plain();
    };
    serve_for(&state, &headers, file_id, None).await
}

/// GET /system/media/get-meeting/{meeting_mediafile_id}
pub async fn serve_meeting(
    state: State<Arc<AppState>>,
    headers: HeaderMap,
    Path(id): Path<String>,
) -> Response {
    let Some(meeting_mediafile_id) = parse_id(&id) else {
        return not_found_plain();
    };
    serve_for(
        &state,
        &headers,
        meeting_mediafile_id,
        Some(meeting_mediafile_id),
    )
    .await
}

async fn serve_for(
    state: &Arc<AppState>,
    headers: &HeaderMap,
    id: i32,
    meeting_mediafile_id: Option<i32>,
) -> Response {
    let route = if meeting_mediafile_id.is_some() {
        "get-meeting"
    } else {
        "get"
    };
    let path = format!("/system/media/{route}/{id}");

    let user_id = match authenticated_user(state, headers).await {
        Ok(user_id) => user_id,
        Err(response) => return response,
    };

    // Check permissions via the autoupdate service.
    let check = if let Some(meeting_mediafile_id) = meeting_mediafile_id {
        state
            .autoupdate
            .check_meeting_mediafile_id(&state.config, user_id, meeting_mediafile_id, headers)
            .await
    } else {
        state
            .autoupdate
            .check_file_id(&state.config, user_id, id, headers)
            .await
    };
    let check = match check {
        Ok(check) => check,
        Err(error) => return error.into_error_response(&path),
    };

    if !check.ok {
        return HttpError::not_found("Not Found.").into_error_response(&path);
    }

    let file_id = check.file_id.unwrap_or(id);
    let filename = check.filename.unwrap_or_default();
    tracing::debug!("Filename for \"{file_id}\" is {filename}");

    // Query file from db.
    let (data, mimetype) = match state.database.get_file(file_id).await {
        Ok(result) => result,
        Err(error) => return error.into_error_response(&path),
    };

    // http headers can only be encoded using latin1; unmappable characters
    // are replaced with "?", like `filename.encode("latin1", errors="replace")`.
    let filename_latin1: Vec<u8> = filename
        .chars()
        .map(|c| if (c as u32) <= 0xFF { c as u8 } else { b'?' })
        .collect();
    let disposition = format!(
        "attachment; filename=\"{}\"",
        String::from_utf8_lossy(&filename_latin1)
    );

    let mut response = Response::new(Body::from_stream(ReaderStream::with_capacity(
        std::io::Cursor::new(data),
        state.config.media_block_size.max(1),
    )));
    let response_headers = response.headers_mut();
    response_headers.insert(
        header::CONTENT_TYPE,
        HeaderValue::from_str(&mimetype)
            .unwrap_or_else(|_| HeaderValue::from_static("application/octet-stream")),
    );
    if let Ok(value) = HeaderValue::from_bytes(&disposition.into_bytes()) {
        response_headers.insert(header::CONTENT_DISPOSITION, value);
    }

    let client_cache_duration = state.config.media_client_cache_duration;
    if client_cache_duration > 0 && !state.config.dev_mode {
        if let Ok(value) =
            HeaderValue::from_str(&format!("private, max-age={client_cache_duration}"))
        {
            response_headers.insert(header::CACHE_CONTROL, value);
        }
    }

    if let Some(auth_header) = &check.auth_header {
        if let (Ok(name), Ok(value)) = (
            header::HeaderName::from_bytes(AUTHENTICATION_HEADER.as_bytes()),
            HeaderValue::from_str(auth_header),
        ) {
            response_headers.insert(name, value);
        }
    }

    response
}

/// POST /internal/media/upload_mediafile/
pub async fn upload(State(state): State<Arc<AppState>>, body: Bytes) -> Response {
    const PATH: &str = "/internal/media/upload_mediafile/";
    let body_str = String::from_utf8_lossy(&body).into_owned();
    let dejson: Value = match serde_json::from_slice(&body) {
        Ok(value) => value,
        Err(_) => {
            return HttpError::bad_request("request.data is not json").into_error_response(PATH)
        }
    };

    let file = match dejson.get("file").and_then(Value::as_str) {
        Some(file) => file,
        None => {
            return HttpError::bad_request("cannot decode base64 file").into_error_response(PATH)
        }
    };
    let file_data = match base64::engine::general_purpose::STANDARD.decode(file) {
        Ok(data) => data,
        Err(_) => {
            return HttpError::bad_request("cannot decode base64 file").into_error_response(PATH)
        }
    };

    let file_id = match parse_json_int(dejson.get("id")) {
        Some(file_id) => file_id,
        None => {
            return HttpError::bad_request(format!(
                "The post request.data is not in right format: {body_str}"
            ))
            .into_error_response(PATH)
        }
    };
    let mimetype = match dejson.get("mimetype").and_then(Value::as_str) {
        Some(mimetype) => mimetype.to_string(),
        None => {
            return HttpError::bad_request(format!(
                "The post request.data is not in right format: {body_str}"
            ))
            .into_error_response(PATH)
        }
    };

    tracing::debug!("to database {file_id} {mimetype}");
    if let Err(error) = state
        .database
        .set_mediafile(file_id, file_data, mimetype)
        .await
    {
        return error.into_error_response(PATH);
    }
    StatusCode::OK.into_response()
}

/// POST /internal/media/duplicate_mediafile/
pub async fn duplicate(State(state): State<Arc<AppState>>, body: Bytes) -> Response {
    const PATH: &str = "/internal/media/duplicate_mediafile/";
    let body_str = String::from_utf8_lossy(&body).into_owned();
    let dejson: Value = match serde_json::from_slice(&body) {
        Ok(value) => value,
        Err(_) => {
            return HttpError::bad_request("request.data is not json").into_error_response(PATH)
        }
    };

    let (Some(source_id), Some(target_id)) = (
        parse_json_int(dejson.get("source_id")),
        parse_json_int(dejson.get("target_id")),
    ) else {
        return HttpError::bad_request(format!(
            "The post request.data is not in right format: {body_str}"
        ))
        .into_error_response(PATH);
    };

    tracing::debug!("source_id {source_id} and target_id {target_id}");
    // Query file source_id from db.
    let (data, mimetype) = match state.database.get_file(source_id).await {
        Ok(result) => result,
        Err(error) => return error.into_error_response(PATH),
    };
    // Insert mediafile in target_id into db.
    if let Err(error) = state
        .database
        .set_mediafile(target_id, data, mimetype)
        .await
    {
        return error.into_error_response(PATH);
    }
    StatusCode::OK.into_response()
}

/// Parses a JSON value like Python's `int(value)`: integers and integer
/// strings are accepted, floats only if they have no fractional part.
fn parse_json_int(value: Option<&Value>) -> Option<i32> {
    let parsed: Option<i128> = match value? {
        Value::Number(number) if number.is_i64() => number.as_i64().map(i128::from),
        Value::Number(number) if number.is_u64() => number.as_u64().map(|v| v as i128),
        Value::Number(number) => number
            .as_f64()
            .filter(|f| f.fract() == 0.0)
            .map(|f| f as i128),
        Value::String(string) => string.trim().parse::<i128>().ok(),
        _ => None,
    };
    parsed.and_then(|v| i32::try_from(v).ok())
}

fn not_found_plain() -> Response {
    (StatusCode::NOT_FOUND, "404 Not Found").into_response()
}
