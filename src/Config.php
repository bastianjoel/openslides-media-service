<?php

/**
 * Configuration, loaded from environment variables. Values ending in
 * _FILE are read from the file they point to (or use the dev secret).
 */
class Config
{
    public const DEV_MODE_ENVIRONMENT_VAR = "OPENSLIDES_DEVELOPMENT";
    public const DEV_SECRET = "openslides";

    public const CONFIG_DEFAULTS = [
        "MEDIA_DATABASE_HOST" => "postgres",
        "MEDIA_DATABASE_PORT" => 5432,
        "MEDIA_DATABASE_NAME" => "openslides",
        "MEDIA_DATABASE_USER" => "openslides",
        "MEDIA_DATABASE_PASSWORD_FILE" => "/run/secrets/postgres_password",
        "MEDIA_BLOCK_SIZE" => 4096,
        "MEDIA_CLIENT_CACHE_DURATION" => 86400,
        "AUTOUPDATE_HOST" => "autoupdate",
        "AUTOUPDATE_PORT" => 9012,
    ];

    private array $values = [];

    public static function isDevMode(): bool
    {
        $value = getenv(self::DEV_MODE_ENVIRONMENT_VAR);
        return $value !== false
            && in_array(strtolower($value), ["1", "on", "true"], true);
    }

    public function init(Logger $logger): void
    {
        foreach (self::CONFIG_DEFAULTS as $config => $default) {
            if (str_ends_with($config, "_FILE")) {
                $value = $this->getConfigFrom($config);
            } else {
                $env = getenv($config);
                $value = $env === false ? $default : $env;
            }
            if ($value === "" || $value === null) {
                $logger->critical("Did not find an environment variable for '$config'");
            }
            if (is_int($default)) {
                if (!preg_match('/^\d+$/', (string) $value)) {
                    $logger->critical(
                        "Environment variable '$config' does not have the type integer"
                    );
                }
                $value = (int) $value;
            }
            $this->values[str_replace("_FILE", "", $config)] = $value;
        }
    }

    public function get(string $key): mixed
    {
        return $this->values[$key] ?? null;
    }

    private function getConfigFrom(string $config): string
    {
        $path = getenv($config) ?: self::CONFIG_DEFAULTS[$config];
        if (self::isDevMode()) {
            return self::DEV_SECRET;
        }
        $contents = @file_get_contents($path);
        return $contents === false ? "" : $contents;
    }
}