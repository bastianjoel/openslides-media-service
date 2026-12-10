<?php

/** Minimal logger writing to STDERR. Debug messages are only shown with OPENSLIDES_DEBUG=1. */
class Logger
{
    public const DEBUG = 0;
    public const INFO = 1;
    public const ERROR = 2;

    private const NAMES = [
        self::DEBUG => "DEBUG",
        self::INFO => "INFO",
        self::ERROR => "ERROR",
    ];

    private int $minLevel;
    /** @var resource */
    private $stderr;

    public function __construct()
    {
        $debug = getenv("OPENSLIDES_DEBUG");
        $debugEnabled = $debug !== false
            && !in_array(strtolower($debug), ["0", "false", "off", ""], true);
        $this->minLevel = $debugEnabled ? self::DEBUG : self::INFO;
        $this->stderr = defined("STDERR")
            ? STDERR
            : fopen("php://stderr", "w");
    }

    public function debug(string $message): void
    {
        $this->log(self::DEBUG, $message);
    }

    public function info(string $message): void
    {
        $this->log(self::INFO, $message);
    }

    public function error(string $message): void
    {
        $this->log(self::ERROR, $message);
    }

    public function critical(string $message): void
    {
        $this->log(self::ERROR, "CRITICAL: $message");
        exit(1);
    }

    private function log(int $level, string $message): void
    {
        if ($level < $this->minLevel) {
            return;
        }
        fwrite($this->stderr, "[" . self::NAMES[$level] . "] $message\n");
    }
}