<?php

/** Base class for all HTTP errors: they are answered as JSON with their status code. */
class HttpError extends RuntimeException
{
    public string $errorMessage;
    public int $statusCode;

    public function __construct(string $message, int $statusCode)
    {
        parent::__construct($message);
        $this->errorMessage = $message;
        $this->statusCode = $statusCode;
    }
}

class ServerError extends HttpError
{
    public function __construct(string $message)
    {
        parent::__construct($message, 500);
    }
}

class NotFoundError extends HttpError
{
    public function __construct(string $message = "Not Found.")
    {
        parent::__construct($message, 404);
    }
}

class BadRequestError extends HttpError
{
    public function __construct(string $message)
    {
        parent::__construct($message, 400);
    }
}

/** Thrown when authentication fails for a recoverable reason. */
class AuthenticateException extends RuntimeException {}

/** Thrown when credentials (e.g. a JWT) are malformed, expired or invalid. */
class InvalidCredentialsException extends RuntimeException {}