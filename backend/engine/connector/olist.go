package connector

import (
	"context"
	"net/url"
	"time"
)

const (
	olistAPI   = "https://api.tiny.com.br/public-api/v3"
	olistLogin = "https://accounts.tiny.com.br/realms/tiny/protocol/openid-connect"
)

// olist is the ERP that was called Tiny.
var olist = &lister{
	spec: Spec{
		Name: "olist", Title: "Olist ERP (Tiny)", Category: Sales, Version: "v3", Docs: "https://api-docs.erp.olist.com/",
		Auth: Auth{OAuth: &OAuth{
			App: "olist", Authorize: olistLogin + "/auth", Token: olistLogin + "/token", Scopes: []string{"openid"},
			Lasts: 24 * time.Hour, // the way to renew ends in a day, and each one gives another
		}},
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 1,
	},
	who: func(ctx context.Context, s *Session) (*Identity, error) {
		account, err := s.Ask(ctx, olistCall(s, "/info"))
		if err != nil {
			return nil, err
		}

		return &Identity{ID: plain(At(account, "cpfCnpj")), Name: plain(At(account, "razaoSocial"))}, nil
	},
	accounts: func(ctx context.Context, s *Session) ([]Account, error) {
		account, err := s.Ask(ctx, olistCall(s, "/info"))
		if err != nil {
			return nil, err
		}

		return []Account{{ID: plain(At(account, "cpfCnpj")), Name: plain(At(account, "razaoSocial")), Currency: "BRL", Timezone: zones["BR"]}}, nil
	},
	feeds: []feed{{
		Table: Table{Name: "orders", Mode: Window, Date: "date", Key: []string{"order_id"}, Again: 90, History: 730, Part: 30, Columns: []Column{
			{Name: "date", Type: Date, From: "dataCriacao"}, {Name: "order_id", Type: Text, From: "id"}, {Name: "order_number", Type: Text, From: "numeroPedido"},
			{Name: "status", Type: Text}, {Name: "total", Type: Number, Money: true, From: "valor"},
			{Name: "sales_channel", Type: Text, From: "ecommerce.nome"}, {Name: "seller", Type: Text, From: "vendedor.nome"},
			{Name: "customer_id", Type: Text, From: "cliente.id"}, {Name: "city", Type: Text, From: "cliente.endereco.municipio"}, {Name: "region", Type: Text, From: "cliente.endereco.uf"},
			{Name: "customer_name", Type: Text, From: "cliente.nome", Personal: true}, {Name: "customer_email", Type: Text, From: "cliente.email", Personal: true},
			{Name: "customer_phone", Type: Text, From: "cliente.celular", Personal: true}, {Name: "customer_document", Type: Text, From: "cliente.cpfCnpj", Personal: true},
		}},
		calls: olistDays("/pedidos"), records: "itens", paging: olistPages,
		made: values{"status": named("situacao", map[string]string{
			"8": "Dados incompletos", "0": "Aberta", "3": "Aprovada", "4": "Preparando envio", "1": "Faturada", "7": "Pronto para envio",
			"5": "Enviada", "6": "Entregue", "10": "Em devolução", "2": "Cancelada", "9": "Não entregue",
		})},
	}, {
		Table: Table{Name: "invoices", Mode: Window, Date: "date", Key: []string{"invoice_id"}, Again: 90, History: 730, Part: 30, Columns: []Column{
			{Name: "date", Type: Date, From: "dataEmissao"}, {Name: "invoice_id", Type: Text, From: "id"}, {Name: "invoice_number", Type: Text, From: "numero"},
			{Name: "invoice_type", Type: Text}, {Name: "status", Type: Text}, {Name: "total", Type: Number, Money: true, From: "valor"},
			{Name: "subtotal", Type: Number, Money: true, From: "valorProdutos"}, {Name: "shipping", Type: Number, Money: true, From: "valorFrete"},
			{Name: "seller", Type: Text, From: "vendedor.nome"}, {Name: "customer_id", Type: Text, From: "cliente.id"},
			{Name: "customer_name", Type: Text, From: "cliente.nome", Personal: true}, {Name: "customer_document", Type: Text, From: "cliente.cpfCnpj", Personal: true},
		}},
		calls: olistDays("/notas"), records: "itens", paging: olistPages,
		made: values{
			"invoice_type": named("tipo", map[string]string{"E": "Entrada", "S": "Saída"}),
			"status": named("situacao", map[string]string{
				"1": "Pendente", "2": "Emitida", "3": "Cancelada", "4": "Enviada, aguardando recibo", "5": "Rejeitada", "6": "Autorizada",
				"7": "DANFE emitida", "8": "Registrada", "9": "Enviada, aguardando protocolo", "10": "Denegada",
			}),
		},
	}, {
		Table: Table{Name: "products", Mode: Whole, Key: []string{"product_id"}, Columns: []Column{
			{Name: "product_id", Type: Text, From: "id"}, {Name: "product", Type: Text, From: "descricao"}, {Name: "sku", Type: Text}, {Name: "category", Type: Text, From: "categoria.nome"},
			{Name: "status", Type: Text}, {Name: "price", Type: Number, Money: true, From: "precos.preco"}, {Name: "sale_price", Type: Number, Money: true, From: "precos.precoPromocional"},
			{Name: "cost", Type: Number, Money: true, From: "precos.precoCusto"}, {Name: "created_at", Type: Moment, From: "dataCriacao"}, {Name: "updated_at", Type: Moment, From: "dataAlteracao"},
		}},
		calls: ask(olistCall, "/produtos", "", "", nil), records: "itens", paging: olistPages,
		made: values{"status": named("situacao", map[string]string{"A": "Ativo", "I": "Inativo", "E": "Excluído"})},
	}, {
		Table: Table{Name: "customers", Mode: Whole, Key: []string{"customer_id"}, Columns: []Column{
			{Name: "customer_id", Type: Text, From: "id"}, {Name: "created_at", Type: Moment, From: "dataCriacao"}, {Name: "updated_at", Type: Moment, From: "dataAtualizacao"},
			{Name: "city", Type: Text, From: "endereco.municipio"}, {Name: "region", Type: Text, From: "endereco.uf"},
			{Name: "customer_name", Type: Text, From: "nome", Personal: true}, {Name: "customer_email", Type: Text, From: "email", Personal: true},
			{Name: "customer_phone", Type: Text, From: "celular", Personal: true}, {Name: "customer_document", Type: Text, From: "cpfCnpj", Personal: true},
		}},
		calls: ask(olistCall, "/contatos", "", "", url.Values{"orderBy": {"asc"}}), records: "itens", paging: olistPages,
	}},
}

var olistPages = Paging{Kind: ByOffset, Param: "offset", SizeParam: "limit", Size: 100, Count: "paginacao.total"}

func olistCall(s *Session, path string) *Call {
	return &Call{URL: s.Base(olistAPI) + path, Sign: s.Bearer}
}

// olistDays asks by the day of each one. The filter by change takes a day too, but nobody says
// whether it means that day or from then on.
func olistDays(path string) func(*Session, *Request) []*Call {
	return func(s *Session, r *Request) []*Call {
		call := olistCall(s, path)
		call.Query = url.Values{"dataInicial": {Day(r.Since)}, "dataFinal": {Day(r.Until.AddDate(0, 0, -1))}, "orderBy": {"asc"}}

		return []*Call{call}
	}
}
