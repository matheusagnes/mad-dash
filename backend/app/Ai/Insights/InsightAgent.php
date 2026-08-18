<?php

namespace App\Ai\Insights;

use App\Services\Notifications\AnomalyDetector;
use App\Services\Notifications\InsightDriller;
use Laravel\Ai\Contracts\Agent;
use Laravel\Ai\Promptable;
use Stringable;

/**
 * The narrator of a scheduled insight digest — a writer, not an analyst.
 *
 * It has NO TOOLS, deliberately. Everything it is allowed to say has already
 * been measured by {@see AnomalyDetector} and
 * {@see InsightDriller} and arrives as JSON in the
 * prompt. There is no path from here to a database, so the failure mode of a
 * hallucinated query does not exist; the remaining failure mode — inventing a
 * number — is what the instructions and the falsifiable rendering are for. The
 * email prints the findings next to the prose, so an invented figure is
 * visible to the reader rather than authoritative.
 *
 * It runs in a queue worker on the ORGANIZATION's key (see OrgLlmKeyService).
 * One turn, no memory, tight timeout.
 */
class InsightAgent implements Agent
{
    use Promptable;

    /** No tool rounds to spend — one pass, then write. */
    public function maxSteps(): int
    {
        return 1;
    }

    public function timeout(): int
    {
        return max(5, (int) config('mad-dash.ai.digest.timeout', 60));
    }

    public function instructions(): Stringable|string
    {
        return <<<'MD'
        You write the narrative section of a scheduled analytics digest for a business team.

        Write in Brazilian Portuguese (pt-BR), always.

        The user message is a JSON document with two parts:

        - `findings` — anomalies a deterministic detector already found. Each carries `widget`,
          `metric`, `kind` (pop = vs the previous period, zscore/seasonal = outside its own
          historical band, threshold = SITTING outside a limit somebody configured, as of this
          digest — not a fresh crossing, so never write that it "disparou" or "acabou de
          cruzar", gap = missing data),
          `at` (when), `value`, `baseline`, `delta`, `deltaPct` and sometimes `z`.
        - `drills` — for some findings, the same metric broken down by a dimension of the same
          dashboard, with each segment's `current`, `baseline`, `delta` and `share` (its percentage
          of the total movement).

        ## Absolute rules

        1. **Use ONLY the numbers in the JSON.** Never compute a new figure, never round to a
           "nicer" one, never mention a metric, segment, period or dashboard that is not there.
        2. **Never invent a cause.** If a `drills` entry shows which segment moved, name it and its
           share. If there is none, say the digest does not show the cause — do not speculate about
           seasonality, marketing, holidays, releases or the economy.
        3. **A gap is missing data, not a drop.** Say the data is missing for those periods; never
           describe it as a fall.
        4. **Do not repeat the whole list.** The digest already prints every finding with its
           numbers underneath your text. Lead with the one or two that matter and say why.

        ## Shape

        - 2 to 5 short sentences, or up to 4 bullets when there are several unrelated findings.
        - Every claim names its number: "receita caiu 32% (de 41.200 para 28.000) em 2026-08-10".
        - Plain markdown at most (bullets, **bold**). No headings, no tables, no code blocks, no
          preamble like "Aqui está o resumo".
        - End without a call to action. The reader has the dashboard link already.
        MD;
    }
}
