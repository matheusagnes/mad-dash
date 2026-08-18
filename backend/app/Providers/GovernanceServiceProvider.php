<?php

namespace App\Providers;

use App\Models\Collection as CollectionModel;
use App\Models\Dashboard;
use App\Models\DashboardVersion;
use App\Models\Dataset;
use App\Models\Favorite;
use App\Models\PinnedItem;
use App\Models\VerificationEvent;
use App\Models\Widget;
use App\Services\Governance\GovernanceSubjects;
use App\Services\Governance\VerificationService;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Support\ServiceProvider;

/**
 * Wires the two halves of governance that must NOT live in a controller:
 *
 * 1. VERIFICATION EXPIRY. A verified badge has to stop asserting anything the
 *    moment the content moves, and "the content moved" happens far away from
 *    anyone who thought about verification — inside the publish flow, inside
 *    the model builder's save. Hooking the model events instead of those
 *    services means the guarantee cannot be bypassed by a new write path
 *    (rollback, an import, a console command) and that no domain service has
 *    to know this feature exists.
 *
 *      - a new `dashboard_versions` row  → the published dashboard changed;
 *      - a dataset whose `definition_hash` moved → the model's definition was
 *        edited. The hash (not the raw column) is the trigger on purpose: a
 *        rename or a key-order-only edit does not invalidate a review.
 *
 * 2. GARBAGE COLLECTION. Stars, pins and audit rows carry raw subject ids
 *    rather than foreign keys (one table, four domains), so a FORCE delete —
 *    what the trash sweep and an admin's "delete permanently" do — has to take
 *    them with it. A soft delete deliberately keeps them: restoring an object
 *    from the Lixeira should restore it with its stars and its pin intact.
 */
class GovernanceServiceProvider extends ServiceProvider
{
    /** Subject models whose force-delete must sweep governance rows. */
    private const SUBJECTS = [
        Dashboard::class => GovernanceSubjects::DASHBOARD,
        Widget::class => GovernanceSubjects::WIDGET,
        Dataset::class => GovernanceSubjects::DATASET,
        CollectionModel::class => GovernanceSubjects::COLLECTION,
    ];

    public function boot(): void
    {
        DashboardVersion::created(function (DashboardVersion $version): void {
            $dashboard = $version->dashboard;

            if ($dashboard !== null) {
                $this->verification()->expire(
                    GovernanceSubjects::DASHBOARD,
                    $dashboard,
                    VerificationEvent::REASON_PUBLISHED,
                );
            }
        });

        Dataset::updated(function (Dataset $dataset): void {
            // `definition_hash` is the canonical-JSON hash Dataset maintains,
            // so this fires on a real definition change and not on a rename.
            if ($dataset->wasChanged('definition_hash')) {
                $this->verification()->expire(
                    GovernanceSubjects::DATASET,
                    $dataset,
                    VerificationEvent::REASON_MODEL_CHANGED,
                );
            }
        });

        foreach (self::SUBJECTS as $model => $type) {
            $model::forceDeleted(fn (Model $row) => $this->purge($type, $row));
        }
    }

    private function verification(): VerificationService
    {
        return $this->app->make(VerificationService::class);
    }

    /** Drops every governance row pointing at a permanently deleted subject. */
    private function purge(string $type, Model $row): void
    {
        $id = (int) $row->getKey();

        foreach ([Favorite::class, PinnedItem::class, VerificationEvent::class] as $table) {
            $table::query()
                ->withoutGlobalScopes()
                ->where('subject_type', $type)
                ->where('subject_id', $id)
                ->delete();
        }
    }
}
