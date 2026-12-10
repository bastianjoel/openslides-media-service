<?php

/**
 * Authentication via the refreshId cookie, mirroring the parts of the
 * Python osauthlib used by this service (AuthHandler.authenticate_only_refresh_id).
 */
class Auth
{
    public const AUTHENTICATION_HEADER = "authentication";
    public const COOKIE_NAME = "refreshId";
    public const ANONYMOUS_USER = 0;

    private const DEV_COOKIE_SECRET = "auth-dev-cookie-key";

    private static ?SessionTracker $sessionHandler = null;

    /**
     * Returns the raw refreshId cookie value (percent-decoded), or "".
     * The cookie is parsed manually to preserve values with spaces
     * (the cookie has the format "bearer <jwt>").
     */
    public static function getRefreshCookie(): string
    {
        $raw = $_SERVER["HTTP_COOKIE"] ?? "";
        foreach (explode(";", $raw) as $part) {
            $part = trim($part);
            if (str_starts_with($part, self::COOKIE_NAME . "=")) {
                return urldecode(substr($part, strlen(self::COOKIE_NAME) + 1));
            }
        }
        return "";
    }

    /** Returns whether the user is logged in or not. */
    public static function checkLoginValid(): bool
    {
        try {
            self::authenticateOnlyRefreshId(self::getRefreshCookie());
        } catch (AuthenticateException | InvalidCredentialsException) {
            return false;
        }
        return true;
    }

    /**
     * Checks and reads a user_id from a given refresh_id. Returns an int
     * or throws an exception.
     */
    public static function authenticateOnlyRefreshId(string $refreshId): int
    {
        if ($refreshId === "") {
            return self::ANONYMOUS_USER;
        }
        if (!str_starts_with($refreshId, "bearer ")) {
            throw new AuthenticateException("Wrong format of cookie: $refreshId");
        }
        $payload = Jwt::decode(substr($refreshId, 7), self::cookieSecret());

        $sessionId = $payload["sessionId"] ?? null;
        if (is_string($sessionId) && self::getSessionHandler()->isSessionInvalid($sessionId)) {
            throw new AuthenticateException("The session is invalid");
        }

        $userId = $payload["userId"] ?? null;
        if (!is_int($userId)) {
            throw new AuthenticateException("user_id is not an int");
        }
        return $userId;
    }

    private static function cookieSecret(): string
    {
        if (Config::isDevMode()) {
            return self::DEV_COOKIE_SECRET;
        }
        $path = getenv("AUTH_COOKIE_KEY_FILE") ?: "/run/secrets/auth_cookie_key";
        $secret = @file_get_contents($path);
        if ($secret === false || $secret === "") {
            throw new ServerError("Could not read the auth cookie secret from $path");
        }
        return $secret;
    }

    private static function getSessionHandler(): SessionTracker
    {
        return self::$sessionHandler ??= new SessionTracker();
    }
}