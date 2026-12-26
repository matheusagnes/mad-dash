package seeders

import (
	"context"
	_ "embed"

	laravel "go.laravel.com"

	"app/engine/rollup"
	"app/outside"
)

//go:embed showcase.mad-dash.json
var showcaseContent []byte

// showcase is the dashboard to show the product with. It has something of everything.
func showcase(ctx context.Context) error {
	if err := laravel.CallSeeder(ctx, "demo"); err != nil {
		return err
	}
	ctx, err := enter(ctx)
	if err != nil {
		return err
	}
	published, err := install(ctx, showcaseContent, sales)
	if err != nil || len(published) == 0 {
		return err
	}
	board := published[0]
	if err := explain(ctx, board, "Marcos do negócio", "Eventos que explicam as curvas deste dashboard.", []event{
		{6, 1, "Nova tabela de preços", "Reajuste médio de 8% na linha principal."},
		{3, 10, "Campanha de fim de trimestre", "Duas semanas de frete grátis acima de R$ 300."},
	}); err != nil {
		return err
	}
	if err := precompute(ctx, "Vendas (executivo)", "Receita por país e mês", rollup.Definition{
		Dimensions: []string{"country"}, Time: &rollup.Time{Field: "order_date", Grain: "month"}, Metrics: []string{"revenue", "orders"},
	}); err != nil {
		return err
	}
	if err := recommend(ctx, board, "Números conferidos com o fechamento contábil."); err != nil {
		return err
	}
	document, err := outside.Published(ctx, board)
	if err != nil {
		return err
	}
	_, _, err = outside.Publicize(ctx, document, outside.LinkTerms{Downloads: new(true)})

	return err
}
