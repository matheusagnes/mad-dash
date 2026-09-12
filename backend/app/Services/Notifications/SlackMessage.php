<?php

namespace App\Services\Notifications;

/**
 * NotificationMessage → a Slack incoming-webhook body (Block Kit).
 *
 * Written for the MOBILE app, which is where these actually get read:
 *  - a `header` block (plain_text, hard-capped at 150 chars by Slack) says
 *    what happened in one line, so the push notification alone is useful;
 *  - the numbers go in `section.fields`, which Slack lays out two-up on
 *    desktop and one-up on a phone — never a preformatted table, which wraps
 *    into garbage on a narrow screen;
 *  - the threshold that fired is a `context` block: present, quiet, and out
 *    of the way of the value that matters;
 *  - one `actions` button back to mad-dash, because the point of the message
 *    is to make someone open the dashboard.
 *
 * `text` is set as well as `blocks`: it is the notification/fallback string
 * (and what a screen reader announces), and Slack warns when it is missing.
 *
 * Slack caps a message at 50 blocks and each field at 2000 chars; the caps
 * here are far below that on purpose — a wall of numbers is not a report.
 */
class SlackMessage
{
    /** Slack renders `fields` two-up; 10 is the API maximum per section. */
    private const MAX_FIELDS = 10;

    private const MAX_HEADER = 150;

    /** Findings printed under an insight narrative. More is a wall, not a report. */
    private const MAX_INSIGHT_LINES = 5;

    /** @return array<string, mixed> */
    public function build(NotificationMessage $message): array
    {
        $blocks = [
            [
                'type' => 'header',
                'text' => ['type' => 'plain_text', 'text' => $this->header($message), 'emoji' => true],
            ],
        ];

        $subtitle = $this->subtitle($message);

        if ($subtitle !== '') {
            $blocks[] = ['type' => 'section', 'text' => ['type' => 'mrkdwn', 'text' => $subtitle]];
        }

        foreach ($this->insightBlocks($message) as $block) {
            $blocks[] = $block;
        }

        $fields = [];
        foreach (array_slice($message->metrics, 0, self::MAX_FIELDS) as $metric) {
            $label = $metric['aggregate'] === 'sum'
                ? $metric['label'].' (sum)'
                : $metric['label'];
            $fields[] = [
                'type' => 'mrkdwn',
                'text' => '*'.$this->escape($label)."*\n".$this->escape($metric['display']),
            ];
        }

        if ($fields !== []) {
            $blocks[] = ['type' => 'section', 'fields' => $fields];
        }

        foreach ($message->notes as $note) {
            $blocks[] = [
                'type' => 'context',
                'elements' => [['type' => 'mrkdwn', 'text' => $this->escape($note)]],
            ];
        }

        $context = $this->context($message);

        if ($context !== '') {
            $blocks[] = ['type' => 'context', 'elements' => [['type' => 'mrkdwn', 'text' => $context]]];
        }

        if ($message->url !== '') {
            $blocks[] = [
                'type' => 'actions',
                'elements' => [[
                    'type' => 'button',
                    'text' => ['type' => 'plain_text', 'text' => $this->buttonLabel($message), 'emoji' => true],
                    'url' => $message->url,
                ]],
            ];
        }

        return [
            'text' => $this->truncate($this->escape($message->headline()), self::MAX_HEADER),
            'blocks' => $blocks,
        ];
    }

    /**
     * The insight section: the verdict, the narrative (when there is one) and
     * the findings as numbered lines.
     *
     * The findings are printed even when the narrative exists, and that is the
     * point — a reader on a phone must be able to check the sentence against
     * the figures without opening anything. The verdict line is present even
     * when nothing was found, because "nada relevante" is the useful answer on
     * most days and silence would read as a broken integration.
     *
     * @return list<array<string, mixed>>
     */
    private function insightBlocks(NotificationMessage $message): array
    {
        $insights = $message->insights;

        if ($insights === null) {
            return [];
        }

        $blocks = [[
            'type' => 'section',
            'text' => ['type' => 'mrkdwn', 'text' => '*'.$this->escape($insights->summary()).'*'],
        ]];

        if ($insights->narrative !== '') {
            $blocks[] = [
                'type' => 'section',
                'text' => [
                    'type' => 'mrkdwn',
                    // Slack section text caps at 3000 chars; the narrative is
                    // instructed to be short, but never trust the model on it.
                    'text' => $this->truncate($this->escape($insights->narrative), 2800),
                ],
            ];
        }

        $lines = $insights->lines(self::MAX_INSIGHT_LINES);

        if ($lines !== []) {
            $blocks[] = [
                'type' => 'section',
                'text' => [
                    'type' => 'mrkdwn',
                    'text' => implode("\n", array_map(fn (string $line): string => '• '.$this->escape($line), $lines)),
                ],
            ];
        }

        return $blocks;
    }

    private function header(NotificationMessage $message): string
    {
        // Slack's escaping rules apply to plain_text too — it un-escapes the
        // three entities on render, so a dashboard called "R&D" survives.
        $title = $this->escape($message->title);

        $text = match ($message->kind) {
            NotificationMessage::KIND_ALERT => '🚨 '.$title,
            NotificationMessage::KIND_TEST => '✅ mad-dash test notification',
            NotificationMessage::KIND_INSIGHT => '🔎 '.$title,
            default => '📊 '.$title,
        };

        return $this->truncate($text, self::MAX_HEADER);
    }

    /** The one-line "what is this" under the header. */
    private function subtitle(NotificationMessage $message): string
    {
        $title = $this->escape($message->title);
        $link = $message->url !== '' ? '<'.$message->url.'|'.$title.'>' : '*'.$title.'*';

        return match ($message->kind) {
            NotificationMessage::KIND_ALERT => 'Alert on '.$link.' — *'
                .$this->escape((string) ($message->condition['text'] ?? '')).'*',
            NotificationMessage::KIND_TEST => 'If you can read this, the channel is configured correctly.',
            NotificationMessage::KIND_INSIGHT => 'Insight digest of '.$link.'.',
            default => 'Scheduled digest of '.$link.'.',
        };
    }

    private function context(NotificationMessage $message): string
    {
        $parts = [];

        if ($message->kind === NotificationMessage::KIND_ALERT && $message->condition !== null) {
            $parts[] = 'Threshold: `'.$this->escape((string) $message->condition['metric']).'` ('
                .$this->escape($message->condition['aggregation'] === 'percent_change' ? 'percentage change' : (string) $message->condition['aggregation']).') '
                .$this->symbol((string) $message->condition['operator']).' '
                .$this->escape($this->number((float) $message->condition['threshold']))
                .(($message->condition['aggregation'] ?? '') === 'percent_change' ? '%' : '');
        }

        if (count($message->tables) > 0) {
            $rows = array_sum(array_map(fn (array $table) => (int) ($table['total'] ?? 0), $message->tables));
            $parts[] = count($message->tables).' widget(s), '.$rows.' row(s)';
        }

        $parts[] = $this->escape($message->generatedAt);

        return implode('  ·  ', $parts);
    }

    private function buttonLabel(NotificationMessage $message): string
    {
        return match ($message->kind) {
            NotificationMessage::KIND_ALERT => 'Open the widget',
            NotificationMessage::KIND_TEST => 'Open mad-dash',
            default => 'Open the dashboard',
        };
    }

    private function symbol(string $operator): string
    {
        return match ($operator) {
            'gt' => '>',
            'gte' => '>=',
            'lt' => '<',
            'lte' => '<=',
            default => '=',
        };
    }

    private function number(float $value): string
    {
        return (new AlertEvaluator)->format($value);
    }

    /** Slack mrkdwn control characters (only these three are special). */
    private function escape(string $text): string
    {
        return str_replace(['&', '<', '>'], ['&amp;', '&lt;', '&gt;'], $text);
    }

    private function truncate(string $text, int $max): string
    {
        return mb_strlen($text) <= $max ? $text : mb_substr($text, 0, $max - 1).'…';
    }
}
