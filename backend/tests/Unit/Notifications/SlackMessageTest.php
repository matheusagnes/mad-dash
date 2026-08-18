<?php

namespace Tests\Unit\Notifications;

use App\Services\Notifications\NotificationMessage;
use App\Services\Notifications\SlackMessage;
use PHPUnit\Framework\TestCase;

/**
 * The Slack body. Block Kit is unforgiving — a malformed block makes the whole
 * message fail to post, and Slack answers with a 400 that names the block
 * index and nothing else — so the shape is pinned here rather than discovered
 * in production.
 *
 * The readability rules are asserted too (fields instead of a preformatted
 * table, a capped header, one action button), because "it posted" and "it is
 * readable on a phone" are different bars.
 */
class SlackMessageTest extends TestCase
{
    private SlackMessage $slack;

    protected function setUp(): void
    {
        parent::setUp();
        $this->slack = new SlackMessage;
    }

    private function alert(array $overrides = []): NotificationMessage
    {
        return new NotificationMessage(
            kind: $overrides['kind'] ?? NotificationMessage::KIND_ALERT,
            title: $overrides['title'] ?? 'Receita por país',
            url: $overrides['url'] ?? 'https://studio.example.com/widgets/w1',
            generatedAt: 'Mon, Aug 17, 2026 9:00 AM UTC',
            generatedAtIso: '2026-08-17T09:00:00+00:00',
            metrics: $overrides['metrics'] ?? [
                ['label' => 'revenue', 'value' => 1234.5, 'display' => '1234.5', 'aggregate' => 'value'],
                ['label' => 'orders', 'value' => 42.0, 'display' => '42', 'aggregate' => 'sum'],
            ],
            condition: $overrides['condition'] ?? [
                'metric' => 'revenue', 'operator' => 'gt', 'threshold' => 1000.0,
                'value' => 1234.5, 'display' => '1234.5', 'aggregation' => 'max',
                'text' => '1234.5 > 1000',
            ],
            tables: $overrides['tables'] ?? [[
                'name' => 'Receita', 'headers' => ['País'], 'rows' => [['BR']],
                'total' => 3, 'truncated' => true, 'error' => null,
            ]],
            notes: $overrides['notes'] ?? [],
        );
    }

    /** @return list<array<string, mixed>> */
    private function blocksOfType(array $payload, string $type): array
    {
        return array_values(array_filter(
            $payload['blocks'],
            fn (array $block) => $block['type'] === $type,
        ));
    }

    public function test_the_body_has_fallback_text_and_a_header_block(): void
    {
        $payload = $this->slack->build($this->alert());

        $this->assertArrayHasKey('text', $payload);
        $this->assertStringContainsString('Receita por país', $payload['text']);

        $header = $payload['blocks'][0];
        $this->assertSame('header', $header['type']);
        $this->assertSame('plain_text', $header['text']['type']);
        $this->assertStringContainsString('Receita por país', $header['text']['text']);
    }

    public function test_the_kpi_values_land_in_section_fields_two_up(): void
    {
        $payload = $this->slack->build($this->alert());
        $fields = $this->blocksOfType($payload, 'section');

        $withFields = array_values(array_filter($fields, fn (array $block) => isset($block['fields'])));
        $this->assertCount(1, $withFields);

        $texts = array_column($withFields[0]['fields'], 'text');
        $this->assertSame("*revenue*\n1234.5", $texts[0]);
        // A folded series says so — a sum must never read as a reading.
        $this->assertSame("*orders (sum)*\n42", $texts[1]);
        foreach ($withFields[0]['fields'] as $field) {
            $this->assertSame('mrkdwn', $field['type']);
        }
    }

    public function test_an_alert_states_the_threshold_that_fired(): void
    {
        $payload = $this->slack->build($this->alert());
        $contexts = $this->blocksOfType($payload, 'context');
        $text = implode(' ', array_map(fn (array $block) => $block['elements'][0]['text'], $contexts));

        $this->assertStringContainsString('Threshold:', $text);
        $this->assertStringContainsString('revenue', $text);
        $this->assertStringContainsString('(max)', $text);
        $this->assertStringContainsString('> 1000', $text);
        $this->assertStringContainsString('Mon, Aug 17, 2026 9:00 AM UTC', $text);
    }

    public function test_a_digest_links_the_dashboard_and_never_shows_a_threshold(): void
    {
        $payload = $this->slack->build($this->alert([
            'kind' => NotificationMessage::KIND_SUBSCRIPTION,
            'condition' => null,
        ]));

        $sections = $this->blocksOfType($payload, 'section');
        $this->assertStringContainsString(
            '<https://studio.example.com/widgets/w1|Receita por país>',
            $sections[0]['text']['text'],
        );

        $contexts = implode(' ', array_map(
            fn (array $block) => $block['elements'][0]['text'],
            $this->blocksOfType($payload, 'context'),
        ));
        $this->assertStringNotContainsString('Threshold', $contexts);
    }

    public function test_there_is_exactly_one_button_back_to_mad_dash(): void
    {
        $actions = $this->blocksOfType($this->slack->build($this->alert()), 'actions');

        $this->assertCount(1, $actions);
        $this->assertCount(1, $actions[0]['elements']);
        $this->assertSame('button', $actions[0]['elements'][0]['type']);
        $this->assertSame('https://studio.example.com/widgets/w1', $actions[0]['elements'][0]['url']);
    }

    public function test_notes_travel_as_their_own_context_lines(): void
    {
        $payload = $this->slack->build($this->alert([
            'notes' => ['vendas.xlsx (7.2 MB) exceeds the 5 MB attachment limit and was not attached.'],
        ]));

        $contexts = implode(' ', array_map(
            fn (array $block) => $block['elements'][0]['text'],
            $this->blocksOfType($payload, 'context'),
        ));

        $this->assertStringContainsString('exceeds the 5 MB attachment limit', $contexts);
    }

    public function test_slack_control_characters_are_escaped(): void
    {
        $payload = $this->slack->build($this->alert([
            'title' => 'A & B <script>',
            'metrics' => [['label' => '<b>x</b>', 'value' => 1.0, 'display' => '1', 'aggregate' => 'value']],
        ]));

        $encoded = (string) json_encode($payload, JSON_UNESCAPED_SLASHES);
        $this->assertStringContainsString('A &amp; B &lt;script&gt;', $encoded);
        $this->assertStringContainsString('&lt;b&gt;x&lt;/b&gt;', $encoded);
        // The fallback line is the one place Slack renders verbatim.
        $this->assertStringNotContainsString('<script>', $encoded);
    }

    public function test_the_header_never_exceeds_slacks_hard_limit(): void
    {
        $payload = $this->slack->build($this->alert(['title' => str_repeat('long name ', 40)]));

        $this->assertLessThanOrEqual(150, mb_strlen($payload['blocks'][0]['text']['text']));
        $this->assertLessThanOrEqual(150, mb_strlen($payload['text']));
    }

    public function test_at_most_ten_fields_are_sent(): void
    {
        $metrics = array_map(
            fn (int $i) => ['label' => 'm'.$i, 'value' => (float) $i, 'display' => (string) $i, 'aggregate' => 'value'],
            range(1, 25),
        );

        $payload = $this->slack->build($this->alert(['metrics' => $metrics]));
        $withFields = array_values(array_filter(
            $this->blocksOfType($payload, 'section'),
            fn (array $block) => isset($block['fields']),
        ));

        $this->assertCount(10, $withFields[0]['fields']);
    }

    public function test_a_test_message_says_what_it_is_and_needs_no_metrics(): void
    {
        $payload = $this->slack->build(new NotificationMessage(
            kind: NotificationMessage::KIND_TEST,
            title: 'Acme',
            url: 'https://studio.example.com/settings',
            generatedAt: 'now',
            generatedAtIso: '2026-08-17T09:00:00+00:00',
        ));

        $this->assertStringContainsString('test notification', $payload['blocks'][0]['text']['text']);
        $sections = $this->blocksOfType($payload, 'section');
        $this->assertStringContainsString('configured correctly', $sections[0]['text']['text']);
    }
}
