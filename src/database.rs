//! Database access, mirroring `database.py`.

use std::time::Duration;

use tokio::sync::Mutex;
use tokio_postgres::{Client, Config as PgConfig, NoTls};

use std::sync::Arc;

use crate::cache::MediaCache;
use crate::config::Config;
use crate::error::HttpError;

const SCHEMA_SQL: &str = include_str!("schema.sql");
const TEST_DATA_SQL: &str = include_str!("test_data.sql");

pub struct Database {
    pg_config: PgConfig,
    client: Mutex<Option<Arc<Client>>>,
    cache: Mutex<MediaCache>,
    add_test_files: bool,
}

impl Database {
    pub fn new(config: &Config) -> Self {
        let mut pg_config = PgConfig::new();
        pg_config.host(&config.database_host);
        pg_config.port(config.database_port);
        pg_config.dbname(&config.database_name);
        pg_config.user(&config.database_user);
        pg_config.password(&config.database_password);
        Database {
            pg_config,
            client: Mutex::new(None),
            cache: Mutex::new(MediaCache::new(20)),
            add_test_files: std::env::var("MEDIA_ADD_TEST_FILES").ok().as_deref() == Some("1"),
        }
    }

    async fn connect(&self) -> Result<Arc<Client>, HttpError> {
        let (client, connection) = self
            .pg_config
            .connect(NoTls)
            .await
            .map_err(|e| HttpError::server(format!("Database connect error: {e}")))?;
        tokio::spawn(async move {
            if let Err(e) = connection.await {
                tracing::debug!("Postgres connection error: {e}");
            }
        });
        Ok(Arc::new(client))
    }

    /// Waits for Postgres and applies the schema (and test data if requested),
    /// mirroring the `entrypoint.sh` behavior.
    pub async fn init(&self) {
        loop {
            match self.apply_schema().await {
                Ok(()) => return,
                Err(e) => {
                    tracing::info!("Waiting for Postgres server to become available... ({e})");
                    tokio::time::sleep(Duration::from_secs(3)).await;
                }
            }
        }
    }

    async fn apply_schema(&self) -> Result<(), HttpError> {
        let test_files = self.add_test_files;
        self.with_client(|client| async move {
            client.batch_execute(SCHEMA_SQL).await?;
            if test_files {
                client.batch_execute(TEST_DATA_SQL).await?;
            }
            Ok(())
        })
        .await
    }

    /// Runs a query with the shared client. On connection errors (no server
    /// error reported), the client is reset and the query is retried once,
    /// mirroring the psycopg2 `InterfaceError` handling.
    async fn with_client<T, F, Fut>(&self, query: F) -> Result<T, HttpError>
    where
        F: Fn(Arc<Client>) -> Fut,
        Fut: std::future::Future<Output = Result<T, tokio_postgres::Error>>,
    {
        for attempt in 0..2 {
            let client = {
                let mut guard = self.client.lock().await;
                if guard.is_none() {
                    *guard = Some(self.connect().await?);
                }
                let client: Arc<Client> = guard.as_ref().unwrap().clone();
                client
            };

            match query(client).await {
                Ok(value) => return Ok(value),
                Err(e) => {
                    if let Some(db_error) = e.as_db_error() {
                        return Err(HttpError::server(format!(
                            "Database error {}: {}",
                            db_error.code().code(),
                            db_error.message()
                        )));
                    }
                    // Connection was reset: drop it and reconnect.
                    *self.client.lock().await = None;
                    tracing::info!("Database connection has been reset. Reconnect...");
                    if attempt == 1 {
                        return Err(HttpError::server(format!("Database error: {e}")));
                    }
                }
            }
        }
        unreachable!()
    }

    pub async fn get_file(&self, file_id: i32) -> Result<(Vec<u8>, String), HttpError> {
        if let Some(media) = self.cache.lock().await.get_media(file_id) {
            return Ok(media);
        }

        let row = self
            .with_client(|client| async move {
                client
                    .query_opt(
                        "SELECT data, mimetype FROM media.mediafile_data WHERE id = $1",
                        &[&file_id],
                    )
                    .await
            })
            .await?;

        let (data, mimetype) = row
            .map(|row| (row.get::<_, Vec<u8>>(0), row.get::<_, String>(1)))
            .ok_or_else(|| {
                HttpError::not_found(format!(
                    "The mediafile with id {file_id} could not be found."
                ))
            })?;

        self.cache
            .lock()
            .await
            .set_media(file_id, (data.clone(), mimetype.clone()));
        Ok((data, mimetype))
    }

    pub async fn set_mediafile(
        &self,
        file_id: i32,
        media: Vec<u8>,
        mimetype: String,
    ) -> Result<(), HttpError> {
        self.with_client(|client| {
            let media = media.clone();
            let mimetype = mimetype.clone();
            async move {
                client
                    .execute(
                        "INSERT INTO media.mediafile_data (id, data, mimetype) VALUES ($1, $2, $3)",
                        &[&file_id, &media, &mimetype],
                    )
                    .await?;
                Ok(())
            }
        })
        .await
    }
}
