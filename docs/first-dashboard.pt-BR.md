---
title: "Seu primeiro painel de vendas"
description: "Importe um CSV, confira os campos e publique um painel com números verificáveis."
lang: pt-BR
---

# Seu primeiro painel de vendas

[Assista à gravação](media/tutorials/first-dashboard.mp4) · [Legendas em português](media/tutorials/first-dashboard.pt-BR.vtt) · [English captions](media/tutorials/first-dashboard.en.vtt). Vídeo sem áudio; os passos completos estão abaixo.

Ao terminar, você terá um painel editável com **30 pedidos pagos, R$ 14.130,00 vendidos e ticket médio de R$ 471,00**. Não é necessário escrever SQL.

Use uma instalação local de avaliação e uma conta que possa criar análises. A demo temporária permite editar seu exemplo pronto; para importar planilhas, use sua própria instalação. O tempo de instalação é separado do tempo deste percurso.

## 1. Prepare uma planilha pequena

Baixe o [CSV de vendas](../examples/sales-dashboard/sales.csv). São 36 pedidos fictícios de junho a agosto de 2026, incluindo pedidos pagos, pendentes e cancelados. Cada linha representa um pedido. Os valores já estão em reais; não há conversão de moeda.

Na sua instalação, abra **Primeiros passos → Enviar uma planilha: Excel, ODS ou CSV**. Se já concluiu os primeiros passos, abra a importação em **Dados → Conexões**.

Escolha `sales.csv`. Confira na prévia:

- `order_date`: data no formato `AAAA-MM-DD`.
- `total`: número, sem símbolo de moeda.
- `seller`, `channel` e `status`: texto.
- `order_id`: identificador do pedido; preserve como texto quando houver zeros à esquerda.

Use uma tabela nova. A demonstração grava `sales`; outro nome também funciona se você selecionar essa tabela no passo seguinte. Revise antes de clicar em **Enviar**. Para XLSX, escolha a aba que contém a tabela.

## 2. Continue para o kit de vendas

Quando aparecer **Seus dados estão prontos**, escolha **Kits de negócio**. Também é possível abrir **Início → Kits de negócio** depois.

Escolha **Vendas** e confirme a tabela e conexão recém-importadas. Relacione os campos:

- **Data da venda** → `order_date`.
- **Valor da venda** → `total`.
- **Canal, vendedor ou categoria** → `seller`.
- **Filtrar por situação** → `status`.
- **Situação que será incluída** → `paid`, exatamente como está no CSV.
- **Moeda dos valores** → `BRL`.

Dê o nome **Vendas da empresa** ao painel. A seleção de moeda muda a apresentação; ela não converte valores de outras moedas.

## 3. Confira a definição antes de gerar

Clique em **Validar mapeamento**. Leia quais linhas entram em cada indicador e depois escolha **Criar dashboard editável**.

O kit considera todo o histórico importado. Confira **30 pedidos**, **R$ 14.130,00** vendidos e **R$ 471,00** de ticket médio. No gráfico mensal, agosto deve somar **R$ 5.060,00**. O exemplo resumido do site começa em agosto; por isso seu número principal difere do total de três meses.

Pedidos pendentes e cancelados devem ficar de fora. Se o resultado não bater, volte ao mapeamento e confira a situação incluída, a coluna de valor e a tabela selecionada. Não ajuste o indicador apenas para fazê-lo coincidir com um número esperado.

## 4. Publique uma versão

O kit abre o editor do dashboard. Cada análise continua editável. Confira os resultados e clique em **Publicar**; revise a confirmação e publique a versão.

Publicar o layout e dar acesso externo são ações diferentes. O painel continua no seu espaço de trabalho até você configurar compartilhamento, permissões ou integração. A data de publicação também não é a data de atualização dos dados.

## 5. Volte ao painel e repita com seus dados

Reabra pela biblioteca de dashboards ou pelos recentes da página inicial. Confira a leitura no celular. Quando usar uma planilha recorrente, revise a substituição da tabela existente para preservar as análises; não crie uma conexão nova a cada atualização.

Para seus próprios dados, defina primeiro o que uma linha representa. Se cada pedido tiver várias linhas de produtos, consolide os pedidos antes de usar quantidade e ticket médio. Valor vendido não é lucro: este exemplo não deduz custos, impostos, devoluções ou descontos fora da coluna `total`.

Se a data não aparecer no mapeamento, confira o tipo importado. Se um valor monetário estiver como texto, normalize separadores decimais e revise a prévia. Se a importação terminou e a próxima ação falhou, os dados podem já estar disponíveis: procure a tabela antes de reenviar.

Referências: [kits de negócio](business-kits.md), [planilhas recorrentes](spreadsheet-imports.md), [instalação](self-hosting.md) e [demo temporária](public-demo.md).
