<?php

namespace App\Exceptions;

use Exception;
use Illuminate\Http\JsonResponse;

// Domain exception carrying a stable error code + HTTP status. Services throw
// this; the exception handler renders the single {error:{code,message,details}}
// envelope. Controllers never build error responses by hand.
class ApiException extends Exception
{
    public function __construct(
        public readonly string $errorCode,
        string $message,
        public readonly int $status = 422,
        public readonly array $details = [],
    ) {
        parent::__construct($message);
    }

    public function render(): JsonResponse
    {
        return response()->json([
            'error' => array_filter([
                'code' => $this->errorCode,
                'message' => $this->getMessage(),
                'details' => $this->details ?: null,
            ]),
        ], $this->status);
    }
}
