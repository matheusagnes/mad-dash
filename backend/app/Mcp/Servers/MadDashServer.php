<?php

namespace App\Mcp\Servers;

use App\Mcp\Prompts\BuildDashboardPrompt;
use App\Mcp\Resources\DashboardLayoutReference;
use App\Mcp\Resources\ErrorCodeReference;
use App\Mcp\Resources\WidgetSpecReference;
use App\Mcp\Tools;
use Laravel\Mcp\Server;
use Laravel\Mcp\Server\Prompt;
use Laravel\Mcp\Server\Tool;

/**
 * The MCP Gateway — what an external agent (Claude Code, an IDE, a script) can
 * do to one organization.
 *
 * Authentication is NOT here: the route in routes/ai.php wraps this server in
 * McpTokenAuth, which resolves the presented token to a user + organization and
 * pins TenantContext. By the time a tool runs, the tenant is already decided,
 * which is why no tool takes an organization argument.
 *
 * The tool list is also the SOURCE OF TRUTH for the token allowlist UI: the
 * catalog endpoint reflects over these classes for their name, role and
 * destructiveness, so adding a tool here is all it takes to make it
 * grantable.
 */
class MadDashServer extends Server
{
    protected string $name = 'mad-dash';

    protected string $version = '1.0.0';

    /**
     * Read by the client at handshake and shown to the model before any tool
     * call. It is the cheapest place to prevent the two failures that actually
     * happen: inventing a widget spec, and replacing a dashboard layout the
     * agent never read.
     */
    protected string $instructions = <<<'MARKDOWN'
    You are operating a mad-dash workspace: a BI tool with database connections,
    optional semantic models, widgets, and dashboards made of widgets.

    Start with `whoami` — it tells you the organization and your role, and the
    role decides what will work (viewer reads, editor builds and publishes,
    admin deletes).

    The reliable way to build something:

    1. `list_data_sources`, then `get_data_source_schema` to see tables and columns.
    2. `run_sql` to look at real rows before designing anything. Never guess at
       what the data contains.
    3. `preview_widget` with a candidate spec. This saves nothing and returns
       either the rendered block or the exact validation error. Iterate here —
       it is much cheaper than saving something broken.
    4. `create_widget` once the preview is clean.
    5. `create_dashboard`, then `update_dashboard` to place the widgets. Read
       the dashboard with `get_dashboard` first: `layout` REPLACES the whole
       document, so editing blind deletes cards. To simply add one widget, pass
       `addWidgetUlid` and let the server position it.
    6. `share_dashboard` to get a link a human can open. It publishes first if
       needed — that is usually the last thing you were asked for.

    Read the `mad-dash://reference/widget-spec` resource before writing your
    first spec. Do not invent visualization types or map keys; the catalog is
    finite and the resource lists it.

    Errors come back with a stable machine code and a `details` object naming
    the offending field. Read it and fix the call rather than retrying blindly.
    MARKDOWN;

    /**
     * Every tool an external agent may call. Destructive ones are present but
     * off the default allowlist — a token only reaches them if a human ticked
     * the box when minting it.
     *
     * @var array<int, class-string<Tool>>
     */
    protected array $tools = [
        // Orientation
        Tools\Whoami::class,
        Tools\Search::class,

        // Connections and raw data
        Tools\ListDataSources::class,
        Tools\GetDataSourceSchema::class,
        Tools\RunSql::class,
        Tools\TestDataSource::class,

        // Semantic models
        Tools\ListDatasets::class,
        Tools\GetDataset::class,
        Tools\CreateDataset::class,
        Tools\UpdateDataset::class,
        Tools\DeleteDataset::class,

        // Widgets
        Tools\ListWidgets::class,
        Tools\GetWidget::class,
        Tools\PreviewWidget::class,
        Tools\CreateWidget::class,
        Tools\UpdateWidget::class,
        Tools\RenderWidget::class,
        Tools\DeleteWidget::class,

        // Dashboards
        Tools\ListDashboards::class,
        Tools\GetDashboard::class,
        Tools\CreateDashboard::class,
        Tools\UpdateDashboard::class,
        Tools\PublishDashboard::class,
        Tools\ListDashboardVersions::class,
        Tools\RollbackDashboard::class,
        Tools\DeleteDashboard::class,

        // Sharing
        Tools\ShareDashboard::class,
        Tools\RevokePublicLink::class,
        Tools\CreateEmbedToken::class,
    ];

    /**
     * Reference documents. Without these the agent guesses at the spec shape
     * and burns calls on validation errors.
     *
     * @var array<int, class-string<Server\Resource>>
     */
    protected array $resources = [
        WidgetSpecReference::class,
        DashboardLayoutReference::class,
        ErrorCodeReference::class,
    ];

    /** @var array<int, class-string<Prompt>> */
    protected array $prompts = [
        BuildDashboardPrompt::class,
    ];

    /**
     * The tool classes, for the catalog endpoint that drives the allowlist UI.
     *
     * Read off the class rather than an instance: a Server needs a Transport to
     * construct, and the catalog is a static fact about this class that has
     * nothing to do with a live connection.
     *
     * @return array<int, class-string<Tool>>
     */
    public static function toolClasses(): array
    {
        /** @var array<int, class-string<Tool>> $tools */
        $tools = (new \ReflectionClass(static::class))->getDefaultProperties()['tools'] ?? [];

        return $tools;
    }
}
