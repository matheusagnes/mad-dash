<?php

namespace App\Support;

use DateTimeImmutable;
use DateTimeZone;
use Throwable;

/**
 * IANA timezone helpers shared by the org settings validation and the
 * semantic-layer date bucketing.
 *
 * The product stores ONE timezone per organization (`organizations.timezone`,
 * nullable) as an IANA identifier. The stored value is validated against
 * `DateTimeZone::listIdentifiers()` — the same list the frontend select is
 * built from — so a dialect never receives an arbitrary string.
 *
 * ASSUMPTION ENCODED HERE: datetimes in a client database are stored in UTC.
 * Bucketing converts UTC → org timezone before truncating. An organization
 * whose data source stores LOCAL time must leave `timezone` unset (null), in
 * which case no conversion happens at all and buckets are computed on the
 * stored values verbatim — the pre-existing behaviour.
 */
final class Timezone
{
    /**
     * IANA → Windows timezone names, for SQL Server's `AT TIME ZONE`, which
     * only accepts the names in `sys.time_zone_info` (Windows-style, on Linux
     * builds too). Covers the zones a BI install realistically selects; an
     * unmapped zone falls back to NO conversion with a logged notice rather
     * than an error, because a broken tz name makes SQL Server raise and would
     * take down every dated widget at once.
     *
     * @var array<string, string>
     */
    private const WINDOWS = [
        'UTC' => 'UTC',
        'Etc/UTC' => 'UTC',
        'Etc/GMT' => 'UTC',

        // Americas
        'America/Sao_Paulo' => 'E. South America Standard Time',
        'America/Bahia' => 'Bahia Standard Time',
        'America/Fortaleza' => 'E. South America Standard Time',
        'America/Recife' => 'E. South America Standard Time',
        'America/Belem' => 'SA Eastern Standard Time',
        'America/Manaus' => 'SA Western Standard Time',
        'America/Cuiaba' => 'Central Brazilian Standard Time',
        'America/Campo_Grande' => 'Central Brazilian Standard Time',
        'America/Porto_Velho' => 'SA Western Standard Time',
        'America/Rio_Branco' => 'SA Pacific Standard Time',
        'America/Noronha' => 'UTC-02',
        'America/Argentina/Buenos_Aires' => 'Argentina Standard Time',
        'America/Montevideo' => 'Montevideo Standard Time',
        'America/Santiago' => 'Pacific SA Standard Time',
        'America/Asuncion' => 'Paraguay Standard Time',
        'America/La_Paz' => 'SA Western Standard Time',
        'America/Lima' => 'SA Pacific Standard Time',
        'America/Bogota' => 'SA Pacific Standard Time',
        'America/Caracas' => 'Venezuela Standard Time',
        'America/Guayaquil' => 'SA Pacific Standard Time',
        'America/Panama' => 'SA Pacific Standard Time',
        'America/Mexico_City' => 'Central Standard Time (Mexico)',
        'America/Monterrey' => 'Central Standard Time (Mexico)',
        'America/Tijuana' => 'Pacific Standard Time (Mexico)',
        'America/New_York' => 'Eastern Standard Time',
        'America/Toronto' => 'Eastern Standard Time',
        'America/Detroit' => 'Eastern Standard Time',
        'America/Chicago' => 'Central Standard Time',
        'America/Winnipeg' => 'Central Standard Time',
        'America/Denver' => 'Mountain Standard Time',
        'America/Edmonton' => 'Mountain Standard Time',
        'America/Phoenix' => 'US Mountain Standard Time',
        'America/Los_Angeles' => 'Pacific Standard Time',
        'America/Vancouver' => 'Pacific Standard Time',
        'America/Anchorage' => 'Alaskan Standard Time',
        'America/Halifax' => 'Atlantic Standard Time',
        'America/St_Johns' => 'Newfoundland Standard Time',
        'America/Havana' => 'Cuba Standard Time',
        'America/Santo_Domingo' => 'SA Western Standard Time',
        'America/Puerto_Rico' => 'SA Western Standard Time',
        'America/Guatemala' => 'Central America Standard Time',
        'America/Costa_Rica' => 'Central America Standard Time',
        'Pacific/Honolulu' => 'Hawaiian Standard Time',

        // Europe
        'Europe/London' => 'GMT Standard Time',
        'Europe/Dublin' => 'GMT Standard Time',
        'Europe/Lisbon' => 'GMT Standard Time',
        'Europe/Madrid' => 'Romance Standard Time',
        'Europe/Paris' => 'Romance Standard Time',
        'Europe/Brussels' => 'Romance Standard Time',
        'Europe/Amsterdam' => 'W. Europe Standard Time',
        'Europe/Berlin' => 'W. Europe Standard Time',
        'Europe/Zurich' => 'W. Europe Standard Time',
        'Europe/Vienna' => 'W. Europe Standard Time',
        'Europe/Rome' => 'W. Europe Standard Time',
        'Europe/Stockholm' => 'W. Europe Standard Time',
        'Europe/Oslo' => 'W. Europe Standard Time',
        'Europe/Copenhagen' => 'Romance Standard Time',
        'Europe/Prague' => 'Central Europe Standard Time',
        'Europe/Budapest' => 'Central Europe Standard Time',
        'Europe/Warsaw' => 'Central European Standard Time',
        'Europe/Bucharest' => 'GTB Standard Time',
        'Europe/Athens' => 'GTB Standard Time',
        'Europe/Helsinki' => 'FLE Standard Time',
        'Europe/Kyiv' => 'FLE Standard Time',
        'Europe/Kiev' => 'FLE Standard Time',
        'Europe/Istanbul' => 'Turkey Standard Time',
        'Europe/Moscow' => 'Russian Standard Time',

        // Africa / Middle East
        'Africa/Casablanca' => 'Morocco Standard Time',
        'Africa/Lagos' => 'W. Central Africa Standard Time',
        'Africa/Cairo' => 'Egypt Standard Time',
        'Africa/Johannesburg' => 'South Africa Standard Time',
        'Africa/Nairobi' => 'E. Africa Standard Time',
        'Africa/Luanda' => 'W. Central Africa Standard Time',
        'Africa/Maputo' => 'South Africa Standard Time',
        'Asia/Jerusalem' => 'Israel Standard Time',
        'Asia/Riyadh' => 'Arab Standard Time',
        'Asia/Dubai' => 'Arabian Standard Time',
        'Asia/Tehran' => 'Iran Standard Time',

        // Asia / Oceania
        'Asia/Karachi' => 'Pakistan Standard Time',
        'Asia/Kolkata' => 'India Standard Time',
        'Asia/Calcutta' => 'India Standard Time',
        'Asia/Dhaka' => 'Bangladesh Standard Time',
        'Asia/Bangkok' => 'SE Asia Standard Time',
        'Asia/Jakarta' => 'SE Asia Standard Time',
        'Asia/Ho_Chi_Minh' => 'SE Asia Standard Time',
        'Asia/Singapore' => 'Singapore Standard Time',
        'Asia/Kuala_Lumpur' => 'Singapore Standard Time',
        'Asia/Manila' => 'Singapore Standard Time',
        'Asia/Hong_Kong' => 'China Standard Time',
        'Asia/Shanghai' => 'China Standard Time',
        'Asia/Taipei' => 'Taipei Standard Time',
        'Asia/Seoul' => 'Korea Standard Time',
        'Asia/Tokyo' => 'Tokyo Standard Time',
        'Australia/Perth' => 'W. Australia Standard Time',
        'Australia/Adelaide' => 'Cen. Australia Standard Time',
        'Australia/Brisbane' => 'E. Australia Standard Time',
        'Australia/Sydney' => 'AUS Eastern Standard Time',
        'Australia/Melbourne' => 'AUS Eastern Standard Time',
        'Pacific/Auckland' => 'New Zealand Standard Time',
    ];

    /**
     * Zones offered first in the settings select. Ordering only — the select
     * still lists every identifier below these.
     *
     * @var list<string>
     */
    public const COMMON = [
        'America/Sao_Paulo',
        'America/Manaus',
        'America/Fortaleza',
        'America/Cuiaba',
        'America/Belem',
        'America/Bahia',
        'America/Recife',
        'America/Rio_Branco',
        'UTC',
        'America/New_York',
        'America/Chicago',
        'America/Denver',
        'America/Los_Angeles',
        'America/Mexico_City',
        'America/Bogota',
        'America/Lima',
        'America/Santiago',
        'America/Argentina/Buenos_Aires',
        'Europe/London',
        'Europe/Lisbon',
        'Europe/Madrid',
        'Europe/Paris',
        'Europe/Berlin',
        'Asia/Tokyo',
        'Asia/Shanghai',
        'Asia/Kolkata',
        'Australia/Sydney',
    ];

    /** Every IANA identifier, common zones first (settings select order). @return list<string> */
    public static function identifiers(): array
    {
        $all = DateTimeZone::listIdentifiers();
        $common = array_values(array_filter(self::COMMON, fn (string $tz) => in_array($tz, $all, true)));

        return [...$common, ...array_values(array_diff($all, $common))];
    }

    public static function isValid(mixed $timezone): bool
    {
        return is_string($timezone) && in_array($timezone, DateTimeZone::listIdentifiers(), true);
    }

    /** Windows/`sys.time_zone_info` name for SQL Server, or null when unmapped. */
    public static function toWindows(string $timezone): ?string
    {
        return self::WINDOWS[$timezone] ?? null;
    }

    /**
     * Current UTC offset as `+HH:MM` — the mysql CONVERT_TZ fallback used when
     * the server has no timezone tables loaded. It is the offset in effect
     * NOW, so it does not follow DST transitions inside the queried range;
     * that inaccuracy is strictly better than the NULL column CONVERT_TZ
     * returns for a named zone on a server without `mysql.time_zone_name`.
     */
    public static function offset(string $timezone): string
    {
        try {
            $seconds = (new DateTimeZone($timezone))->getOffset(new DateTimeImmutable('now', new DateTimeZone('UTC')));
        } catch (Throwable) {
            return '+00:00';
        }

        $sign = $seconds < 0 ? '-' : '+';
        $seconds = abs($seconds);

        return sprintf('%s%02d:%02d', $sign, intdiv($seconds, 3600), intdiv($seconds % 3600, 60));
    }
}
