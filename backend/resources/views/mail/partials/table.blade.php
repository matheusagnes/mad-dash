{{--
    One tabular widget rendition. Inline styles only and a <table> layout:
    email clients strip <style> blocks, ignore flex/grid and (Outlook) render
    no SVG at all — so the digest ships the data as a real table rather than a
    picture of one.

    @param string      $name       widget name (heading)
    @param list        $headers    column labels
    @param list        $rows       already-capped row tuples (strings)
    @param int         $total      row count BEFORE the cap
    @param bool        $truncated  more rows exist than are shown
    @param string|null $error      render failure message, when the cell failed
    @param string      $url        deep link back to the studio ("see more")
--}}
<h3 style="margin:24px 0 8px;font:600 15px/1.3 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#111827;">
    {{ $name }}
</h3>

@if ($error !== null)
    <p style="margin:0;padding:10px 12px;border-radius:6px;background:#fef2f2;border:1px solid #fecaca;font:400 13px/1.5 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#991b1b;">
        {{ $error }}
    </p>
@elseif (count($rows) === 0)
    <p style="margin:0;font:400 13px/1.5 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#6b7280;">
        No rows.
    </p>
@else
    <table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%"
           style="border-collapse:collapse;width:100%;font:400 13px/1.4 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;">
        <thead>
        <tr>
            @foreach ($headers as $header)
                <th align="left"
                    style="padding:6px 10px;border-bottom:2px solid #e5e7eb;color:#6b7280;font-weight:600;text-transform:uppercase;font-size:11px;letter-spacing:.03em;">
                    {{ $header }}
                </th>
            @endforeach
        </tr>
        </thead>
        <tbody>
        @foreach ($rows as $index => $row)
            <tr style="background:{{ $index % 2 === 0 ? '#ffffff' : '#f9fafb' }};">
                @foreach ($row as $cell)
                    <td style="padding:6px 10px;border-bottom:1px solid #f3f4f6;color:#111827;">{{ $cell }}</td>
                @endforeach
            </tr>
        @endforeach
        </tbody>
    </table>

    @if ($truncated)
        <p style="margin:8px 0 0;font:400 12px/1.5 -apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#6b7280;">
            Showing {{ count($rows) }} of {{ $total }} rows —
            <a href="{{ $url }}" style="color:#2563eb;text-decoration:none;">see more</a>
        </p>
    @endif
@endif
