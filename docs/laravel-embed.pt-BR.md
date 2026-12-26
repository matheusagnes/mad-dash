---
title: "Dashboards para clientes em Laravel e React"
description: "Use a sessão autenticada do ERP para abrir um dashboard restrito ao cliente, com um exemplo Laravel pronto para adaptar."
lang: pt-BR
---

# Dashboards para clientes em Laravel e React

Use o login existente para abrir o dashboard do cliente dentro do ERP. O Laravel
escolhe a conta e solicita o token temporário; o React exibe o relatório. O resultado
a conferir é **200 para o cliente A e 100 para o cliente B**, usando o CSV fictício
de seis linhas do [guia para dois clientes](customer-embed.pt-BR.md).

## Prepare um relatório publicado

Complete as etapas 1 e 2 daquele guia: importe o CSV, crie a análise SQL com
`WHERE customer_id = :customer AND status = 'paid'`, declare o parâmetro de texto,
publique o dashboard e compare os dois clientes na central de integração.
Todas as análises precisam usar o parâmetro travado para filtrar as linhas.

Use uma instalação de avaliação própria. A demonstração pública temporária
desabilita integração externa. O [portal React/Node](customer-embed.pt-BR.md)
continua sendo a opção executável independente; os arquivos Laravel entram em uma
aplicação que já possui autenticação.

## Adicione o endpoint Laravel

Baixe os [arquivos de integração Laravel e React](../examples/laravel-embed/README.md).
O pacote contém controller, serviço de tokens, configuração, rota web, componente
React, testes e instruções completas. Foi verificado com Laravel 13 / PHP 8.4;
adapte explicitamente o modelo de contas e permissões do ERP conforme o README.

- Copie serviço, controller e configuração. Mescle a rota em `routes/web.php`.
- Crie uma chave com o papel **Edição** em **Configurações → Integrações → Chaves
  de API**.
- Defina `MAD_DASH_API_URL`, `MAD_DASH_API_KEY`, `MAD_DASH_DASHBOARD` e
  `MAD_DASH_CUSTOMER_PARAMETER` no servidor. A chave não entra em variável `VITE_`
  nem na configuração entregue ao navegador.
- Implemente `reportingAccounts()` no usuário autenticado para retornar vínculos
  atuais com acesso a relatórios. Guarde o identificador usado pelo BI no campo
  `mad_dash_customer_id` de cada conta.
- Mantenha a conta ativa na sessão autenticada como `active_account_id`.
  O controller verifica o vínculo a cada chamada. Campos da requisição não
  substituem cliente, dashboard, permissões ou modo de publicação.

O endpoint recebe um `POST /analytics/session` vazio e devolve somente token e
validade, com `Cache-Control: no-store, private`. O serviço trava o parâmetro do
cliente, usa validade de 300 segundos e fixa a versão publicada do dashboard.
Timeouts e respostas inválidas do servidor de BI retornam um erro genérico 503.

## Abra o relatório no React

Preserve autenticação e CSRF das rotas web do Laravel. Adicione a meta tag CSRF
do Blade indicada no README; o componente envia esse valor com os cookies da
mesma origem. Use o SDK do starter de integração ou do repositório e passe apenas
a origem pública do Studio e o ULID do dashboard nas props.

Permita a origem do ERP em `VITE_EMBED_ALLOWED_ORIGINS` no frontend do mad-dash
e faça o rebuild. Inclua a origem do Studio para as prévias. O exemplo pressupõe
React e Laravel na mesma origem; autenticação SPA entre origens exige configuração
própria.

Ao trocar de conta, desmonte o relatório anterior, confirme a troca no servidor e
monte um componente novo com uma chave por usuário e conta. Desmonte também no
logout. Tokens já emitidos podem valer por até cinco minutos; revogação imediata
exige registrar e revogar seus JTIs separadamente.

## Confira antes de usar dados reais

Execute os testes incluídos com uma base de testes isolada. Eles exercitam o
controller real com HTTP externo simulado, incluindo campos adulterados e vínculos
revogados. Depois use sessões reais de A e B: confira 200 e 100, recarregue, tente
trocar o filtro no navegador, revogue um vínculo e confirme que novos tokens são
recusados. Teste também o CSRF e o logout reais do ERP.

Para repetir em outro ambiente de cliente, use [pacotes de solução](solution-packages.md).
Para definir indicadores e organizar a implantação, veja [o guia de dashboard para ERP](erp-dashboard.pt-BR.md).

Referências de implementação: [cliente HTTP](https://laravel.com/docs/13.x/http-client),
[proteção CSRF](https://laravel.com/docs/13.x/csrf) e
[filtros de relacionamentos](https://laravel.com/docs/13.x/eloquent-relationships)
do Laravel, além do [contrato de embedding](embedding.md) do mad-dash.
