<?php

/** Shared helpers for the test suite. */

require_once __DIR__ . "/../src/bootstrap.php";

const GET_URL = "http://media:9006/system/media/get/";
const UPLOAD_URL = "http://media:9006/internal/media/upload_mediafile/";
const DUPLICATE_URL = "http://media:9006/internal/media/duplicate_mediafile/";
const DEV_COOKIE_SECRET = "auth-dev-cookie-key";

class AssertionFailed extends Exception {}

function assertTrue(bool $condition, string $message): void
{
    if (!$condition) {
        throw new AssertionFailed($message);
    }
}

function assertEqual(mixed $expected, mixed $actual, string $message = ""): void
{
    if ($expected !== $actual) {
        $exported = var_export($actual, true);
        throw new AssertionFailed(
            ($message !== "" ? "$message: " : "")
                . "expected " . var_export($expected, true) . ", got $exported"
        );
    }
}

function assertStatus(int $expected, array $response): void
{
    assertEqual($expected, $response["status"], "Unexpected status code");
}

function assertJsonHasMessage(array $response): void
{
    $json = json_decode($response["body"], true);
    assertTrue(is_array($json) && isset($json["message"]), "Response has no json message");
}

/** Deletes all mediafiles except for id=2 and id=3 (example data). */
function resetDb(): void
{
    $conn = new PDO(
        "pgsql:host=postgres;port=5432;dbname=openslides",
        "openslides",
        "openslides",
        [PDO::ATTR_ERRMODE => PDO::ERRMODE_EXCEPTION]
    );
    $conn->exec("DELETE FROM media.mediafile_data WHERE id NOT IN (2, 3)");
}

/**
 * Performs an HTTP request.
 *
 * @return array{status: int, headers: array<string, string>, body: string}
 */
function httpRequest(string $method, string $url, ?array $json = null, bool $useCookie = false): array
{
    $headers = [];
    if ($useCookie) {
        $headers[] = "Cookie: " . Auth::COOKIE_NAME . "=" . devCookieToken();
    }
    if ($json !== null) {
        $headers[] = "Content-Type: application/json";
    }

    $ch = curl_init($url);
    curl_setopt_array($ch, [
        CURLOPT_CUSTOMREQUEST => $method,
        CURLOPT_RETURNTRANSFER => true,
        CURLOPT_HEADER => true,
        CURLOPT_FOLLOWLOCATION => false,
        CURLOPT_HTTPHEADER => $headers,
        CURLOPT_CONNECTTIMEOUT => 10,
        CURLOPT_TIMEOUT => 30,
    ]);
    if ($json !== null) {
        curl_setopt($ch, CURLOPT_POSTFIELDS, json_encode($json));
    }

    $raw = curl_exec($ch);
    if ($raw === false) {
        $error = curl_error($ch);
        curl_close($ch);
        throw new AssertionFailed("Request to $url failed: $error");
    }
    $headerSize = curl_getinfo($ch, CURLINFO_HEADER_SIZE);
    $status = curl_getinfo($ch, CURLINFO_RESPONSE_CODE);
    curl_close($ch);

    $responseHeaders = [];
    foreach (explode("\r\n", substr($raw, 0, $headerSize)) as $line) {
        if (str_contains($line, ":")) {
            [$name, $value] = explode(":", $line, 2);
            $responseHeaders[strtolower(trim($name))] = trim($value);
        }
    }

    return [
        "status" => $status,
        "headers" => $responseHeaders,
        "body" => substr($raw, $headerSize),
    ];
}

/** Creates a dummy cookie token for testing (like pyjwt.encode({"userId": 1}, secret)). */
function devCookieToken(): string
{
    $b64 = fn (string $data): string =>
        rtrim(strtr(base64_encode($data), "+/", "-_"), "=");
    $header = $b64(json_encode(["alg" => "HS256", "typ" => "JWT"]));
    $payload = $b64(json_encode(["userId" => 1]));
    $signature = $b64(hash_hmac("sha256", "$header.$payload", DEV_COOKIE_SECRET, true));
    return "bearer $header.$payload.$signature";
}

function getMediafile(int $id, bool $useCookie = true): array
{
    return httpRequest("GET", GET_URL . $id, null, $useCookie);
}