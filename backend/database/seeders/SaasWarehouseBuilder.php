<?php

namespace Database\Seeders;

use App\Services\Onboarding\SampleDataInstaller;
use Carbon\CarbonImmutable;
use PDO;

/**
 * The "Acme Cloud" warehouse — a REAL SQLite database standing in for a B2B
 * SaaS company's reporting replica.
 *
 * Why it exists: {@see SampleDataInstaller} builds a
 * deliberately tiny warehouse (60 customers, 900 orders) because it is what a
 * first-run user gets and it has to install in under a second. That is the
 * right size for onboarding and the wrong size for a screenshot: a dashboard
 * reading "R$ 7,4 mil" does not look like the surface a finance team argues
 * over. This one is the marketing/enterprise surface — four years, five tables,
 * ~100k rows — and nothing about it is a fixture: it is a file on disk read
 * through the ordinary read-only SQLite transport.
 *
 * DETERMINISM: `mt_srand` is seeded once and every draw comes from `mt_rand`,
 * so two machines building the file get byte-identical data. The only
 * time-dependent input is the current month, which anchors the 48-month
 * window — a screenshot taken next quarter still shows a full history ending
 * "now" instead of a series that stops in the past.
 *
 * SHAPE (what each table is for):
 *   accounts             the customer dimension — segment, region, plan, rep
 *   subscription_months  one row per account per active month (MRR snapshot)
 *   arr_movements        the DERIVATIVE of the snapshot: new / expansion /
 *                        contraction / churn — this is what the ARR bridge and
 *                        NRR are computed from, so the bridge can never
 *                        disagree with the snapshot it came from
 *   opportunities        the pipeline — stage, amount, rep, close month
 *   tickets              support — severity, response/resolution, CSAT
 */
class SaasWarehouseBuilder
{
    /** Months of history, ending with the current (partial) month. */
    public const MONTHS = 48;

    private const SEED = 20260818;

    /** Segment mix, and the MRR band each segment lives in (BRL/month). */
    private const SEGMENTS = [
        // name,            share, plan,          mrrMin, mrrMax, seatsMin, seatsMax
        ['SMB', 63, 'Starter', 290, 710, 3, 25],
        ['Mid-Market', 29, 'Growth', 1_380, 3_960, 20, 140],
        ['Enterprise', 8, 'Enterprise', 5_280, 17_400, 120, 1_400],
    ];

    private const REGIONS = [
        ['Brasil', 46],
        ['LatAm', 17],
        ['América do Norte', 24],
        ['Europa', 13],
    ];

    private const INDUSTRIES = [
        'Varejo', 'Serviços financeiros', 'Saúde', 'Indústria',
        'Tecnologia', 'Educação', 'Logística', 'Telecom',
    ];

    private const REPS = [
        'Beatriz Nogueira', 'Caio Ferraz', 'Daniela Prado', 'Eduardo Lins',
        'Fernanda Arruda', 'Gustavo Rocha', 'Helena Vasques', 'Igor Mendonça',
    ];

    private const CSMS = [
        'Aline Castro', 'Bruno Tavares', 'Clara Ribeiro', 'Diego Assunção', 'Elisa Marques',
    ];

    /** Company-name parts — enough combinations to fill 1.4k unique accounts. */
    private const NAME_A = [
        'Norte', 'Vértice', 'Atlas', 'Meridian', 'Aurora', 'Cordilheira', 'Praia', 'Boreal',
        'Lumen', 'Solaris', 'Ápice', 'Terrano', 'Vega', 'Ônix', 'Palmares', 'Ibirá',
        'Cristal', 'Ferrovia', 'Delta', 'Sirius', 'Marlim', 'Guará', 'Zênite', 'Pampa',
    ];

    private const NAME_B = [
        'Log', 'Bank', 'Saúde', 'Tech', 'Retail', 'Energia', 'Capital', 'Foods',
        'Farma', 'Seguros', 'Telecom', 'Educação', 'Indústria', 'Mobilidade',
    ];

    private const NAME_C = ['S.A.', 'Ltda', 'Group', 'Holding', 'Brasil', 'Participações'];

    private const CHURN_REASONS = [
        'Preço', 'Baixa adoção', 'Mudança de fornecedor', 'Fusão/aquisição',
        'Projeto encerrado', 'Falta de recurso',
    ];

    private const OPP_STAGES = [
        'Qualificação', 'Descoberta', 'Proposta', 'Negociação',
    ];

    private const TICKET_SEVERITIES = [
        // label, share, firstResponseMin (min/max), resolutionHours (min/max)
        ['S1 — Crítico', 6, 4, 22, 1, 9],
        ['S2 — Alto', 19, 12, 70, 4, 26],
        ['S3 — Médio', 45, 30, 190, 8, 72],
        ['S4 — Baixo', 30, 60, 380, 16, 160],
    ];

    /**
     * Builds the file if it is missing and returns its absolute path.
     *
     * `$force` rebuilds it from scratch — the seeder passes it when the file
     * predates a shape change, because a stale file with the old columns
     * fails at query time (as an unreadable dashboard) rather than at build
     * time.
     */
    public function build(string $path, bool $force = false): string
    {
        if (file_exists($path) && ! $force) {
            return $path;
        }

        if (file_exists($path)) {
            unlink($path);
        }

        $dir = dirname($path);

        if (! is_dir($dir)) {
            mkdir($dir, 0755, true);
        }

        $pdo = new PDO('sqlite:'.$path);
        $pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);

        $this->schema($pdo);

        mt_srand(self::SEED);

        // The window ends on the FIRST day of the current month: everything
        // before it is a closed month, and the current one is filled only
        // partially, exactly like a live warehouse mid-month.
        $end = CarbonImmutable::now()->startOfMonth();
        $start = $end->subMonths(self::MONTHS - 1);

        $pdo->beginTransaction();

        $accounts = $this->accounts($pdo, $start, $end);
        $snapshots = $this->subscriptionMonths($pdo, $accounts, $start, $end);
        $this->arrMovements($pdo, $snapshots);
        $this->opportunities($pdo, $accounts, $start, $end);
        $this->tickets($pdo, $accounts, $snapshots, $start, $end);

        $pdo->commit();

        // The dashboards group by month and filter by segment/region on every
        // card; without these the 48-month window is a full scan per widget.
        $pdo->exec('CREATE INDEX idx_sub_month ON subscription_months (month)');
        $pdo->exec('CREATE INDEX idx_sub_account ON subscription_months (account_id, month_index)');
        $pdo->exec('CREATE INDEX idx_mov_month ON arr_movements (month, kind)');
        $pdo->exec('CREATE INDEX idx_opp_close ON opportunities (close_month, stage)');
        $pdo->exec('CREATE INDEX idx_tkt_open ON tickets (opened_month, severity)');

        return $path;
    }

    private function schema(PDO $pdo): void
    {
        $pdo->exec('CREATE TABLE accounts (
            id INTEGER PRIMARY KEY,
            name TEXT NOT NULL,
            segment TEXT NOT NULL,
            industry TEXT NOT NULL,
            region TEXT NOT NULL,
            plan TEXT NOT NULL,
            account_exec TEXT NOT NULL,
            csm TEXT NOT NULL,
            seats INTEGER NOT NULL,
            health_score INTEGER NOT NULL,
            started_month TEXT NOT NULL,
            churned_month TEXT,
            churn_reason TEXT
        )');

        $pdo->exec('CREATE TABLE subscription_months (
            id INTEGER PRIMARY KEY,
            account_id INTEGER NOT NULL REFERENCES accounts(id),
            month TEXT NOT NULL,
            month_date TEXT NOT NULL,
            month_index INTEGER NOT NULL,
            mrr REAL NOT NULL,
            arr REAL NOT NULL,
            seats INTEGER NOT NULL,
            plan TEXT NOT NULL,
            tenure_months INTEGER NOT NULL
        )');

        $pdo->exec('CREATE TABLE arr_movements (
            id INTEGER PRIMARY KEY,
            account_id INTEGER NOT NULL REFERENCES accounts(id),
            month TEXT NOT NULL,
            month_index INTEGER NOT NULL,
            kind TEXT NOT NULL,
            mrr_delta REAL NOT NULL,
            arr_delta REAL NOT NULL
        )');

        $pdo->exec('CREATE TABLE opportunities (
            id INTEGER PRIMARY KEY,
            account_id INTEGER REFERENCES accounts(id),
            name TEXT NOT NULL,
            segment TEXT NOT NULL,
            region TEXT NOT NULL,
            account_exec TEXT NOT NULL,
            stage TEXT NOT NULL,
            amount REAL NOT NULL,
            created_month TEXT NOT NULL,
            close_month TEXT
        )');

        $pdo->exec('CREATE TABLE tickets (
            id INTEGER PRIMARY KEY,
            account_id INTEGER NOT NULL REFERENCES accounts(id),
            severity TEXT NOT NULL,
            opened_month TEXT NOT NULL,
            first_response_minutes INTEGER NOT NULL,
            resolution_hours REAL NOT NULL,
            breached_sla INTEGER NOT NULL,
            csat INTEGER
        )');
    }

    // ------------------------------------------------------------- accounts

    /**
     * @return list<array{id:int,segment:string,region:string,plan:string,exec:string,
     *     seats:int,startIndex:int,churnIndex:int|null,baseMrr:float}>
     */
    private function accounts(PDO $pdo, CarbonImmutable $start, CarbonImmutable $end): array
    {
        $insert = $pdo->prepare(
            'INSERT INTO accounts (id, name, segment, industry, region, plan, account_exec, csm,
                seats, health_score, started_month, churned_month, churn_reason)
             VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)'
        );

        $accounts = [];
        $used = [];
        $id = 0;

        // Acquisition grows over the window: an early month lands ~18 new
        // logos, the last ones ~44. A flat curve would make every cohort the
        // same size and the retention pivot unreadable.
        for ($m = 0; $m < self::MONTHS; $m++) {
            $newLogos = (int) round(18 + 26 * ($m / (self::MONTHS - 1))) + mt_rand(-4, 4);

            for ($n = 0; $n < $newLogos; $n++) {
                $segment = $this->weighted(array_map(
                    fn (array $s) => [$s, $s[1]],
                    self::SEGMENTS,
                ));

                [$segmentName, , $plan, $mrrMin, $mrrMax, $seatMin, $seatMax] = $segment;

                $region = $this->weighted(array_map(fn (array $r) => [$r[0], $r[1]], self::REGIONS));

                do {
                    $name = self::NAME_A[mt_rand(0, count(self::NAME_A) - 1)]
                        .' '.self::NAME_B[mt_rand(0, count(self::NAME_B) - 1)]
                        .' '.self::NAME_C[mt_rand(0, count(self::NAME_C) - 1)];
                } while (isset($used[$name]));

                $used[$name] = true;
                $id++;

                $seats = mt_rand($seatMin, $seatMax);
                $baseMrr = mt_rand($mrrMin, $mrrMax);

                // Survival: the longer an account has been around the less
                // likely it is to have churned, and Enterprise churns least.
                $age = self::MONTHS - $m;
                $churnPressure = match ($segmentName) {
                    'SMB' => 17,
                    'Mid-Market' => 9,
                    default => 4,
                };
                $churnIndex = null;

                if ($age > 3 && mt_rand(1, 100) <= $churnPressure) {
                    // Churn lands somewhere after a minimum tenure of 3 months.
                    $churnIndex = $m + 3 + mt_rand(0, max(1, $age - 4));

                    if ($churnIndex >= self::MONTHS) {
                        $churnIndex = null;
                    }
                }

                $health = $churnIndex !== null
                    ? mt_rand(18, 58)
                    : mt_rand(58, 98);

                $startMonth = $start->addMonths($m)->format('Y-m');

                $insert->execute([
                    $id,
                    $name,
                    $segmentName,
                    self::INDUSTRIES[mt_rand(0, count(self::INDUSTRIES) - 1)],
                    $region,
                    $plan,
                    self::REPS[mt_rand(0, count(self::REPS) - 1)],
                    self::CSMS[mt_rand(0, count(self::CSMS) - 1)],
                    $seats,
                    $health,
                    $startMonth,
                    $churnIndex !== null ? $start->addMonths($churnIndex)->format('Y-m') : null,
                    $churnIndex !== null ? self::CHURN_REASONS[mt_rand(0, count(self::CHURN_REASONS) - 1)] : null,
                ]);

                $accounts[] = [
                    'id' => $id,
                    'segment' => $segmentName,
                    'region' => $region,
                    'plan' => $plan,
                    'exec' => self::REPS[mt_rand(0, count(self::REPS) - 1)],
                    'seats' => $seats,
                    'startIndex' => $m,
                    'churnIndex' => $churnIndex,
                    'baseMrr' => (float) $baseMrr,
                ];
            }
        }

        unset($end);

        return $accounts;
    }

    // -------------------------------------------------------------- snapshot

    /**
     * One row per account per active month. Expansion is a slow ramp with
     * occasional seat jumps; contraction is rarer and smaller — which is what
     * makes NRR land above 100% without being flat.
     *
     * @param  list<array<string, mixed>>  $accounts
     * @return list<array{account:int,index:int,mrr:float}>
     */
    private function subscriptionMonths(PDO $pdo, array $accounts, CarbonImmutable $start, CarbonImmutable $end): array
    {
        $insert = $pdo->prepare(
            'INSERT INTO subscription_months (account_id, month, month_date, month_index,
                mrr, arr, seats, plan, tenure_months)
             VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)'
        );

        $snapshots = [];

        foreach ($accounts as $account) {
            $last = $account['churnIndex'] !== null
                ? $account['churnIndex'] - 1
                : self::MONTHS - 1;

            $mrr = $account['baseMrr'];
            $seats = $account['seats'];

            for ($m = $account['startIndex']; $m <= $last; $m++) {
                $tenure = $m - $account['startIndex'];

                if ($tenure > 0) {
                    // Seat expansion: a fifth of the months move, mostly up.
                    $roll = mt_rand(1, 100);

                    if ($roll <= 16) {
                        $growth = 1 + mt_rand(4, 18) / 100;
                        $mrr *= $growth;
                        $seats = (int) ceil($seats * $growth);
                    } elseif ($roll <= 20) {
                        $shrink = 1 - mt_rand(3, 10) / 100;
                        $mrr *= $shrink;
                        $seats = max(1, (int) floor($seats * $shrink));
                    }

                    // A soft yearly price index, so the series has a trend
                    // even for accounts that never change seats.
                    if ($tenure % 12 === 0) {
                        $mrr *= 1.05;
                    }
                }

                $mrr = round($mrr, 2);

                $insert->execute([
                    $account['id'],
                    $start->addMonths($m)->format('Y-m'),
                    $start->addMonths($m)->format('Y-m-d'),
                    $m,
                    $mrr,
                    round($mrr * 12, 2),
                    $seats,
                    $account['plan'],
                    $tenure,
                ]);

                $snapshots[] = ['account' => $account['id'], 'index' => $m, 'mrr' => $mrr];
            }
        }

        unset($end);

        return $snapshots;
    }

    // ------------------------------------------------------------- movements

    /**
     * The ARR bridge, derived from the snapshot rather than generated beside
     * it. Deriving is the whole point: a bridge that is generated
     * independently drifts from the balance it is supposed to explain, and a
     * demo that does not add up is worse than no demo.
     *
     * @param  list<array{account:int,index:int,mrr:float}>  $snapshots
     */
    private function arrMovements(PDO $pdo, array $snapshots): void
    {
        $insert = $pdo->prepare(
            'INSERT INTO arr_movements (account_id, month, month_index, kind, mrr_delta, arr_delta)
             VALUES (?, ?, ?, ?, ?, ?)'
        );

        $start = CarbonImmutable::now()->startOfMonth()->subMonths(self::MONTHS - 1);

        /** @var array<int, list<array{index:int,mrr:float}>> $byAccount */
        $byAccount = [];

        foreach ($snapshots as $row) {
            $byAccount[$row['account']][] = ['index' => $row['index'], 'mrr' => $row['mrr']];
        }

        foreach ($byAccount as $accountId => $rows) {
            $previous = null;

            foreach ($rows as $row) {
                $month = $start->addMonths($row['index'])->format('Y-m');

                if ($previous === null) {
                    $insert->execute([$accountId, $month, $row['index'], 'novo', $row['mrr'], round($row['mrr'] * 12, 2)]);
                } else {
                    $delta = round($row['mrr'] - $previous['mrr'], 2);

                    if ($delta > 0.01) {
                        $insert->execute([$accountId, $month, $row['index'], 'expansão', $delta, round($delta * 12, 2)]);
                    } elseif ($delta < -0.01) {
                        $insert->execute([$accountId, $month, $row['index'], 'contração', $delta, round($delta * 12, 2)]);
                    }
                }

                $previous = $row;
            }

            // Churn lands on the month AFTER the last active one — the month
            // the revenue is actually missing from.
            $lastRow = $rows[count($rows) - 1];

            if ($lastRow['index'] < self::MONTHS - 1) {
                $insert->execute([
                    $accountId,
                    $start->addMonths($lastRow['index'] + 1)->format('Y-m'),
                    $lastRow['index'] + 1,
                    'churn',
                    -$lastRow['mrr'],
                    round(-$lastRow['mrr'] * 12, 2),
                ]);
            }
        }
    }

    // ---------------------------------------------------------------- sales

    /**
     * The pipeline. Closed-won deals are anchored on accounts that really
     * started that month, so "ganhos" reconciles with new logos instead of
     * being a second, contradictory story.
     *
     * @param  list<array<string, mixed>>  $accounts
     */
    private function opportunities(PDO $pdo, array $accounts, CarbonImmutable $start, CarbonImmutable $end): void
    {
        $insert = $pdo->prepare(
            'INSERT INTO opportunities (account_id, name, segment, region, account_exec, stage,
                amount, created_month, close_month)
             VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)'
        );

        // 1) Every won deal mirrors an account that started.
        foreach ($accounts as $account) {
            $cycle = match ($account['segment']) {
                'Enterprise' => mt_rand(3, 7),
                'Mid-Market' => mt_rand(2, 4),
                default => mt_rand(0, 2),
            };

            $created = max(0, $account['startIndex'] - $cycle);

            $insert->execute([
                $account['id'],
                'Contrato anual — '.$account['segment'],
                $account['segment'],
                $account['region'],
                $account['exec'],
                'Fechado ganho',
                round($account['baseMrr'] * 12, 2),
                $start->addMonths($created)->format('Y-m'),
                $start->addMonths($account['startIndex'])->format('Y-m'),
            ]);
        }

        // 2) Losses. ~2.6 losses per win puts the win rate near 28%, which is
        //    what a B2B SaaS board actually sees; 1:1 would read as fantasy.
        $lost = (int) round(count($accounts) * 2.6);

        for ($i = 0; $i < $lost; $i++) {
            $reference = $accounts[mt_rand(0, count($accounts) - 1)];
            $created = mt_rand(0, self::MONTHS - 2);
            $cycle = mt_rand(1, 6);
            $close = min(self::MONTHS - 1, $created + $cycle);

            $insert->execute([
                null,
                'Oportunidade — '.$reference['segment'],
                $reference['segment'],
                $reference['region'],
                self::REPS[mt_rand(0, count(self::REPS) - 1)],
                'Fechado perdido',
                round($reference['baseMrr'] * 12 * (mt_rand(70, 160) / 100), 2),
                $start->addMonths($created)->format('Y-m'),
                $start->addMonths($close)->format('Y-m'),
            ]);
        }

        // 3) Open pipeline — the deals that are still alive right now. Sized
        //    so coverage lands near 2x ARR, which is what a board deck shows.
        $open = 780;

        for ($i = 0; $i < $open; $i++) {
            $reference = $accounts[mt_rand(0, count($accounts) - 1)];
            $stage = self::OPP_STAGES[mt_rand(0, count(self::OPP_STAGES) - 1)];

            // Later stages are older and bigger.
            $stageIndex = array_search($stage, self::OPP_STAGES, true);
            $created = self::MONTHS - 1 - mt_rand(0, 2 + (int) $stageIndex * 2);
            $sizeBoost = 1 + (int) $stageIndex * 0.22;

            $insert->execute([
                null,
                'Oportunidade — '.$reference['segment'],
                $reference['segment'],
                $reference['region'],
                self::REPS[mt_rand(0, count(self::REPS) - 1)],
                $stage,
                round($reference['baseMrr'] * 12 * $sizeBoost * (mt_rand(90, 260) / 100), 2),
                $start->addMonths(max(0, $created))->format('Y-m'),
                null,
            ]);
        }

        unset($end);
    }

    // -------------------------------------------------------------- support

    /**
     * Support volume follows the installed base: a month with more active
     * accounts opens more tickets, so the support tab moves with the revenue
     * tab instead of looking like an unrelated dataset.
     *
     * @param  list<array<string, mixed>>  $accounts
     * @param  list<array{account:int,index:int,mrr:float}>  $snapshots
     */
    private function tickets(PDO $pdo, array $accounts, array $snapshots, CarbonImmutable $start, CarbonImmutable $end): void
    {
        $insert = $pdo->prepare(
            'INSERT INTO tickets (account_id, severity, opened_month, first_response_minutes,
                resolution_hours, breached_sla, csat)
             VALUES (?, ?, ?, ?, ?, ?, ?)'
        );

        /** @var array<int, list<int>> $activeByMonth */
        $activeByMonth = [];

        foreach ($snapshots as $row) {
            $activeByMonth[$row['index']][] = $row['account'];
        }

        $severities = array_map(fn (array $s) => [$s, $s[1]], self::TICKET_SEVERITIES);

        foreach ($activeByMonth as $monthIndex => $active) {
            // ~0.9 tickets per active account per month, and support quality
            // improves over the window (the SLA line has to go somewhere).
            $volume = (int) round(count($active) * 0.9);
            $maturity = $monthIndex / (self::MONTHS - 1);

            for ($i = 0; $i < $volume; $i++) {
                /** @var array{0:string,1:int,2:int,3:int,4:int,5:int} $severity */
                $severity = $this->weighted($severities);
                [$label, , $frMin, $frMax, $resMin, $resMax] = $severity;

                // A 25% improvement in response time across the window.
                $improve = 1 - 0.25 * $maturity;
                $firstResponse = (int) round(mt_rand($frMin, $frMax) * $improve);
                $resolution = round(mt_rand($resMin, $resMax) * $improve + mt_rand(0, 9) / 10, 1);

                $target = match ($label) {
                    'S1 — Crítico' => 15,
                    'S2 — Alto' => 60,
                    'S3 — Médio' => 180,
                    default => 480,
                };

                $insert->execute([
                    $active[mt_rand(0, count($active) - 1)],
                    $label,
                    $start->addMonths($monthIndex)->format('Y-m'),
                    $firstResponse,
                    $resolution,
                    $firstResponse > $target ? 1 : 0,
                    mt_rand(1, 100) <= 62 ? min(5, max(1, 6 - (int) ceil($resolution / 40))) : null,
                ]);
            }
        }

        unset($accounts, $end);
    }

    // ------------------------------------------------------------ primitives

    /**
     * Weighted draw. Takes `[value, weight]` pairs and returns a value —
     * `mt_rand` only, so the whole file stays reproducible from one seed.
     *
     * @param  list<array{0:mixed,1:int}>  $pairs
     */
    private function weighted(array $pairs): mixed
    {
        $total = array_sum(array_column($pairs, 1));
        $roll = mt_rand(1, $total);

        foreach ($pairs as [$value, $weight]) {
            $roll -= $weight;

            if ($roll <= 0) {
                return $value;
            }
        }

        return $pairs[count($pairs) - 1][0];
    }
}
