//! OpenSlides media service (Rust implementation).
//!
//! Mirrors the Python Flask service in `openslides-media-service/src`.

mod auth;
mod autoupdate;
mod cache;
mod config;
mod database;
mod error;
mod handlers;
mod sessions;

use std::sync::Arc;

use axum::response::{IntoResponse, Response};
use axum::routing::{get, post};
use axum::{Json, Router};
use serde_json::json;

use crate::config::Config;
use crate::database::Database;
use crate::sessions::SessionTracker;

const DEFAULT_HOST: &str = "0.0.0.0";
const DEFAULT_PORT: u16 = 9006;

#[derive(Clone)]
pub struct AppState {
    pub config: Config,
    pub database: Arc<Database>,
    pub autoupdate: Arc<autoupdate::AutoupdateClient>,
    pub sessions: Arc<SessionTracker>,
}

#[tokio::main]
async fn main() {
    tracing_subscriber::fmt()
        .with_env_filter(
            tracing_subscriber::EnvFilter::try_from_default_env()
                .unwrap_or_else(|_| "info,openslides_media_service=debug".into()),
        )
        .init();

    let config = Config::from_env();
    tracing::info!("Started media server");

    let state = Arc::new(AppState {
        database: Arc::new(Database::new(&config)),
        autoupdate: Arc::new(autoupdate::AutoupdateClient::new()),
        sessions: Arc::new(SessionTracker::new(&config.message_bus_url())),
        config,
    });

    // Wait for Postgres and apply the schema (mirrors entrypoint.sh).
    state.database.init().await;

    let app = Router::new()
        .route("/system/media/get/{file_id}", get(handlers::serve))
        .route(
            "/system/media/get-meeting/{meeting_mediafile_id}",
            get(handlers::serve_meeting),
        )
        .route("/internal/media/upload_mediafile/", post(handlers::upload))
        .route(
            "/internal/media/duplicate_mediafile/",
            post(handlers::duplicate),
        )
        .route("/health", get(health))
        .fallback(|| async { (axum::http::StatusCode::NOT_FOUND, "404 Not Found") })
        .with_state(state);

    let host = std::env::var("HOST").unwrap_or_else(|_| DEFAULT_HOST.to_string());
    let port: u16 = std::env::var("PORT")
        .ok()
        .and_then(|value| value.parse().ok())
        .unwrap_or(DEFAULT_PORT);
    let listener = tokio::net::TcpListener::bind((host.as_str(), port))
        .await
        .unwrap_or_else(|e| {
            tracing::error!("Cannot bind to {host}:{port}: {e}");
            std::process::exit(1)
        });

    axum::serve(listener, app)
        .with_graceful_shutdown(shutdown_signal())
        .await
        .expect("Server error");
}

async fn health() -> Response {
    (axum::http::StatusCode::OK, Json(json!({"status": "ok"}))).into_response()
}

/// Shuts down on SIGINT/SIGTERM, like the signal handlers in mediaserver.py.
async fn shutdown_signal() {
    let ctrl_c = async {
        tokio::signal::ctrl_c().await.ok();
    };

    #[cfg(unix)]
    let terminate = async {
        use tokio::signal::unix::{signal, SignalKind};
        if let Ok(mut signal) = signal(SignalKind::terminate()) {
            signal.recv().await;
        }
    };
    #[cfg(not(unix))]
    let terminate = std::future::pending::<()>();

    tokio::select! {
        _ = ctrl_c => {},
        _ = terminate => {},
    }

    tracing::info!("Stopping the server...");
    tracing::info!("Done!");
}
