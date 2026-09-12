---
title: "Entregue um dashboard útil dentro do ERP"
description: "Defina vendas pagas e recebíveis, confira os números e repita a configuração no próximo cliente."
lang: pt-BR
---

# Entregue um dashboard útil dentro do ERP

Comece por uma pergunta recorrente do cliente: **quanto vendemos, quem contribuiu
e quanto ainda falta receber?** Este guia conecta preparação, kits de negócio,
acesso por cliente e implantação. Use o [exemplo de vendas](first-dashboard.pt-BR.md)
para avaliar o fluxo antes de conectar a base de um cliente.

## Combine a resposta antes de montar o gráfico

Use uma linha por pedido nas vendas e uma por título nos recebíveis. Se o ERP
exporta itens de pedidos, consolide-os antes; do contrário, a quantidade de vendas
e a média ficam incorretas. Registre a data, o valor e os status de cada indicador.

- **Vendas pagas:** use o valor escolhido e inclua exatamente o status combinado.
  O valor não desconta devoluções, impostos ou custos automaticamente.
- **Ticket médio:** média dos valores não nulos dos pedidos após os filtros.
  Valores ausentes não entram na contagem usada para calcular a média.
- **Saldo a receber:** saldo restante do título após pagamentos parciais.
  O kit de recebíveis inclui saldos positivos. Para chamar o resultado de vencido,
  aplique e documente também um corte por vencimento; o kit não presume essa data.
- **Meta:** escolha período e valor explícitos. A meta fixa de agosto de 2026 do
  exemplo é ilustrativa, não uma recomendação para o negócio.

Descreva a origem dos dados com um nome compreensível para o leitor. Kits novos
mostram as explicações antes da criação; revise os textos se alterar os cálculos.

## Monte e confira o primeiro dashboard

Importe o [CSV fictício de vendas](../examples/sales-dashboard/sales.csv) ou conecte
uma fonte autorizada de leitura do banco. Em **Kits de negócio**, escolha Vendas,
mapeie data/valor/vendedor/status e inclua `paid` neste exemplo. Escolha BRL
explicitamente. Valide, leia os cartões propostos e crie o rascunho editável.

Sem adicionar um filtro de data, as vendas pagas do arquivo somam **R$ 14.130**.
Com o filtro de agosto de 2026, são **R$ 5.060 em 10 pedidos**, com média de
**R$ 506**. O [guia do primeiro dashboard](first-dashboard.pt-BR.md) traz os passos
reproduzíveis. A escolha da moeda formata os valores; não faz conversão cambial.

Nos dados do cliente, compare ao menos um período e um vendedor com o relatório
de origem do ERP. Investigue diferenças de granularidade, data, status e valores
ausentes antes de publicar. Publique depois de conferir o caso escolhido.

## Escolha a separação entre clientes

Se cada cliente tem seu próprio banco, crie a organização e a fonte adequadas e
reaplique um [pacote de solução](solution-packages.md). Mapeie as conexões de destino
e revise dependências antes de aplicar. Reutilizar o pacote não copia credenciais
nem configura o acesso do cliente automaticamente.

Para relatórios incorporados sobre tabelas compartilhadas, use um parâmetro que
participe de todas as consultas e trave-o no token emitido pelo backend autenticado
do ERP. Siga o [guia React para dois clientes](customer-embed.pt-BR.md) ou a
[integração Laravel](laravel-embed.pt-BR.md). O arquivo de seis linhas da integração
tem outro propósito e outros totais: **200 para A e 100 para B**.

Permissões da organização, regras de linhas do Studio e parâmetros travados do
embed são controles distintos. Aplique o controle correspondente à forma de acesso
do cliente; esconder um filtro visual não restringe os dados por si só.

## Entregue um resultado pequeno e repetível

Peça ao leitor para encontrar as vendas pagas, mudar o período e explicar um
indicador usando **Sobre esta análise**. Registre onde ele precisou de ajuda.
Reaplique o pacote em um segundo ambiente de teste e confira os dois resultados.

Configure apenas [alertas ou entregas](notifications.md) úteis e confira a primeira
entrega. O [monitoramento operacional delegado](operational-monitoring.md) ajuda a
equipe a consultar problemas de conexão, atualização e entrega nos ambientes
autorizados. Combine quem corrige os indicadores e cuida de atualizações e backups.
Este guia prepara o fluxo; não substitui um teste de usabilidade nem uma implantação
pública.
