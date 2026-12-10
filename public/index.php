<?php

/** Front controller / entrypoint of the media server. */

require_once __DIR__ . "/../src/bootstrap.php";

$logger = new Logger();
$uri = $_SERVER["REQUEST_URI"] ?? "/";

try {
    $config = new Config();
    $config->init($logger);
    $logger->info("Started media server");

    $database = new Database($config, $logger);
    register_shutdown_function([$database, "shutdown"]);

    $server = new Server($config, $logger, $database, new Autoupdate($config, $logger));

    $path = parse_url($_SERVER["REQUEST_URI"] ?? "/", PHP_URL_PATH) ?: "/";
    $method = $_SERVER["REQUEST_METHOD"] ?? "GET";
    $matches = [];

    if ($method === "GET" && preg_match("#^/system/media/get/(\d+)$#", $path, $matches)) {
        $server->serve((int) $matches[1], null);
    } elseif (
        $method === "GET"
        && preg_match("#^/system/media/get-meeting/(\d+)$#", $path, $matches)
    ) {
        $server->serve(null, (int) $matches[1]);
    } elseif ($method === "POST" && preg_match("#^/internal/media/upload_mediafile/?$#", $path)) {
        $server->uploadMediafile();
    } elseif (
        $method === "POST"
        && preg_match("#^/internal/media/duplicate_mediafile/?$#", $path)
    ) {
        $server->duplicateMediafile();
    } else {
        throw new NotFoundError();
    }
} catch (HttpError $error) {
    $logger->error(
        "Request to $uri resulted in {$error->statusCode}: {$error->errorMessage}"
    );
    http_response_code($error->statusCode);
    header("Content-Type: application/json");
    echo json_encode(["message" => "Media-Server: " . $error->errorMessage]);
} catch (Throwable $error) {
    $logger->error("Unhandled error: " . (string) $error);
    http_response_code(500);
    header("Content-Type: application/json");
    echo json_encode(["message" => "Media-Server: Internal server error"]);
}