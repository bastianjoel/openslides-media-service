<?php

function checkResponse(array $response, int $statusCode): void
{
    assertStatus($statusCode, $response);
    assertJsonHasMessage($response);
}

function checkSavedContent(int $id, string $content, string $mimetype): void
{
    $getResponse = getMediafile($id);
    assertStatus(200, $getResponse);
    assertEqual($content, $getResponse["body"]);
    assertTrue(
        str_contains($getResponse["headers"]["content-type"] ?? "", $mimetype),
        "Content-Type does not contain $mimetype"
    );
}

return [
    "test_good" => function () {
        $payload = ["source_id" => 2, "target_id" => 5];
        $response = httpRequest("POST", DUPLICATE_URL, $payload);
        assertStatus(200, $response);
        assertEqual("", $response["body"]);
        checkSavedContent(5, "a2", "text/plain");
    },

    "test_broken_source" => function () {
        $payload = ["source_id" => 4, "target_id" => 5];
        $response = httpRequest("POST", DUPLICATE_URL, $payload);
        checkResponse($response, 404);
    },

    "test_broken_target" => function () {
        $payload = ["source_id" => 2, "target_id" => 3];
        $response = httpRequest("POST", DUPLICATE_URL, $payload);
        checkResponse($response, 500);
    },

    "test_empty" => function () {
        $payload = [];
        $response = httpRequest("POST", DUPLICATE_URL, $payload);
        checkResponse($response, 400);
    },
];