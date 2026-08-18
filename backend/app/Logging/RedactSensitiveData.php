<?php

namespace App\Logging;

use Illuminate\Log\Logger;

/**
 * Log channel "tap" that installs {@see RedactingProcessor}.
 *
 * Referenced from `config/logging.php` as
 * `'tap' => [\App\Logging\RedactSensitiveData::class]` on every shipped
 * channel. Laravel's `stack` driver collects the PROCESSORS of the channels
 * it stacks (not just their handlers), so tapping the leaf channels covers
 * the default `stack` configuration too.
 *
 * Registering it once per channel rather than once globally is deliberate: a
 * self-hoster who adds their own channel opts in explicitly, and a channel
 * that must stay verbatim (a debug sink on a laptop) can simply omit the tap.
 */
class RedactSensitiveData
{
    public function __invoke(Logger $logger): void
    {
        $logger->getLogger()->pushProcessor(new RedactingProcessor);
    }
}
