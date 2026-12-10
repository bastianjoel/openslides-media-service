<?php

/**
 * Minimal Redis client supporting the RESP protocol. Only what the
 * message bus (XREAD) needs is implemented.
 */
class RedisClient
{
    /** @var resource */
    private $socket;

    public function __construct(string $host, int $port, float $timeout = 5.0)
    {
        $socket = @fsockopen($host, $port, $errno, $errstr, $timeout);
        if ($socket === false) {
            throw new ServerError("Cannot reach Redis at $host:$port: $errstr");
        }
        $this->socket = $socket;
        stream_set_timeout($this->socket, 30);
    }

    public function __destruct()
    {
        if (is_resource($this->socket)) {
            fclose($this->socket);
        }
    }

    public function command(string ...$args): mixed
    {
        $request = "*" . count($args) . "\r\n";
        foreach ($args as $arg) {
            $request .= "$" . strlen($arg) . "\r\n$arg\r\n";
        }
        if (fwrite($this->socket, $request) === false) {
            throw new ServerError("Cannot write to Redis socket");
        }
        return $this->readReply();
    }

    private function readReply(): mixed
    {
        $line = $this->readLine();
        if ($line === "") {
            throw new ServerError("Unexpected reply from Redis");
        }
        $type = $line[0];
        $rest = substr($line, 1);
        switch ($type) {
            case "+":
                return $rest;
            case "-":
                throw new ServerError("Redis error: $rest");
            case ":":
                return (int) $rest;
            case "$":
                $length = (int) $rest;
                if ($length < 0) {
                    return null;
                }
                $data = $this->readBytes($length + 2);
                return substr($data, 0, $length);
            case "*":
                $count = (int) $rest;
                if ($count < 0) {
                    return null;
                }
                $array = [];
                for ($i = 0; $i < $count; $i++) {
                    $array[] = $this->readReply();
                }
                return $array;
            default:
                throw new ServerError("Unexpected reply type from Redis: $line");
        }
    }

    private function readLine(): string
    {
        $line = "";
        while (true) {
            $char = fread($this->socket, 1);
            if ($char === "" || $char === false) {
                throw new ServerError("Redis connection closed unexpectedly");
            }
            if ($char === "\n") {
                return rtrim($line, "\r");
            }
            $line .= $char;
        }
    }

    private function readBytes(int $length): string
    {
        $data = "";
        while (strlen($data) < $length) {
            $chunk = fread($this->socket, $length - strlen($data));
            if ($chunk === "" || $chunk === false) {
                throw new ServerError("Redis connection closed unexpectedly");
            }
            $data .= $chunk;
        }
        return $data;
    }
}