<?php

/*
 * Framework CORS (fruitcake/HandleCors) — scoped to the STUDIO API only.
 *
 * The embed channel (api/embed/*) is deliberately excluded: EmbedCors owns
 * CORS there with a per-dashboard origin allowlist, and the framework's
 * wildcard would overwrite its precise `Access-Control-Allow-Origin` echo
 * with `*`.
 */
return [

    'paths' => ['api/v1/*', 'sanctum/csrf-cookie'],

    'allowed_methods' => ['*'],

    'allowed_origins' => ['*'],

    'allowed_origins_patterns' => [],

    'allowed_headers' => ['*'],

    'exposed_headers' => [],

    'max_age' => 0,

    'supports_credentials' => false,

];
