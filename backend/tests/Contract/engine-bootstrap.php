<?php

/*
 * PHPUnit bootstrap that records the engine's pure functions:
 *
 *   MD_ENGINE_DIR=<directory> vendor/bin/phpunit --bootstrap tests/Contract/engine-bootstrap.php
 */

use Tests\Support\EngineRecorder;

require __DIR__.'/../../vendor/autoload.php';

EngineRecorder::install(getenv('MD_ENGINE_DIR') ?: exit("Set MD_ENGINE_DIR.\n"));
