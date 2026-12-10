<?php

return [
    "test_good" => function () {
        $payload = [
            "file" => base64_encode("testtesttest"),
            "id" => 4,
            "mimetype" => "text/plain",
        ];
        $resp = httpRequest("POST", UPLOAD_URL, $payload);
        assertStatus(200, $resp);
        assertEqual("", $resp["body"]);

        $getResponse = getMediafile(4);
        assertStatus(200, $getResponse);
        assertEqual("testtesttest", $getResponse["body"]);
        assertTrue(
            str_contains($getResponse["headers"]["content-type"] ?? "", "text/plain"),
            "Content-Type is not text/plain"
        );
    },

    "test_twice" => function () {
        $payload = [
            "file" => base64_encode("testtesttest"),
            "id" => 4,
            "mimetype" => "text/plain",
        ];
        $resp = httpRequest("POST", UPLOAD_URL, $payload);
        assertStatus(200, $resp);

        $resp = httpRequest("POST", UPLOAD_URL, $payload);
        assertStatus(500, $resp);
    },

    "test_not_base64_file" => function () {
        $payload = [
            "file" => "XXX",
            "id" => 4,
            "mimetype" => "text/plain",
        ];
        $resp = httpRequest("POST", UPLOAD_URL, $payload);
        assertStatus(400, $resp);
        assertJsonHasMessage($resp);
    },

    "test_broken_id" => function () {
        $payload = [
            "file" => base64_encode("testtesttest"),
            "id" => "XXX",
            "mimetype" => "text/plain",
        ];
        $resp = httpRequest("POST", UPLOAD_URL, $payload);
        assertStatus(400, $resp);
        assertJsonHasMessage($resp);
    },

    "test_missing_mimetype" => function () {
        $payload = [
            "file" => base64_encode("testtesttest"),
            "id" => 6,
        ];
        $resp = httpRequest("POST", UPLOAD_URL, $payload);
        assertStatus(400, $resp);
        assertJsonHasMessage($resp);
    },

    "test_missing_id" => function () {
        $payload = [
            "file" => base64_encode("testtesttest"),
            "mimetype" => "text/plain",
        ];
        $resp = httpRequest("POST", UPLOAD_URL, $payload);
        assertStatus(400, $resp);
        assertJsonHasMessage($resp);
    },
];