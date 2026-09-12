<?php

namespace Tests\Feature;

require_once __DIR__.'/../../../examples/laravel-embed/app/Services/MadDashEmbed.php';
require_once __DIR__.'/../../../examples/laravel-embed/app/Http/Controllers/MadDashEmbedSessionController.php';
require_once __DIR__.'/../../../examples/laravel-embed/tests/Feature/MadDashEmbedTest.php';

/** Run the exact downloadable integration's tests with the repository's Laravel runtime. */
class LaravelEmbedExampleTest extends MadDashEmbedTest {}
