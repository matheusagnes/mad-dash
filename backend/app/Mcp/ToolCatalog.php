<?php

namespace App\Mcp;

use App\Mcp\Servers\MadDashServer;
use App\Mcp\Tools\McpTool;

/**
 * What the MCP Gateway can do, described once and consumed three times: the
 * settings UI renders the allowlist checkboxes from it, a token's default
 * allowlist is derived from it, and the middleware enforces against it.
 *
 * It reflects over the server's own tool list, so registering a tool is the
 * only step — there is no second list to remember to update.
 */
class ToolCatalog
{
    /**
     * Every tool, with what a human needs to decide whether to grant it.
     *
     * @return list<array{name: string, description: string, minimumRole: string, destructive: bool}>
     */
    public static function all(): array
    {
        $tools = [];

        foreach (MadDashServer::toolClasses() as $class) {
            if (! is_subclass_of($class, McpTool::class)) {
                continue;
            }

            $tool = new $class;

            $tools[] = [
                'name' => $tool->name(),
                'description' => $tool->description(),
                'minimumRole' => $class::minimumRole(),
                'destructive' => $class::destructive(),
            ];
        }

        return $tools;
    }

    /**
     * The allowlist a token gets when nobody chose one: everything that cannot
     * destroy work. Granting a delete tool is a deliberate act, never a default.
     *
     * @return list<string>
     */
    public static function defaultAllowed(): array
    {
        return array_values(array_map(
            fn (array $tool) => $tool['name'],
            array_filter(self::all(), fn (array $tool) => ! $tool['destructive']),
        ));
    }

    /** @return list<string> */
    public static function names(): array
    {
        return array_values(array_map(fn (array $tool) => $tool['name'], self::all()));
    }
}
