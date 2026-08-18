{{--
    Scheduled dashboard digest.

    Plain HTML with inline styles (no Markdown mail components, no external
    CSS, no images): the point of this email is to survive Outlook, Gmail's
    <style> stripping and remote-content blocking untouched. v1 sends TABLES
    only — charts would have to be rasterized server-side, which is a
    headless-browser dependency the self-hosted install should not need.
--}}
<!doctype html>
<html lang="en">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width,initial-scale=1">
    <title>{{ $dashboardName }}</title>
</head>
<body style="margin:0;padding:0;background:#f3f4f6;">
<table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%" style="background:#f3f4f6;">
    <tr>
        <td align="center" style="padding:24px 12px;">
            <table role="presentation" cellpadding="0" cellspacing="0" border="0" width="640"
                   style="width:640px;max-width:100%;background:#ffffff;border-radius:10px;border:1px solid #e5e7eb;">
                <tr>
                    <td style="padding:24px 24px 8px;">
                        <p style="margin:0 0 4px;font:600 11px/1 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;letter-spacing:.08em;text-transform:uppercase;color:#6b7280;">
                            mad-dash
                        </p>
                        <h1 style="margin:0;font:700 20px/1.3 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#111827;">
                            {{ $dashboardName }}
                        </h1>
                        <p style="margin:6px 0 0;font:400 13px/1.5 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#6b7280;">
                            Table summary of the published version — generated {{ $generatedAt }}.
                        </p>
                    </td>
                </tr>

                @if (! empty($insights))
                    {{--
                        The insight report. Findings are printed WITH their
                        numbers next to the narrative on purpose: every claim
                        the model makes must be checkable against the figures
                        in the same email, and the report must still be worth
                        reading when there is no narrative at all.
                    --}}
                    <tr>
                        <td style="padding:16px 24px 0;">
                            <table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%"
                                   style="border-radius:8px;border:1px solid #e5e7eb;background:#f9fafb;">
                                <tr>
                                    <td style="padding:16px 18px;">
                                        <p style="margin:0 0 8px;font:700 14px/1.4 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#111827;">
                                            {{ $insights['summary'] }}
                                        </p>

                                        @if (! empty($insights['narrative']))
                                            <p style="margin:0 0 12px;white-space:pre-line;font:400 13px/1.6 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#374151;">{{ $insights['narrative'] }}</p>
                                        @endif

                                        @if (! empty($insights['lines']))
                                            <ul style="margin:0;padding:0 0 0 18px;font:400 12px/1.7 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#374151;">
                                                @foreach ($insights['lines'] as $line)
                                                    <li>{{ $line }}</li>
                                                @endforeach
                                            </ul>
                                        @endif

                                        @foreach ($insights['drills'] ?? [] as $drill)
                                            @php
                                                // Built here rather than in six nested directives:
                                                // a segment line is one sentence, and Blade control
                                                // flow inline in a <p> is how templates become
                                                // unreadable and unrenderable at the same time.
                                                $parts = [];
                                                foreach (array_slice($drill['segments'], 0, 4) as $segment) {
                                                    $sign = $segment['delta'] >= 0 ? '+' : '';
                                                    $share = $segment['share'] === null
                                                        ? ''
                                                        : ' ('.$segment['share'].'% do movimento)';
                                                    $parts[] = $segment['label'].' '.$sign.$segment['delta'].$share;
                                                }
                                            @endphp
                                            <p style="margin:12px 0 0;font:400 12px/1.6 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#4b5563;">
                                                <strong>{{ $drill['widget'] }} · {{ $drill['metric'] }}</strong>
                                                por {{ $drill['dimension'] }}: {{ implode(', ', $parts) }}
                                            </p>
                                        @endforeach

                                        <p style="margin:12px 0 0;font:400 11px/1.5 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#9ca3af;">
                                            @if ($insights['aiUsed'] ?? false)
                                                Detecção determinística; o texto acima foi redigido por IA a partir desses números.
                                            @else
                                                Detecção determinística. Nenhuma chave de IA configurada — o texto narrativo foi omitido.
                                            @endif
                                        </p>
                                    </td>
                                </tr>
                            </table>
                        </td>
                    </tr>
                @endif

                <tr>
                    <td style="padding:0 24px;">
                        @forelse ($widgets as $widget)
                            @include('mail.partials.table', [
                                'name' => $widget['name'],
                                'headers' => $widget['headers'],
                                'rows' => $widget['rows'],
                                'total' => $widget['total'],
                                'truncated' => $widget['truncated'],
                                'error' => $widget['error'],
                                'url' => $dashboardUrl,
                            ])
                        @empty
                            <p style="margin:16px 0;font:400 13px/1.5 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#6b7280;">
                                This dashboard has no widgets to report.
                            </p>
                        @endforelse
                    </td>
                </tr>

                @if (count($files ?? []) > 0)
                    <tr>
                        <td style="padding:16px 24px 0;">
                            <p style="margin:0;font:400 12px/1.6 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#374151;">
                                Attached:
                                @foreach ($files as $file)<strong>{{ $file['filename'] }}</strong>@if (! $loop->last), @endif @endforeach
                            </p>
                        </td>
                    </tr>
                @endif

                @foreach ($notes ?? [] as $note)
                    <tr>
                        <td style="padding:12px 24px 0;">
                            <p style="margin:0;padding:10px 12px;border-radius:6px;background:#fffbeb;border:1px solid #fde68a;font:400 12px/1.5 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#78350f;">
                                {{ $note }}
                            </p>
                        </td>
                    </tr>
                @endforeach

                <tr>
                    <td style="padding:24px;">
                        <a href="{{ $dashboardUrl }}"
                           style="display:inline-block;padding:10px 16px;border-radius:8px;background:#111827;color:#ffffff;text-decoration:none;font:600 13px/1 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;">
                            Open the dashboard
                        </a>
                    </td>
                </tr>

                <tr>
                    <td style="padding:0 24px 24px;border-top:1px solid #f3f4f6;">
                        <p style="margin:16px 0 0;font:400 11px/1.5 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#9ca3af;">
                            You receive this email because a mad-dash subscription lists your address.
                            Manage it from the dashboard's <em>Subscriptions</em> dialog.
                        </p>
                    </td>
                </tr>
            </table>
        </td>
    </tr>
</table>
</body>
</html>
