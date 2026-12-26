---
title: "Relatórios para dois clientes no seu sistema"
description: "Compare dados isolados e execute o exemplo completo de backend e React."
lang: pt-BR
---

# Relatórios para dois clientes no seu sistema

[Assista à gravação](media/tutorials/customer-embed.mp4) · [Legendas em português](media/tutorials/customer-embed.pt-BR.vtt) · [English captions](media/tutorials/customer-embed.en.vtt). Vídeo sem áudio; os passos completos estão abaixo.

Este percurso termina com um portal local em React mostrando **200 para o cliente A e 100 para o cliente B**. A aplicação de exemplo autentica sessões de demonstração no backend e solicita tokens curtos ao mad-dash.

Você precisa de uma instalação de avaliação, acesso de editor ou administrador, Node.js 22.12 ou posterior e um painel publicado. A demo pública temporária não permite integração externa; use uma instalação própria. A gravação começa com o painel abaixo já preparado, compara os clientes e abre o portal.

## 1. Prepare um caso que possa conferir

Importe o [CSV de clientes](../examples/customer-portal/fixtures/customer-sales.csv) para uma tabela nova chamada `customer_sales`. As seis linhas são fictícias. Use texto para `customer_id` e `status`, data para `order_date` e número para `total`.

Crie uma análise SQL usando essa conexão:

```sql
SELECT customer_id AS customer, SUM(total) AS paid_sales
FROM customer_sales
WHERE customer_id = :customer AND status = 'paid'
GROUP BY customer_id
```

Declare `customer` como parâmetro de texto da análise. Adicione-a a um dashboard chamado **Customer sales** e publique. O parâmetro precisa participar da condição de cada consulta; apenas declará-lo não restringe nenhuma linha.

A resposta correta para `customer-a` é **200**; para `customer-b`, **100**. O pedido cancelado de 900 e o pendente de 700 ficam de fora. Esse exemplo tem uma análise; em um dashboard maior, confira todas elas e os modelos usados por elas.

## 2. Compare duas sessões reais

Abra **Configurações → Integrações → Integre ao seu produto**. Escolha o dashboard publicado e o parâmetro `customer`.

Preencha Cliente A com `customer-a` e Cliente B com `customer-b`. Inicie a comparação. Confirme os totais e que nenhum cliente aparece no painel do outro. A comparação cria dois tokens independentes com valores travados. Um filtro visual aberto ao usuário não fornece essa garantia.

Escolha tema, cor e idioma. Se mudar a publicação depois da revisão, atualize a seleção e compare novamente. Para encerrar a prévia, use **Encerrar comparação**.

## 3. Baixe e configure o portal

Abra a opção de exemplo completo de backend e React e baixe o starter. Extraia o arquivo em uma pasta de avaliação. O pacote contém o SDK, os dois aplicativos, testes e `config.json` com o dashboard, parâmetro, clientes e aparência selecionados. Ele não inclui sua credencial do Studio.

Na configuração do frontend do mad-dash, autorize a origem local `http://127.0.0.1:4000` para o embed. Inclua também a origem do Studio se quiser usar as prévias ali. Reconstrua ou reinicie esse frontend depois da alteração. A [referência de embedding](embedding.md) explica `VITE_EMBED_ALLOWED_ORIGINS` e as origens da API.

No diretório extraído, copie `.env.example` para `.env`. Configure `MAD_DASH_API_TOKEN` com um PAT de editor/administrador que possa acessar o conteúdo publicado. Essa é uma configuração de servidor: não a coloque em `config.json`, no navegador ou em variável com prefixo `VITE_`.

Se a API tiver endereço diferente do `baseUrl` do Studio, configure também `MAD_DASH_API_URL` no backend. Em uma instalação com login por senha, uma chamada de servidor a `POST /api/v1/auth/login`, com `email` e `password`, devolve o PAT em `data.token`. Esse token é uma [sessão](accounts.md#sessions): termina após uma semana sem uso e trinta dias depois da entrada. Use uma conta de avaliação autorizada e guarde somente o token no `.env`; não grave a senha nem a resposta no vídeo. As [rotas de autenticação](../backend/routes/api.go) mostram esse contrato.

Execute:

```sh
npm ci
npm test
npm run build
npm run server
```

Em outro terminal, no mesmo diretório:

```sh
npm run dev
```

Abra `http://127.0.0.1:4000`. O backend usa a porta 4001; deixe ambas livres.

## 4. Confira o portal

Entre como cliente A e confira **200**. Saia, entre como B e confira **100**. Repita após recarregar para exercitar as respostas em cache. Tente alterar parâmetros no navegador: isso não pode substituir o valor de cliente travado pelo backend.

Sair encerra a sessão do portal e remove o iframe. Tokens já emitidos podem continuar válidos por até cinco minutos; uma integração real pode registrar e revogar seus JTIs para encerrar a delegação antes disso. O teste do broker verifica que entradas do corpo da requisição não escolhem cliente, dashboard ou permissões.

## 5. Adapte à autenticação do seu produto

Os botões A/B são uma demonstração local sem senha. Não os exponha como login de produção. Reutilize `mintCustomerToken` de `broker.mjs` depois de autenticar o usuário e verificar sua relação com o cliente. Obtenha o identificador na sessão ou no banco do servidor, nunca em um campo livre da requisição.

O React pede uma sessão de embed ao seu backend; o SDK recebe o token em memória e cuida da renovação. Ao trocar o cliente autenticado, remonte o componente para descartar o token anterior.

Verifique todas as análises, consultas base, exportações e cache com respostas conhecidas antes de usar dados reais. O relatório de cobertura ajuda a encontrar parâmetros ausentes; ele não prova sozinho a semântica de qualquer SQL.

Para repetir em outra organização, use um [pacote de soluções](solution-packages.md), selecione as conexões de destino e revise as alterações antes de aplicar. Servidor e SDK possuem arquivos de licença no repositório e no starter; consulte-os ao avaliar a integração.

Referências: [central de integração](integration-center.md), [embedding](embedding.md) e [permissões do Studio](studio-row-security.md).
