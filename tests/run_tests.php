<?php

/**
 * Test runner: executes all tests in tests/test_*.php.
 * Each test is preceded by a database reset (like the autouse pytest fixture).
 *
 * Usage: php tests/run_tests.php
 */

require_once __DIR__ . "/base.php";

$testFiles = glob(__DIR__ . "/test_*.php");
sort($testFiles);

$tests = [];
foreach ($testFiles as $file) {
    /** @var array<string, callable> $fileTests */
    $fileTests = require $file;
    foreach ($fileTests as $name => $fn) {
        $tests[basename($file, ".php") . "::$name"] = $fn;
    }
}

$failures = 0;
foreach ($tests as $name => $fn) {
    resetDb();
    try {
        $fn();
        echo "PASS  $name\n";
    } catch (AssertionFailed $e) {
        $failures++;
        echo "FAIL  $name: {$e->getMessage()}\n";
    } catch (Throwable $e) {
        $failures++;
        echo "ERROR $name: " . get_class($e) . ": {$e->getMessage()}\n"
            . "  at {$e->getFile()}:{$e->getLine()}\n";
    }
}

$total = count($tests);
echo "\n$total tests, " . ($total - $failures) . " passed, $failures failed\n";
exit($failures > 0 ? 1 : 0);