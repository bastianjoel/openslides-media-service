<?php

/**
 * Client for the autoupdate service, used to check permissions and
 * resolve filenames for mediafiles.
 */
class Autoupdate
{
    public function __construct(private Config $config, private Logger $logger) {}

    /**
     * Checks the permission for a mediafile id.
     *
     * Returns a triple [ok, filename, authHeader]. If ok=false, the user
     * has no perms or the object does not exist. If authHeader is returned,
     * it must be set in the response.
     *
     * @return array{0: bool, 1: ?string, 2: ?string}
     */
    public function checkFileId(int $fileId, array $headers): array
    {
        $userId = $this->authenticate();
        $url = $this->url($userId);
        $payload = [
            [
                "collection" => "mediafile",
                "fields" => ["id" => null, "filename" => null],
                "ids" => [$fileId],
            ],
        ];
        $this->logger->debug("Send check request: $url: " . json_encode($payload));

        [$content, $authHeader] = $this->send($url, $payload, $headers);

        if (($content["mediafile/$fileId/id"] ?? null) !== $fileId) {
            return [false, null, $authHeader];
        }

        if (!array_key_exists("mediafile/$fileId/filename", $content)) {
            throw new ServerError("The autoupdate did not provide a filename");
        }

        return [true, $content["mediafile/$fileId/filename"], $authHeader];
    }

    /**
     * Resolves a meeting_mediafile_id to a global file_id and filename.
     *
     * Returns a quadruple [ok, file_id, filename, authHeader].
     *
     * @return array{0: bool, 1: ?int, 2: ?string, 3: ?string}
     */
    public function checkMeetingMediafileId(int $meetingMediafileId, array $headers): array
    {
        $userId = $this->authenticate();
        $url = $this->url($userId);
        $payload = [
            [
                "collection" => "meeting_mediafile",
                "fields" => [
                    "id" => null,
                    "mediafile_id" => [
                        "type" => "relation",
                        "collection" => "mediafile",
                        "fields" => [
                            "id" => null,
                            "filename" => null,
                        ],
                    ],
                ],
                "ids" => [$meetingMediafileId],
            ],
        ];
        $this->logger->debug(
            "Send meeting mediafile check request: $url: " . json_encode($payload)
        );

        [$content, $authHeader] = $this->send($url, $payload, $headers);

        $prefix = "meeting_mediafile/$meetingMediafileId";
        if (($content["$prefix/id"] ?? null) !== $meetingMediafileId) {
            return [false, null, null, $authHeader];
        }

        $mediafileId = $content["$prefix/mediafile_id"] ?? null;
        if (!$mediafileId) {
            throw new ServerError("The autoupdate did not provide a mediafile_id");
        }

        $filename = $content["mediafile/$mediafileId/filename"] ?? null;
        if (!$filename) {
            throw new ServerError("The autoupdate did not provide a filename");
        }

        return [true, (int) $mediafileId, $filename, $authHeader];
    }

    private function url(int $userId): string
    {
        $host = $this->config->get("AUTOUPDATE_HOST");
        $port = $this->config->get("AUTOUPDATE_PORT");
        return "http://$host:$port/internal/autoupdate?user_id=$userId&single=1";
    }

    /**
     * Posts the payload to the autoupdate service and validates the answer.
     *
     * @return array{0: array, 1: ?string} [content as dict, authentication header]
     */
    private function send(string $url, array $payload, array $headers): array
    {
        $authHeader = null;
        $httpHeaders = array_merge(
            $this->toHttpHeaders($headers),
            ["Content-Type: application/json"]
        );

        $ch = curl_init($url);
        curl_setopt_array($ch, [
            CURLOPT_POST => true,
            CURLOPT_POSTFIELDS => json_encode($payload),
            CURLOPT_RETURNTRANSFER => true,
            CURLOPT_HTTPHEADER => $httpHeaders,
            CURLOPT_HEADERFUNCTION => function ($ch, $header) use (&$authHeader) {
                if (str_contains($header, ":")) {
                    [$name, $value] = explode(":", $header, 2);
                    if (strcasecmp(trim($name), Auth::AUTHENTICATION_HEADER) === 0) {
                        $authHeader = trim($value);
                    }
                }
                return strlen($header);
            },
            CURLOPT_CONNECTTIMEOUT => 10,
            CURLOPT_TIMEOUT => 30,
        ]);

        $body = curl_exec($ch);
        if ($body === false) {
            $error = curl_error($ch);
            curl_close($ch);
            $this->logger->error($error);
            throw new ServerError("The server didn't respond");
        }
        $status = curl_getinfo($ch, CURLINFO_RESPONSE_CODE);
        curl_close($ch);

        if ($status !== 200) {
            throw new ServerError(
                "The server responded with an unexpected code $status: $body"
            );
        }

        $content = json_decode($body);
        if (!is_object($content)) {
            if ($content === null && strtolower(trim((string) $body)) !== "null") {
                throw new ServerError("The Response does not contain valid JSON.");
            }
            throw new ServerError("The returned content is not a dict.");
        }

        return [get_object_vars($content), $authHeader];
    }

    /** Converts [name => value] to "Name: value" header lines. */
    private function toHttpHeaders(array $headers): array
    {
        $lines = [];
        foreach ($headers as $name => $value) {
            $lines[] = "$name: $value";
        }
        return $lines;
    }

    private function authenticate(): int
    {
        try {
            return Auth::authenticateOnlyRefreshId(Auth::getRefreshCookie());
        } catch (AuthenticateException | InvalidCredentialsException) {
            throw new ServerError("Could not parse auth cookie");
        }
    }
}