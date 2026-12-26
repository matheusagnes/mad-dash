package samples

import "app/engine/kit"

// labels are stored with the example, in the language of whoever asked for it.
type labels struct {
	source, dashboard, about          string
	salesModel, salesAbout            string
	receivablesModel, receivableAbout string
	goal                              string
	sales, receivables                kit.Labels
}

var languages = map[string]labels{
	"pt-BR": {
		source: "Pequena empresa · dados fictícios", dashboard: "Minha empresa · exemplo",
		about:      "Dados fictícios em BRL. Vendas pagas de agosto de 2026; evolução de junho a agosto. Recebíveis: saldo em aberto com vencimento anterior a 01/09/2026. Meta ilustrativa: R$ 6.000. Abra uma análise para explorar e editar.",
		salesModel: "Vendas · exemplo", salesAbout: "Dados fictícios. Uma linha por pedido; indicadores incluem apenas status paid. Total de vendas pagas, sem deduzir custos ou impostos; não representa lucro.",
		receivablesModel: "Recebíveis · exemplo", receivableAbout: "Dados fictícios em 01/09/2026. Uma linha por título; balance é o saldo após pagamentos parciais. Atraso inclui apenas saldo positivo e vencimento anterior à data de referência.",
		goal:        "Meta de vendas · agosto de 2026",
		sales:       kit.Labels{Count: "Pedidos pagos", Sum: "Vendas pagas", Avg: "Ticket médio", KPIs: "Vendas · agosto de 2026", Trend: "Vendas pagas · junho a agosto", Breakdown: "Vendas por vendedor · agosto"},
		receivables: kit.Labels{Count: "Títulos em atraso", Sum: "Saldo em atraso", Avg: "Saldo médio por título", KPIs: "Recebíveis em atraso · 01/09/2026", Breakdown: "Saldo em atraso por cliente · 01/09/2026"},
	},
	"es": {
		source: "Pequeña empresa · datos ficticios", dashboard: "Mi empresa · ejemplo",
		about:      "Datos ficticios en BRL. Ventas pagadas de agosto de 2026; evolución de junio a agosto. Cuentas por cobrar: saldo pendiente con vencimiento anterior al 01/09/2026. Meta ilustrativa: R$ 6.000. Abre un análisis para explorar y editar.",
		salesModel: "Ventas · ejemplo", salesAbout: "Datos ficticios. Una fila por pedido; los indicadores solo incluyen status paid. Ventas pagadas sin descontar costos ni impuestos; no representa beneficios.",
		receivablesModel: "Cuentas por cobrar · ejemplo", receivableAbout: "Datos ficticios al 01/09/2026. Una fila por factura; balance es el saldo tras pagos parciales. Solo saldo positivo y vencimiento anterior a la fecha de referencia.",
		goal:        "Meta de ventas · agosto de 2026",
		sales:       kit.Labels{Count: "Pedidos pagados", Sum: "Ventas pagadas", Avg: "Ticket medio", KPIs: "Ventas · agosto de 2026", Trend: "Ventas pagadas · junio a agosto", Breakdown: "Ventas por vendedor · agosto"},
		receivables: kit.Labels{Count: "Facturas vencidas", Sum: "Saldo vencido", Avg: "Saldo medio por factura", KPIs: "Cuentas vencidas · 01/09/2026", Breakdown: "Saldo vencido por cliente · 01/09/2026"},
	},
	"fr": {
		source: "Petite entreprise · données fictives", dashboard: "Mon entreprise · exemple",
		about:      "Données fictives en BRL. Ventes payées d’août 2026 ; évolution de juin à août. Créances : solde dû avec échéance avant le 01/09/2026. Objectif illustratif : 6 000 R$. Ouvrez une analyse pour l’explorer et la modifier.",
		salesModel: "Ventes · exemple", salesAbout: "Données fictives. Une ligne par commande ; les indicateurs ne comptent que le status paid. Total des ventes payées, sans déduire les coûts ni les taxes ; ce n’est pas un bénéfice.",
		receivablesModel: "Créances · exemple", receivableAbout: "Données fictives au 01/09/2026. Une ligne par facture ; balance est le solde après les paiements partiels. Le retard ne compte que les soldes positifs échus avant la date de référence.",
		goal:        "Objectif de ventes · août 2026",
		sales:       kit.Labels{Count: "Commandes payées", Sum: "Ventes payées", Avg: "Panier moyen", KPIs: "Ventes · août 2026", Trend: "Ventes payées · juin à août", Breakdown: "Ventes par vendeur · août"},
		receivables: kit.Labels{Count: "Factures en retard", Sum: "Solde en retard", Avg: "Solde moyen par facture", KPIs: "Créances en retard · 01/09/2026", Breakdown: "Solde en retard par client · 01/09/2026"},
	},
	"en": {
		source: "Small business · fictional data", dashboard: "My business · sample",
		about:      "Fictional data in BRL. Paid sales for August 2026; trend from June to August. Receivables: outstanding balance due before 2026-09-01. Illustrative target: BRL 6,000. Open an analysis to explore and edit.",
		salesModel: "Sales · sample", salesAbout: "Fictional data. One row per order; indicators only include status paid. Paid sales before costs or taxes; this is not profit.",
		receivablesModel: "Receivables · sample", receivableAbout: "Fictional snapshot on 2026-09-01. One row per invoice; balance is the amount remaining after partial payments. Overdue means positive balance and a due date before the reference date.",
		goal:        "Sales goal · August 2026",
		sales:       kit.Labels{Count: "Paid orders", Sum: "Paid sales", Avg: "Average order", KPIs: "Sales · August 2026", Trend: "Paid sales · June to August", Breakdown: "Sales by seller · August"},
		receivables: kit.Labels{Count: "Overdue invoices", Sum: "Overdue balance", Avg: "Average invoice balance", KPIs: "Overdue receivables · 2026-09-01", Breakdown: "Overdue balance by customer · 2026-09-01"},
	},
}
