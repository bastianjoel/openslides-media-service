<?php

/** Simple LRU cache based on the insertion order of PHP arrays. */
class LRUCache
{
    private array $cache = [];

    public function __construct(private int $capacity = 20) {}

    public function has(int|string $id): bool
    {
        return array_key_exists($id, $this->cache);
    }

    public function get(int|string $id): mixed
    {
        if (!array_key_exists($id, $this->cache)) {
            return null;
        }
        $value = $this->cache[$id];
        unset($this->cache[$id]);
        $this->cache[$id] = $value;
        return $value;
    }

    public function set(int|string $id, mixed $value): void
    {
        if (array_key_exists($id, $this->cache)) {
            unset($this->cache[$id]);
        }
        $this->cache[$id] = $value;
        if (count($this->cache) > $this->capacity) {
            array_shift($this->cache);
        }
    }
}