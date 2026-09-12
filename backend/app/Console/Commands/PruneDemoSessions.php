<?php

namespace App\Console\Commands;

use App\Services\Demo\DemoSessions;
use Illuminate\Console\Command;

class PruneDemoSessions extends Command
{
    protected $signature = 'mad-dash:prune-demos';

    protected $description = 'Remove expired temporary demo workspaces and their sample databases';

    public function handle(DemoSessions $sessions): int
    {
        $this->info('Removed '.$sessions->prune().' expired demo sessions.');

        return self::SUCCESS;
    }
}
