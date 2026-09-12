<?php

namespace App\Services;

use Illuminate\Support\Facades\Http;
use RuntimeException;

final class MadDashEmbed
{
    /** Call only after the application has authenticated and authorized this scope. */
    public function mint(string $customer, string $subject): array
    {
        $base = rtrim((string) config('mad-dash.api_url'), '/');
        $dashboard = (string) config('mad-dash.dashboard');
        $parameter = (string) config('mad-dash.parameter');
        $credential = (string) config('mad-dash.api_token');
        if (! filter_var($base, FILTER_VALIDATE_URL) || ! in_array(parse_url($base, PHP_URL_SCHEME), ['http', 'https'], true)
            || ! preg_match('/^[0-9a-z]{26}$/i', $dashboard) || ! preg_match('/^[A-Za-z_][A-Za-z0-9_]*$/', $parameter)
            || $credential === '' || $customer === '' || $subject === '') {
            throw new RuntimeException('Analytics is temporarily unavailable.');
        }

        $response = Http::acceptJson()->withToken($credential)
            ->connectTimeout(3)->timeout(10)->withoutRedirecting()
            ->post($base.'/api/v1/dashboards/'.$dashboard.'/embed-token', [
                'ttl' => 300, 'subject' => $subject,
                'params' => [$parameter => $customer], 'allow' => [], 'latest' => false,
            ]);
        $data = $response->json('data');
        if (! $response->successful() || ! is_array($data)
            || ! is_string($data['token'] ?? null) || $data['token'] === ''
            || ! is_int($data['expiresIn'] ?? null) || $data['expiresIn'] < 1 || $data['expiresIn'] > 300) {
            throw new RuntimeException('Analytics is temporarily unavailable.');
        }

        return ['token' => $data['token'], 'expiresIn' => $data['expiresIn']];
    }
}
