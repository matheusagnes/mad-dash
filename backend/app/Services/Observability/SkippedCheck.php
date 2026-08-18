<?php

namespace App\Services\Observability;

use RuntimeException;

/**
 * "This check does not apply here", as opposed to "this check failed".
 *
 * Thrown by a {@see ReadinessProbe} check that has nothing to verify on the
 * current configuration — a fresh install whose migration repository does not
 * exist yet, for instance. It reports as `skipped` and never makes the
 * instance unready, which keeps the probe honest: an operator reading
 * `/ready` can tell "not applicable" from "green" from "broken".
 */
class SkippedCheck extends RuntimeException {}
