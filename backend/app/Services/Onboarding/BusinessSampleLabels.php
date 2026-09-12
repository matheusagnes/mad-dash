<?php

namespace App\Services\Onboarding;

/** Names are saved content in the installing person's language. */
class BusinessSampleLabels
{
    public static function for(string $locale): array
    {
        return match ($locale) {
            'pt-BR' => [
                'source' => 'Pequena empresa · dados fictícios',
                'dashboard' => 'Minha empresa · exemplo',
                'description' => 'Dados fictícios em BRL. Vendas pagas de agosto de 2026; evolução de junho a agosto. Recebíveis: saldo em aberto com vencimento anterior a 01/09/2026. Meta ilustrativa: R$ 6.000. Abra uma análise para explorar e editar.',
                'salesModel' => 'Vendas · exemplo',
                'receivablesModel' => 'Recebíveis · exemplo',
                'salesNote' => 'Dados fictícios. Uma linha por pedido; indicadores incluem apenas status paid. Total de vendas pagas, sem deduzir custos ou impostos; não representa lucro.',
                'receivablesNote' => 'Dados fictícios em 01/09/2026. Uma linha por título; balance é o saldo após pagamentos parciais. Atraso inclui apenas saldo positivo e vencimento anterior à data de referência.',
                'goal' => 'Meta de vendas · agosto de 2026',
                'sales' => ['count' => 'Pedidos pagos', 'sum' => 'Vendas pagas', 'avg' => 'Ticket médio', 'kpis' => 'Vendas · agosto de 2026', 'trend' => 'Vendas pagas · junho a agosto', 'breakdown' => 'Vendas por vendedor · agosto'],
                'receivables' => ['count' => 'Títulos em atraso', 'sum' => 'Saldo em atraso', 'avg' => 'Saldo médio por título', 'kpis' => 'Recebíveis em atraso · 01/09/2026', 'breakdown' => 'Saldo em atraso por cliente · 01/09/2026'],
            ],
            'es' => [
                'source' => 'Pequeña empresa · datos ficticios',
                'dashboard' => 'Mi empresa · ejemplo',
                'description' => 'Datos ficticios en BRL. Ventas pagadas de agosto de 2026; evolución de junio a agosto. Cuentas por cobrar: saldo pendiente con vencimiento anterior al 01/09/2026. Meta ilustrativa: R$ 6.000. Abre un análisis para explorar y editar.',
                'salesModel' => 'Ventas · ejemplo',
                'receivablesModel' => 'Cuentas por cobrar · ejemplo',
                'salesNote' => 'Datos ficticios. Una fila por pedido; los indicadores solo incluyen status paid. Ventas pagadas sin descontar costos ni impuestos; no representa beneficios.',
                'receivablesNote' => 'Datos ficticios al 01/09/2026. Una fila por factura; balance es el saldo tras pagos parciales. Solo saldo positivo y vencimiento anterior a la fecha de referencia.',
                'goal' => 'Meta de ventas · agosto de 2026',
                'sales' => ['count' => 'Pedidos pagados', 'sum' => 'Ventas pagadas', 'avg' => 'Ticket medio', 'kpis' => 'Ventas · agosto de 2026', 'trend' => 'Ventas pagadas · junio a agosto', 'breakdown' => 'Ventas por vendedor · agosto'],
                'receivables' => ['count' => 'Facturas vencidas', 'sum' => 'Saldo vencido', 'avg' => 'Saldo medio por factura', 'kpis' => 'Cuentas vencidas · 01/09/2026', 'breakdown' => 'Saldo vencido por cliente · 01/09/2026'],
            ],
            default => [
                'source' => 'Small business · fictional data',
                'dashboard' => 'My business · sample',
                'description' => 'Fictional data in BRL. Paid sales for August 2026; trend from June to August. Receivables: outstanding balance due before 2026-09-01. Illustrative target: BRL 6,000. Open an analysis to explore and edit.',
                'salesModel' => 'Sales · sample',
                'receivablesModel' => 'Receivables · sample',
                'salesNote' => 'Fictional data. One row per order; indicators only include status paid. Paid sales before costs or taxes; this is not profit.',
                'receivablesNote' => 'Fictional snapshot on 2026-09-01. One row per invoice; balance is the amount remaining after partial payments. Overdue means positive balance and a due date before the reference date.',
                'goal' => 'Sales goal · August 2026',
                'sales' => ['count' => 'Paid orders', 'sum' => 'Paid sales', 'avg' => 'Average order', 'kpis' => 'Sales · August 2026', 'trend' => 'Paid sales · June to August', 'breakdown' => 'Sales by seller · August'],
                'receivables' => ['count' => 'Overdue invoices', 'sum' => 'Overdue balance', 'avg' => 'Average invoice balance', 'kpis' => 'Overdue receivables · 2026-09-01', 'breakdown' => 'Overdue balance by customer · 2026-09-01'],
            ],
        };
    }
}
