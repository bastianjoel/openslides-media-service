<?php

/**
 * Tracks invalidated (logged out) sessions via the message bus,
 * mirroring the Python osauthlib SessionHandler.
 */
class SessionTracker
{
    public const LOGOUT_TOPIC = "logout";
    public const PRUNE_TIME = 660; // int(600 * 1.1)

    /** @var array<int, array{id: string, timestamp: int}> */
    private array $invalidSessions = [];

    private MessageBus $messageBus;

    public function __construct()
    {
        $host = getenv("MESSAGE_BUS_HOST") ?: "localhost";
        $port = (int) (getenv("MESSAGE_BUS_PORT") ?: 6379);
        $this->messageBus = new MessageBus($host, $port);
    }

    public function isSessionInvalid(string $sessionId): bool
    {
        $this->updateInvalidSessions();
        foreach ($this->invalidSessions as $session) {
            if ($session["id"] === $sessionId) {
                return true;
            }
        }
        return false;
    }

    private function updateInvalidSessions(): void
    {
        $count = count($this->invalidSessions);
        if ($count > 0) {
            $index = intdiv($count, 2);
            $median = $this->invalidSessions[$index];
            if ($median["timestamp"] / 1000 < time() - self::PRUNE_TIME) {
                $this->invalidSessions = array_slice($this->invalidSessions, $index + 1);
            }
        }

        $newLogouts = $this->messageBus->xread(self::LOGOUT_TOPIC, self::PRUNE_TIME);
        foreach ($newLogouts as $logout) {
            $timestamp = (int) explode("-", $logout[0])[0];
            $fields = $logout[1];
            $sessionId = null;
            for ($i = 0; $i + 1 < count($fields); $i += 2) {
                if ($fields[$i] === "sessionId") {
                    $sessionId = $fields[$i + 1];
                    break;
                }
            }
            if ($sessionId === null) {
                continue;
            }
            $exists = false;
            foreach ($this->invalidSessions as $session) {
                if ($session["id"] === $sessionId) {
                    $exists = true;
                    break;
                }
            }
            if (!$exists) {
                $this->invalidSessions[] = ["id" => $sessionId, "timestamp" => $timestamp];
            }
        }
    }
}