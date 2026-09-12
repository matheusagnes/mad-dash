{{--
    Threshold alert notification. Same constraints as the digest: inline
    styles, table layout, no images. The crossed condition is stated in the
    subject AND repeated as the first thing in the body — an alert that only
    makes sense once opened is a bad alert.
--}}
<!doctype html>
<html lang="en">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width,initial-scale=1">
    <title>{{ $widgetName }}</title>
</head>
<body style="margin:0;padding:0;background:#f3f4f6;">
<table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%" style="background:#f3f4f6;">
    <tr>
        <td align="center" style="padding:24px 12px;">
            <table role="presentation" cellpadding="0" cellspacing="0" border="0" width="640"
                   style="width:640px;max-width:100%;background:#ffffff;border-radius:10px;border:1px solid #e5e7eb;">
                <tr>
                    <td style="padding:24px 24px 8px;">
                        <p style="margin:0 0 4px;font:600 11px/1 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;letter-spacing:.08em;text-transform:uppercase;color:#b45309;">
                            mad-dash · alert
                        </p>
                        <h1 style="margin:0;font:700 20px/1.3 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#111827;">
                            {{ $widgetName }} reached {{ $value }}
                        </h1>
                    </td>
                </tr>

                <tr>
                    <td style="padding:8px 24px 0;">
                        <table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%"
                               style="border-collapse:collapse;background:#fffbeb;border:1px solid #fde68a;border-radius:8px;">
                            <tr>
                                <td style="padding:12px 14px;font:400 13px/1.6 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#78350f;">
                                    <strong>{{ $metricPath }}</strong> ({{ match ($aggregation) { 'percent_change' => 'change between two consecutive dated points', 'age_hours' => 'hours since the latest date in the result', default => $aggregation } }}) = <strong>{{ $value }}</strong><br>
                                    Condition met: <strong>{{ $condition }}</strong><br>
                                    Triggered {{ $triggeredAt }}.
                                </td>
                            </tr>
                        </table>
                    </td>
                </tr>

                <tr>
                    <td style="padding:0 24px;">
                        @if ($table !== null)
                            @include('mail.partials.table', [
                                'name' => 'Current result',
                                'headers' => $table['headers'],
                                'rows' => $table['rows'],
                                'total' => $table['total'],
                                'truncated' => $table['truncated'],
                                'error' => null,
                                'url' => $widgetUrl,
                            ])
                        @endif
                    </td>
                </tr>

                <tr>
                    <td style="padding:24px;">
                        <a href="{{ $widgetUrl }}"
                           style="display:inline-block;padding:10px 16px;border-radius:8px;background:#111827;color:#ffffff;text-decoration:none;font:600 13px/1 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;">
                            Open the widget
                        </a>
                    </td>
                </tr>

                <tr>
                    <td style="padding:0 24px 24px;border-top:1px solid #f3f4f6;">
                        <p style="margin:16px 0 0;font:400 11px/1.5 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#9ca3af;">
                            Further notifications for this alert are suppressed until its cooldown elapses.
                        </p>
                    </td>
                </tr>
            </table>
        </td>
    </tr>
</table>
</body>
</html>
