<?php

return [
    // Laravel's TrustProxies middleware reads this at request time. Leave unset
    // on direct listeners; only trust the proxy addresses of your deployment.
    'proxies' => env('MD_TRUSTED_PROXIES'),
];
