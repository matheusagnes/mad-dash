<?php

namespace App\Services\Observability;

use Illuminate\Support\Facades\Http;

/**
 * The wire half of {@see Tracer}: builds the OTLP/HTTP **JSON** trace request
 * and posts it.
 *
 * Encoding notes that are easy to get wrong and cost an afternoon:
 *  - ids travel as lowercase hex STRINGS (not base64) in the JSON encoding;
 *  - timestamps are uint64 nanoseconds, serialized as strings because JSON
 *    numbers cannot hold them exactly;
 *  - attribute values are tagged unions (`stringValue` / `intValue` /
 *    `doubleValue` / `boolValue`), and `intValue` is also a string.
 *
 * The endpoint may be given either as a base URL (`http://collector:4318`) or
 * as the full signal path; `/v1/traces` is appended only when it is missing,
 * matching the `OTEL_EXPORTER_OTLP_ENDPOINT` convention.
 */
class OtlpExporter
{
    /** @param list<TraceSpan> $spans */
    public function export(array $spans): void
    {
        $endpoint = $this->endpoint();

        if ($endpoint === null || $spans === []) {
            return;
        }

        Http::withHeaders($this->headers())
            ->timeout((int) config('mad-dash.observability.tracing.timeout', 5))
            ->connectTimeout((int) config('mad-dash.observability.tracing.timeout', 5))
            ->post($endpoint, $this->payload($spans));
    }

    /**
     * @param  list<TraceSpan>  $spans
     * @return array<string, mixed>
     */
    public function payload(array $spans): array
    {
        return [
            'resourceSpans' => [[
                'resource' => [
                    'attributes' => $this->attributes([
                        'service.name' => (string) config('mad-dash.observability.service_name', 'mad-dash'),
                        'service.version' => (string) config('app.version', 'dev'),
                        'deployment.environment' => (string) config('app.env', 'production'),
                    ]),
                ],
                'scopeSpans' => [[
                    'scope' => ['name' => 'mad-dash'],
                    'spans' => array_map($this->span(...), $spans),
                ]],
            ]],
        ];
    }

    /** @return array<string, mixed> */
    private function span(TraceSpan $span): array
    {
        $encoded = [
            'traceId' => $span->traceId,
            'spanId' => $span->spanId,
            'name' => $span->name,
            'kind' => $span->kind,
            'startTimeUnixNano' => (string) $span->startUnixNano,
            'endTimeUnixNano' => (string) ($span->endUnixNano ?: $span->startUnixNano),
            'attributes' => $this->attributes($span->attributes),
        ];

        if ($span->parentSpanId !== null) {
            $encoded['parentSpanId'] = $span->parentSpanId;
        }

        if ($span->status !== TraceSpan::STATUS_UNSET) {
            $encoded['status'] = ['code' => $span->status];
        }

        return $encoded;
    }

    /**
     * @param  array<string, scalar>  $attributes
     * @return list<array<string, mixed>>
     */
    private function attributes(array $attributes): array
    {
        $out = [];

        foreach ($attributes as $key => $value) {
            $out[] = ['key' => $key, 'value' => match (true) {
                is_bool($value) => ['boolValue' => $value],
                is_int($value) => ['intValue' => (string) $value],
                is_float($value) => ['doubleValue' => $value],
                default => ['stringValue' => (string) $value],
            }];
        }

        return $out;
    }

    private function endpoint(): ?string
    {
        $base = rtrim((string) config('mad-dash.observability.tracing.endpoint', ''), '/');

        if ($base === '') {
            return null;
        }

        return str_ends_with($base, '/v1/traces') ? $base : $base.'/v1/traces';
    }

    /** @return array<string, string> */
    private function headers(): array
    {
        $headers = ['Content-Type' => 'application/json'];
        $raw = (string) config('mad-dash.observability.tracing.headers', '');

        foreach (array_filter(array_map(trim(...), explode(',', $raw))) as $pair) {
            $equals = strpos($pair, '=');

            if ($equals !== false) {
                $headers[trim(substr($pair, 0, $equals))] = trim(substr($pair, $equals + 1));
            }
        }

        return $headers;
    }
}
