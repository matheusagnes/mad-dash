{{--
    Organization invitation.

    Same constraints as the digest template: plain HTML with inline styles, no
    images, no external CSS — it has to survive Outlook and Gmail's <style>
    stripping untouched. The accept URL is printed as text below the button
    because a fair number of corporate mail clients rewrite or strip the
    anchor entirely, and the link IS the credential.
--}}
<!doctype html>
<html lang="en">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width,initial-scale=1">
    <title>Invitation to {{ $organizationName }}</title>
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
                            Join {{ $organizationName }}
                        </h1>
                        <p style="margin:10px 0 0;font:400 14px/1.6 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#374151;">
                            @if ($inviterName)
                                <strong>{{ $inviterName }}</strong> invited you to join
                            @else
                                You were invited to join
                            @endif
                            <strong>{{ $organizationName }}</strong> on mad-dash as
                            <strong>{{ $role }}</strong>.
                        </p>
                    </td>
                </tr>

                <tr>
                    <td style="padding:20px 24px 4px;">
                        <a href="{{ $acceptUrl }}"
                           style="display:inline-block;padding:11px 18px;border-radius:8px;background:#111827;color:#ffffff;text-decoration:none;font:600 13px/1 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;">
                            Accept the invitation
                        </a>
                    </td>
                </tr>

                <tr>
                    <td style="padding:12px 24px 0;">
                        <p style="margin:0;font:400 12px/1.6 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#6b7280;">
                            If the button does not work, copy this address into your browser:
                        </p>
                        <p style="margin:4px 0 0;font:400 12px/1.6 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;color:#374151;word-break:break-all;">
                            {{ $acceptUrl }}
                        </p>
                    </td>
                </tr>

                <tr>
                    <td style="padding:0 24px 24px;">
                        <p style="margin:20px 0 0;padding-top:16px;border-top:1px solid #f3f4f6;font:400 11px/1.5 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#9ca3af;">
                            This invitation expires on {{ $expiresAt }} and can be used once.
                            If you were not expecting it, you can safely ignore this email —
                            nothing happens until the link is opened.
                        </p>
                    </td>
                </tr>
            </table>
        </td>
    </tr>
</table>
</body>
</html>
