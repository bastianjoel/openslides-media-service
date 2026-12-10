<?php

/** Request handlers and routing logic of the media server. */
class Server
{
    public function __construct(
        private Config $config,
        private Logger $logger,
        private Database $database,
        private Autoupdate $autoupdate,
    ) {}

    /**
     * Serves a mediafile, either by global file id or by meeting mediafile id.
     */
    public function serve(?int $fileId, ?int $meetingMediafileId): void
    {
        if (!Auth::checkLoginValid()) {
            header("Location: /", true, 302);
            exit;
        }

        $headers = $this->forwardedHeaders();

        if ($meetingMediafileId !== null) {
            [$ok, $fileId, $filename, $authHeader] =
                $this->autoupdate->checkMeetingMediafileId($meetingMediafileId, $headers);
        } else {
            [$ok, $filename, $authHeader] = $this->autoupdate->checkFileId(
                (int) $fileId,
                $headers
            );
        }

        if (!$ok) {
            throw new NotFoundError();
        }

        $this->logger->debug("Filename for \"$fileId\" is $filename");

        [$data, $mimetype] = $this->database->getFile((int) $fileId);
        $this->sendFile($data, $mimetype, $filename, $authHeader);
    }

    public function uploadMediafile(): void
    {
        $body = $this->requestBody();
        $dejson = $this->parseJson($body);

        $file = $dejson["file"] ?? null;
        $data = is_string($file) ? $this->base64Decode($file) : null;
        if ($data === null) {
            throw new BadRequestError("cannot decode base64 file");
        }

        $fileId = self::toInt($dejson["id"] ?? null);
        $mimetype = $dejson["mimetype"] ?? null;
        if ($fileId === null || !is_string($mimetype)) {
            throw new BadRequestError(
                "The post request.data is not in right format: $body"
            );
        }

        $this->logger->debug("to database $fileId $mimetype");
        $this->database->setMediafile($fileId, $data, $mimetype);
        $this->respondEmpty();
    }

    public function duplicateMediafile(): void
    {
        $body = $this->requestBody();
        $dejson = $this->parseJson($body);

        $sourceId = self::toInt($dejson["source_id"] ?? null);
        $targetId = self::toInt($dejson["target_id"] ?? null);
        if ($sourceId === null || $targetId === null) {
            throw new BadRequestError(
                "The post request.data is not in right format: $body"
            );
        }

        $this->logger->debug("source_id $sourceId and target_id $targetId");

        [$data, $mimetype] = $this->database->getFile($sourceId);
        $this->database->setMediafile($targetId, $data, $mimetype);
        $this->respondEmpty();
    }

    private function sendFile(
        string $data,
        string $mimetype,
        string $filename,
        ?string $authHeader
    ): void {
        http_response_code(200);
        header("Content-Type: $mimetype");

        // http headers can only be encoded using latin1
        $filenameLatin1 = @iconv("UTF-8", "ISO-8859-1//TRANSLIT", $filename);
        if ($filenameLatin1 === false) {
            $filenameLatin1 = "";
        }
        $filenameLatin1 = str_replace(["\r", "\n"], "", $filenameLatin1);
        header("Content-Disposition: attachment; filename=\"$filenameLatin1\"");

        $cacheDuration = (int) ($this->config->get("MEDIA_CLIENT_CACHE_DURATION") ?: 0);
        if ($cacheDuration > 0 && !Config::isDevMode()) {
            header("Cache-Control: private, max-age=$cacheDuration");
        }

        if ($authHeader) {
            header(Auth::AUTHENTICATION_HEADER . ": $authHeader");
        }

        $blockSize = (int) $this->config->get("MEDIA_BLOCK_SIZE");
        if ($blockSize <= 0) {
            $blockSize = 4096;
        }
        $length = strlen($data);
        for ($i = 0; $i < $length; $i += $blockSize) {
            echo substr($data, $i, $blockSize);
            flush();
        }
    }

    /**
     * Collects request headers to forward to the autoupdate service,
     * excluding all content headers (like the Python implementation).
     */
    private function forwardedHeaders(): array
    {
        $headers = [];
        foreach ($_SERVER as $key => $value) {
            if (!str_starts_with($key, "HTTP_") || !is_string($value)) {
                continue;
            }
            $name = strtolower(str_replace("_", "-", substr($key, 5)));
            if (str_contains($name, "content")) {
                continue;
            }
            $headers[$name] = $value;
        }
        return $headers;
    }

    private function requestBody(): string
    {
        $body = file_get_contents("php://input");
        return $body === false ? "" : $body;
    }

    private function parseJson(string $body): array
    {
        $decoded = json_decode($body, true);
        if (!is_array($decoded)) {
            throw new BadRequestError("request.data is not json");
        }
        return $decoded;
    }

    /**
     * Decodes base64 like Python's base64.b64decode: characters outside
     * the alphabet are ignored, but padding is required.
     */
    private function base64Decode(string $file): ?string
    {
        $clean = preg_replace('/[^A-Za-z0-9+\/=]/', "", $file);
        if (strlen($clean) % 4 !== 0) {
            return null;
        }
        $decoded = base64_decode($clean, true);
        return $decoded === false ? null : $decoded;
    }

    /** Converts int-likes (int, "5", 5.0) to int, otherwise returns null. */
    private static function toInt(mixed $value): ?int
    {
        if (is_int($value)) {
            return $value;
        }
        if (is_string($value) && preg_match('/^[+-]?\d+$/', $value)) {
            return (int) $value;
        }
        if (is_float($value) && $value == (int) $value) {
            return (int) $value;
        }
        return null;
    }

    private function respondEmpty(): void
    {
        http_response_code(200);
    }
}