<?php

/**
 * Minimal JWT (HS256 only) decoder, mirroring the behavior of the Python
 * service, which uses PyJWT with algorithms=["HS256"].
 */
class Jwt
{
    public static function decode(string $jwt, string $secret): array
    {
        $parts = explode(".", $jwt);
        if (count($parts) !== 3) {
            throw new InvalidCredentialsException("The jwt is invalid");
        }
        [$headerB64, $payloadB64, $signatureB64] = $parts;

        $header = json_decode(self::base64UrlDecode($headerB64), true);
        if (!is_array($header) || ($header["alg"] ?? null) !== "HS256") {
            throw new InvalidCredentialsException("Unsupported algorithm detected");
        }

        $expected = hash_hmac("sha256", "$headerB64.$payloadB64", $secret, true);
        if (!hash_equals($expected, self::base64UrlDecode($signatureB64))) {
            throw new InvalidCredentialsException("The signature of the jwt is invalid");
        }

        $payload = json_decode(self::base64UrlDecode($payloadB64), true);
        if (!is_array($payload)) {
            throw new InvalidCredentialsException("The jwt is invalid");
        }
        if (isset($payload["exp"]) && $payload["exp"] <= time()) {
            throw new InvalidCredentialsException("The jwt is expired");
        }
        return $payload;
    }

    private static function base64UrlDecode(string $data): string
    {
        $decoded = base64_decode(strtr($data, "-_", "+/"), true);
        if ($decoded === false) {
            throw new InvalidCredentialsException("The jwt is invalid");
        }
        return $decoded;
    }
}