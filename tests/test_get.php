<?php

return [
    "test_positiv" => function () {
        $response = getMediafile(2);
        assertStatus(200, $response);
        assertEqual("a2", $response["body"]);
        assertTrue(
            str_contains($response["headers"]["content-type"] ?? "", "text/plain"),
            "Content-Type is not text/plain"
        );
    },

    "test_not_found" => function () {
        $response = getMediafile(1);
        assertStatus(404, $response);
        assertJsonHasMessage($response);
    },

    "test_invalid_responses" => function () {
        foreach ([10, 11, 12, 13, 14] as $i) {
            $response = getMediafile($i);
            assertStatus(500, $response);
            assertJsonHasMessage($response);
        }
    },

    "test_not_ok_from_autoupdate" => function () {
        $response = getMediafile(20);
        assertStatus(404, $response);
        assertJsonHasMessage($response);
    },

    "test_redirect_if_not_logged_in" => function () {
        $response = getMediafile(2, false);
        assertEqual("a2", $response["body"]);
        assertTrue(
            str_contains($response["headers"]["content-type"] ?? "", "text/plain"),
            "Content-Type is not text/plain"
        );
    },
];