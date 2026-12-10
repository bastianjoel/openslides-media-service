<?php

/**
 * Dummy autoupdate service for testing the media service.
 * Mirrors the responses of the real autoupdate service for testing.
 */

$path = parse_url($_SERVER["REQUEST_URI"] ?? "/", PHP_URL_PATH) ?: "/";
$method = $_SERVER["REQUEST_METHOD"] ?? "GET";

if ($method !== "POST" || $path !== "/internal/autoupdate") {
    http_response_code(404);
    header("Content-Type: application/json");
    echo "null";
    exit;
}

$body = file_get_contents("php://input") ?: "";
$request = json_decode($body, true);
file_put_contents("php://stderr", "dummy_autoupdate gets: $body\n");

$fileId = is_array($request) ? ($request[0]["ids"][0] ?? null) : null;

function respondJson(mixed $data, int $status = 200): never
{
    http_response_code($status);
    header("Content-Type: application/json");
    echo json_encode($data, JSON_UNESCAPED_SLASHES);
    exit;
}

function respondRaw(string $text, int $status = 200): never
{
    http_response_code($status);
    header("Content-Type: text/html; charset=utf-8");
    echo $text;
    exit;
}

// Valid response from autoupdate, but not found in DB
if ($fileId === 1) {
    respondJson(["mediafile/1/id" => 1, "mediafile/1/filename" => "Does not exist"]);
}

// OK-cases for dummy data
if ($fileId === 2) {
    respondJson(["mediafile/2/id" => 2, "mediafile/2/filename" => "A.txt"]);
}
if ($fileId === 3) {
    respondJson(["mediafile/3/id" => 3, "mediafile/3/filename" => "in.jpg"]);
}

// OK-cases for uploaded data
if (in_array($fileId, [4, 5, 6, 7], true)) {
    respondJson(["mediafile/$fileId/id" => $fileId, "mediafile/$fileId/filename" => "$fileId"]);
}

// invalid responses
if ($fileId === 10) {
    respondJson([null]);
}
if ($fileId === 11) {
    respondRaw("some text");
}
if ($fileId === 12) {
    respondRaw("An error", 500);
}
if ($fileId === 13) {
    respondJson([]);
}
if ($fileId === 14) {
    respondJson(["mediafile/14/id" => 14]);
}

// not found or no perms
if ($fileId === 20) {
    respondJson(new stdClass());
}

respondJson(new stdClass(), 404);