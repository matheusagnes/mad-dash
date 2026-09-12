<?php

return [
    // A dedicated demonstration deployment. Never enable on a customer installation.
    'enabled' => (bool) env('MD_DEMO_MODE', false),
    'minutes' => (int) env('MD_DEMO_MINUTES', 30),
    // Counts retained sessions, including expired ones awaiting cleanup.
    'max_sessions' => (int) env('MD_DEMO_MAX_SESSIONS', 50),
    'starts_per_minute' => (int) env('MD_DEMO_STARTS_PER_MINUTE', 3),
];
