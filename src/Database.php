<?php

/**
 * Database access via PDO. Bytea columns are transferred as hex strings,
 * which is robust across PHP/Postgres driver versions.
 */
class Database
{
    private ?PDO $connection = null;
    private LRUCache $cache;

    public function __construct(private Config $config, private Logger $logger)
    {
        $this->cache = new LRUCache(20);
    }

    /**
     * Returns [data, mimetype] for the given file id.
     *
     * @return array{0: string, 1: string}
     */
    public function getFile(int $fileId): array
    {
        if ($this->cache->has($fileId)) {
            $this->logger->info("Cache: Return $fileId from cache");
            return $this->cache->get($fileId);
        }

        while (true) {
            try {
                $connection = $this->getConnection();
                $stmt = $connection->prepare(
                    "SELECT encode(data, 'hex') AS data, mimetype "
                    . "FROM media.mediafile_data WHERE id = ?"
                );
                $stmt->execute([$fileId]);
                $row = $stmt->fetch(PDO::FETCH_ASSOC);
                if (!$row) {
                    throw new NotFoundError(
                        "The mediafile with id $fileId could not be found."
                    );
                }
                $media = [hex2bin((string) $row["data"]), (string) $row["mimetype"]];
                $this->cache->set($fileId, $media);
                return $media;
            } catch (PDOException $e) {
                if ($this->isConnectionError($e)) {
                    $this->closeConnection();
                    $this->logger->info("Database connection has been reset. Reconnect...");
                    continue;
                }
                $this->logger->error(
                    "Error during retrieving a mediafile: " . $e->getMessage()
                );
                throw new ServerError("Database error {$e->getCode()}: {$e->getMessage()}");
            }
        }
    }

    public function setMediafile(int $fileId, string $media, string $mimetype): void
    {
        while (true) {
            try {
                $connection = $this->getConnection();
                $stmt = $connection->prepare(
                    "INSERT INTO media.mediafile_data (id, data, mimetype) "
                    . "VALUES (?, decode(?, 'hex'), ?)"
                );
                $stmt->execute([$fileId, strtoupper(bin2hex($media)), $mimetype]);
                break;
            } catch (PDOException $e) {
                if ($this->isConnectionError($e)) {
                    $this->closeConnection();
                    $this->logger->info("Database connection has been reset. Reconnect...");
                    continue;
                }
                $this->logger->error(
                    "Error during inserting a mediafile: " . $e->getMessage()
                );
                throw new ServerError("Database error {$e->getCode()}: {$e->getMessage()}");
            }
        }
    }

    public function shutdown(): void
    {
        $this->closeConnection();
    }

    private function getConnection(): PDO
    {
        if ($this->connection === null) {
            try {
                $this->connection = new PDO(
                    "pgsql:host=" . $this->config->get("MEDIA_DATABASE_HOST")
                        . ";port=" . $this->config->get("MEDIA_DATABASE_PORT")
                        . ";dbname=" . $this->config->get("MEDIA_DATABASE_NAME"),
                    $this->config->get("MEDIA_DATABASE_USER"),
                    (string) $this->config->get("MEDIA_DATABASE_PASSWORD"),
                    [PDO::ATTR_ERRMODE => PDO::ERRMODE_EXCEPTION]
                );
            } catch (PDOException $e) {
                $this->logger->error(
                    "Error during connect to the database: " . $e->getMessage()
                );
                throw new ServerError(
                    "Database connect error {$e->getCode()}: {$e->getMessage()}"
                );
            }
        }
        return $this->connection;
    }

    private function closeConnection(): void
    {
        $this->connection = null;
    }

    /** SQLSTATE class 08 = connection exceptions. */
    private function isConnectionError(PDOException $e): bool
    {
        return str_starts_with((string) $e->getCode(), "08");
    }
}