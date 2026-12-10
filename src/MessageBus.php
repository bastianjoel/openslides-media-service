<?php

/**
 * Reads logout events from a Redis stream, mirroring the Python
 * osauthlib MessageBus. The connection is established lazily.
 */
class MessageBus
{
    private ?RedisClient $redis = null;
    private array $lastIds = [];

    public function __construct(private string $host, private int $port) {}

    /**
     * Returns all new entries of the topic: [[id, [field, value, ...]], ...].
     */
    public function xread(string $topic, ?int $maxAge): array
    {
        $lastId = $this->lastIds[$topic] ?? "0-0";
        $lastTimestamp = (int) explode("-", $lastId)[0];
        if ($maxAge) {
            $minTimestamp = (int) round((time() - $maxAge) * 1000);
            if ($minTimestamp > $lastTimestamp) {
                $lastId = (string) $minTimestamp;
            }
        }

        $redis = $this->getRedis();
        $response = $redis->command("XREAD", "STREAMS", $topic, $lastId);
        if ($response) {
            $entries = $response[0][1];
            $this->lastIds[$topic] = $entries[count($entries) - 1][0];
            return $entries;
        }
        $this->lastIds[$topic] = $lastId;
        return [];
    }

    private function getRedis(): RedisClient
    {
        return $this->redis ??= new RedisClient($this->host, $this->port);
    }
}