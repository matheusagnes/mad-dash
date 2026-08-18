{{--
    Channel test message. Same inline-style discipline as the digest, but
    intentionally tiny: this email exists to prove delivery works, so anything
    beyond "it arrived" would only add ways for it to fail.
--}}
<!doctype html>
<html lang="en">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width,initial-scale=1">
    <title>mad-dash test notification</title>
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
                            Test notification
                        </h1>
                        <p style="margin:8px 0 0;font:400 13px/1.6 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#374151;">
                            This channel is configured correctly — scheduled digests and threshold
                            alerts pointed at it will arrive here.
                        </p>
                        <p style="margin:8px 0 0;font:400 13px/1.6 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#6b7280;">
                            Sent {{ $generatedAt }}.
                        </p>
                    </td>
                </tr>
                <tr>
                    <td style="padding:16px 24px 24px;">
                        <a href="{{ $url }}"
                           style="display:inline-block;padding:10px 16px;border-radius:8px;background:#111827;color:#ffffff;text-decoration:none;font:600 13px/1 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;">
                            Open mad-dash
                        </a>
                    </td>
                </tr>
            </table>
        </td>
    </tr>
</table>
</body>
</html>
