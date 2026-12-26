# Backend em Laravel Go: estado atual e plano da reescrita

Data: 25/12/2026. Base: commit `26c7d98`. Tudo marcado como **medido** foi executado nesta data;
o resto é leitura de código ou de documentação.

O PHP já foi apagado, e o que este plano chama de `backend-go/` é hoje `backend/`. Onde ele diz
`backend/`, fala do PHP.

## 1. Resumo

- O backend tem 82 mil linhas de PHP e está saudável: 2.553 testes passam, nenhum falha. O CI está
  vermelho desde 12/09 por causa do e2e; as causas foram corrigidas em 25/12 (seção 2.3).
- A reescrita é viável. Um protótipo em Go leu o mesmo banco, o mesmo token de login e as mesmas
  senhas cifradas do PHP, e devolveu JSON igual em uma rota real (seção 4).
- O Laravel Go cobre bem a borda (HTTP, filas, agenda, models, IA). Não cobre o coração do produto:
  o compilador de SQL para 7 bancos precisa ser nosso.
- O maior risco é a idade do framework: beta, 5 versões entre 02/12 e 22/12/2026, quase todas com
  quebra de API. A resposta do plano é manter os motores em pacotes Go puros, sem importar o
  framework.
- **O destino é só Go.** O produto está em desenvolvimento e ninguém o usa ainda: não há atualização,
  dado antigo nem configuração antiga para preservar. O PHP serve só para comparar respostas e para
  atender, no desenvolvimento, as rotas que faltam. No fim, `backend/` é apagado (GO-082).

## 2. Estado atual

### 2.1 Tamanho

| Parte | Medida |
|---|---|
| `backend/app` | 557 arquivos, 82.107 linhas |
| `backend/tests` | 184 arquivos de teste, 53.449 linhas |
| Rotas | 258 |
| Tabelas do banco | 63 |
| Códigos de erro da API | 56 |
| `frontend/src` | 112.412 linhas |

### 2.2 Backend por módulo

| Módulo | Arquivos | Linhas | Peso na reescrita |
|---|---|---|---|
| Camada semântica | 64 | 9.077 | Reescrever: usa por dentro o query builder do Laravel PHP |
| Controllers | 84 | 9.635 | Portar, mecânico |
| Widgets, blocos e pivô | 15 | 6.104 | Portar com comparação de resultado |
| Browse, X-ray, metadados, onboarding, kits, demo | 21 | 5.820 | Portar |
| Conectores e transportes | 34 | 5.791 | Reescrever com drivers Go nativos |
| Governança, linhagem, lixeira, coleções, pacotes, uploads | 24 | 5.370 | Portar |
| Notificações, e-mail, jobs | 33 | 5.357 | Portar |
| Models | 53 | 4.538 | Reescrever: não há global scope nem soft delete automático |
| Login, SSO (OIDC/SAML), SCIM | 22 | 4.340 | Portar com revisão de segurança |
| Materialização e cache | 16 | 4.187 | Portar; parte pode ser trocada pelo data lake |
| Assistente (IA) | 41 | 3.604 | Reescrever sobre o AI SDK do Laravel Go |
| Observabilidade, operação, uso | 23 | 3.311 | Portar; buffers precisam aceitar concorrência |
| Dashboards, embed, link público | 16 | 2.883 | Portar |
| Núcleo HTTP, tenancy, erros, logs | 33 | 2.731 | Reescrever primeiro |
| Execução de consulta | 10 | 2.427 | Portar com comparação de resultado |
| MCP | 36 | 2.317 | Reescrever sobre o SDK oficial de MCP para Go |
| Acesso por linha e grupo | 13 | 1.851 | Portar com revisão de segurança |
| Comandos | 16 | 1.643 | Portar |
| Linhas do tempo | 3 | 1.121 | Portar |

### 2.3 Testes (medido)

| Suíte | Resultado |
|---|---|
| PHPUnit | 2.571 testes, 2.553 ok, 18 pulados, código de saída 0, 48 s |
| Vitest | 1.832 ok, 211 arquivos |
| `tsc -b` | sem erro |
| Playwright (e2e), antes das correções | Vermelho: 23 de 74 falhavam aqui, 19 no CI |
| Playwright (e2e), depois | 55 de 55 na suíte padrão e 16 de 16 na isolada |

Os 18 pulados do PHPUnit pedem banco real (MySQL, Postgres, ClickHouse, BigQuery, Snowflake), Linux ou
uma variável de benchmark.

O e2e falhava por cinco motivos, todos corrigidos em 25/12/2026:

1. **19 testes no lugar errado.** Eles pedem outra base de dados (usuário `monitor-owner`), mas a config
   padrão também os incluía. Agora 16 rodam em `npm run test:e2e:isolated`, que sobe o próprio backend, e
   também no CI. Os 3 que controlam um contêiner Docker continuam manuais.
2. **`database is locked`.** Com o app em SQLite e pedidos simultâneos, o contador de limite de uso
   disputa a trava do banco e o widget respondia 500: 25 de 80 pedidos com 6 simultâneos. Resolvido com
   `busy_timeout` e transação `IMMEDIATE` em `backend/config/database.php`, com teste de concorrência. O
   compose de produção usa Postgres.
3. **Foco do teclado voltava ao menu** depois de navegar por ele, em cerca de 1 a cada 6 vezes. Defeito do
   produto, corrigido em `frontend/src/app/layouts/RouteFocus.tsx`.
4. **Teste apertava a seta antes de o resultado carregar** no leitor expandido. Defeito do teste.
5. **Contraste medido durante a animação de fechar o menu**, em 1 a cada 36 vezes. Defeito do teste; seis
   arquivos agora esperam o menu sumir.

Depois disso, três rodadas completas seguidas passaram, sem repetição automática.

### 2.4 Pontos que a reescrita melhora de verdade

- Cada consulta abre e fecha uma conexão com o banco do cliente, e um túnel SSH quando há túnel
  (`backend/app/Services/DatabaseManager/QueryRunner.php:39`). Em Go o processo fica vivo:
  um pool por fonte e um túnel compartilhado.
- O túnel chama os binários `ssh` e `sshpass`. Em Go vira biblioteca (`golang.org/x/crypto/ssh`).
- A imagem hoje leva PHP, FrankenPHP e extensões. O esqueleto do Laravel Go compila em um binário de
  50 MB (medido, sem redução de símbolos).
- Um dashboard pode montar seus widgets em paralelo dentro de um único pedido.

Linha de base do PHP (`bench/run.sh`, imagem de produção com 4 CPUs, Postgres, dashboard de 12 widgets;
terceira de três medições, todas em `docs/verification/backend-baseline-2026-12-25.json`):

| Medida | PHP hoje |
|---|---|
| Abrir o dashboard, tabela de mil linhas (metade das vezes / 95%) | 130 ms / 233 ms |
| Abrir o dashboard, tabela de 1 milhão de linhas | 231 ms / 365 ms |
| Abrir o dashboard com tudo em cache | 84 ms / 99 ms |
| Conexões abertas no banco do cliente por abertura | 12, uma por widget |
| 20 pessoas abrindo ao mesmo tempo | 10,5 dashboards por segundo; 1,9 s cada |
| Memória do web, da fila e da agenda, parados | 50 + 36 + 35 MiB |
| Partida até responder | 0,5 s |
| Imagem | 464 MB |

O que dá para ganhar está no custo fixo de cada pedido, que aparece com muita gente ao mesmo tempo, e nas
conexões. O tempo de consulta no banco do cliente não muda com a linguagem.

## 3. Laravel Go: o que serve e o que falta

Versão analisada: `go.laravel.com` v0.5.0 (22/12/2026), MIT, Go 1.27 (a máquina tem 1.27.3).

| Necessidade do mad-dash | Laravel Go v0.5.0 | Decisão |
|---|---|---|
| Rotas, middleware, validação, erros, CORS, limite de uso | Tem | Usar |
| Prefixo `/api/v1`, handler `net/http` padrão | Tem | Usar |
| Login por token (Sanctum) | Só o gancho `auth.Via` | Guard próprio que lê `personal_access_tokens` (provado) |
| Senha bcrypt e colunas cifradas com `APP_KEY` | Compatível com o PHP | Usar (provado) |
| Banco próprio em SQLite e Postgres | Tem | Usar. MySQL e MariaDB ficam de fora: o PHP nunca conseguiu instalar neles (padrão em coluna JSON e nome de chave com 65 letras) |
| Global scope por organização | **Não tem** | Pacote `tenant`, que falha fechado (provado) |
| Soft delete automático | **Não tem** (só a coluna) | Dentro do pacote `tenant` |
| SQL para SQL Server, ClickHouse, BigQuery, Snowflake | **Não tem**: `db.Dialect` é uma lista fechada de 4 bancos | Compilador de SQL próprio |
| Filas, tentativas, lotes, agenda, trava de sobreposição | Tem | Usar |
| Fluxos duráveis | Tem | Usar em ingestão do lake e em sincronização de conectores |
| Streaming (SSE), WebSocket | Tem | Usar |
| IA: agentes, ferramentas, aprovação humana, chave por cliente | Tem | Usar; conferir OpenRouter via endpoint compatível com OpenAI |
| Servidor MCP | **Não tem** | `modelcontextprotocol/go-sdk` v1.9.1 |
| SAML e SCIM | **Não tem** | Avaliar `crewjam/saml` contra portar o validador atual |
| OIDC | Só login social | `coreos/go-oidc` v3 |
| Ler e gravar XLSX | **Não tem** | `xuri/excelize` v2 |
| Tracing OTLP | Tem | Usar, mantendo os nomes de métrica atuais |
| E-mail por SMTP | **Não tem**: só Resend, SES e log | Transporte próprio, já que SMTP é o que todo servidor de e-mail aceita |
| Ler o `.env` do PHP, enquanto os dois rodam juntos no desenvolvimento | Recusa alguns valores do PHP, como `LOG_CHANNEL=json` | Traduzir ao iniciar (`backend-go/bootstrap/environment.go`); sai com o PHP |
| Inertia | Tem | **Não usar**: o frontend React separado continua como está |

### Estabilidade

| Versão | Data | Quebra de API |
|---|---|---|
| v0.1.0 | 02/12/2026 | primeira |
| v0.2.0 | 04/12/2026 | sim |
| v0.3.0 | 08/12/2026 | sim |
| v0.4.0 | 16/12/2026 | sim (métodos renomeados) |
| v0.5.0 | 22/12/2026 | sim (assinaturas) |

A própria documentação avisa que versões antes da 1.0 podem quebrar API e configuração.

## 4. O que foi provado

Protótipo fora do repositório, com o banco de demonstração do mad-dash.

| Pergunta | Resultado |
|---|---|
| Go decifra senha de conexão gravada pelo PHP (`encrypted`)? | Sim |
| Go valida senha bcrypt do PHP? | Sim |
| O login feito no PHP vale no Go? | Sim, lendo o mesmo token |
| `GET /api/v1/collections` em Go devolve o mesmo JSON do PHP? | Sim, comparação do documento inteiro (permissões, contagens e favoritos fixos no protótipo) |
| Consulta sem organização no contexto vaza dado? | Não: devolve lista vazia |
| Coleção de outra organização aparece? | Não |
| Rota não portada continua no PHP, com o Go na frente? | Sim, inclusive `GET` em Go e `POST` no PHP no mesmo caminho |
| O frontend atual funciona passando pelo Go? | 54 de 55 testes de navegador. O que falhou é atalho do protótipo (organização e permissões simplificadas em `/collections`); com essa rota no PHP, ele passa |
| O SQL do query builder sai igual ao do PHP? | Sim em MySQL; em Postgres muda só o marcador (`$1` no lugar de `?`). Uma consulta testada |

O código da prova está em `laravel-go-spike/`. É referência, não base para produção.

Uma diferença que precisa de cuidado: o hash de conteúdo (`definition_hash`, `spec_hash`,
`content_hash`) é um sha1 do JSON. PHP e Go escrevem alguns valores de forma diferente: `{}` vira
`[]` no PHP, e `1e25` vira `1.0e+25`. Sem tratar isso, versões iguais pareceriam diferentes
(item GO-013).

## 5. Desenho

```
backend-go/
  engine/          Go puro. PROIBIDO importar go.laravel.com
    sqlgen/        árvore de consulta -> SQL por dialeto (7 hoje; DuckDB entra com o lake)
    semantic/      lexer, parser, métricas, joins, fan-out, escopo por linha
    transport/     drivers, pool por fonte, túnel SSH, HTTP (BigQuery, Snowflake, ClickHouse)
    guard/         só leitura: SqlGuard, WarehouseReadGuard, limites
    result/        normalização de tipos, limite de linhas
    block/         blocos de gráfico, tabela e pivô
  tenant/          única porta para tabelas com organização
  models/ handlers/ actions/ jobs/ workflows/ commands/ agents/ policies/
  mcp/             ferramentas MCP, chamando as mesmas actions dos handlers
```

Regras:

1. **Motor não conhece o framework.** Um teste de importação no CI garante. Se o Laravel Go quebrar a
   API, muda a borda, e não as cerca de 23 mil linhas de motor.
2. **Organização só pelo `context.Context`.** Nunca em variável global. No PHP cada pedido nasce
   limpo; em Go todos dividem o processo, e um global vira vazamento entre clientes.
3. **Uma ação, três portas.** Handler HTTP, ferramenta MCP e ferramenta do chat chamam a mesma função
   em `actions/`, com a mesma checagem de permissão.
4. **O contrato JSON só muda por um bom motivo.** Mantê-lo deixa o frontend como está e faz das gravações
   a prova de que o Go está certo. Onde o PHP erra, o Go faz certo: o caso entra numa lista com o motivo
   e, se o frontend lê aquilo, muda no mesmo PR.
5. **Recurso novo nasce em Go.** O PHP não recebe mais nada, salvo o que impedir a comparação.
6. **Nada de código de transição.** O que só existe porque os dois backends dividem o banco e o `.env` do
   desenvolvimento está na lista do GO-082 e sai junto com o PHP.

## 6. Plano

Esforço: P (até 1 dia de trabalho de agente), M (2 a 3), G (4 a 7), GG (mais de uma semana).

### Fase 0: rede de segurança (ainda no PHP)

Sem isso não há como saber se o Go está certo.

| ID | Item | Esforço | Pronto quando |
|---|---|---|---|
| GO-001 | **Feito em 25/12/2026.** Deixar o e2e verde: suíte isolada e trava do SQLite | P | 3 execuções seguidas verdes no `main` |
| GO-002 | **Feito em 25/12/2026.** Gravar o contrato: cada pedido dos testes de feature vira um caso com o estado do banco, o pedido e a resposta ([como funciona](../api-contract.md)) | M | 255 de 255 rotas com sucesso e erro no CI; 3.481 casos, cerca de 95% reproduzidos só com o arquivo |
| GO-003 | **Feito em 25/12/2026.** Gravar entrada e saída do motor: SQL nos 7 dialetos, blocos, pivô, validação, guardas e hash canônico ([como funciona](../engine-reference.md)) | M | 10.397 casos em 47 funções, todos reproduzidos só com o arquivo; 435 consultas compiladas para os 7 bancos |
| GO-004 | **Feito em 25/12/2026.** Medir a linha de base: tempo de dashboard, conexões abertas, memória, partida | P | Três medições em `docs/verification/`; `bench/run.sh <imagem>` repete com qualquer backend |

### Fase 1: fundação em Go

| ID | Item | Esforço | Pronto quando |
|---|---|---|---|
| GO-010 | **Feito em 25/12/2026.** Criar `backend-go/` com as skills oficiais, sem Inertia; CI com `go test -race`, `go vet` e regra de importação | P | CI verde |
| GO-011 | **Feito em 25/12/2026.** Go na frente, PHP atrás para rota não portada (só dev e CI): `MD_GO_FRONT=1 ./dev.sh` | P | As duas suítes de navegador passam pelo Go com zero rota portada, e rodam assim no CI |
| GO-012 | **Feito em 25/12/2026.** Pacote `tenant`: sem organização no contexto a consulta para com erro, em vez de ler tudo como no PHP; um teste lê o código e barra outro caminho até tabela com organização | M | Teste de vazamento por HTTP nas rotas portadas. Os 73 usos de `withoutGlobalScope` são revisados na portagem de cada um: em Go viram `tenant.Unscoped` com o motivo escrito |
| GO-013 | **Feito em 25/12/2026.** JSON canônico e hash iguais aos do PHP (`backend-go/engine/phpjson`) | P | Os 5.658 casos gravados batem, e 99,4% de 200 mil documentos aleatórios; o resto só tem chaves como `9`, `10` e `10+`, em que a ordem do PHP é circular |
| GO-014 | **Feito em 25/12/2026.** Envelope de erro, 56 códigos, validação com os nomes de regra do PHP, papéis, tokens, cadastro, login, organizações, membros, grupos, `/health` e o executor que compara cada rota portada com o PHP | M | 101 casos gravados iguais em resposta, cabeçalhos e linhas do banco, em SQLite e PostgreSQL; token emitido por um vale no outro |
| GO-016 | **Feito em 25/12/2026.** Convites, envio por SMTP (`backend-go/smtp`), fila em tabelas próprias, `/ready` e `MD_TRUSTED_PROXIES` | M | 149 casos gravados iguais em 23 rotas, em SQLite e PostgreSQL; um convite real sai da fila por um servidor SMTP com o mesmo HTML do PHP |
| GO-017 | ✅ Métricas, histórico de consultas, uso, monitoramento e a edição da organização | M | Contrato dessas rotas passa |
| GO-015 | **Feito em 25/12/2026.** Migrations: enquanto os dois dividem o banco, o Go repete, com os mesmos nomes, os comandos que cada migration do PHP executa (`backend-go/database/record-migrations.sh`) | M | Banco novo criado pelo Go é idêntico ao do PHP em SQLite e PostgreSQL, e um banco do PHP não tem nada pendente. O CI compara a cada PR |

### Fase 2: motor (o risco técnico)

| ID | Item | Esforço | Pronto quando |
|---|---|---|---|
| GO-020 | **Feito em 25/12/2026**, menos a execução em SQL Server, BigQuery e Snowflake reais. `sqlgen` com 7 dialetos: cerca de 200 perguntas dão a mesma resposta em SQLite, PostgreSQL, MySQL, MariaDB e ClickHouse | GG | SQL igual às referências do GO-003, ou mesmo resultado em banco real, com a diferença anotada |
| GO-021 | **Feito em 25/12/2026.** Expressões, métricas, joins, fan-out, fuso horário, parâmetros | GG | Todas as referências semânticas passam |
| GO-022 | **Feito em 25/12/2026**, menos a rodada em SQL Server real: o código e os testes existem (`MD_TEST_SQLSERVER`), sem servidor para rodar. Transportes: MySQL, Postgres, SQLite, SQL Server, com pool, túnel SSH em Go e descoberta do esquema | G | Consulta, cancelamento, limite de tempo e queda de conexão testados em banco real |
| GO-023 | **Feito em 25/12/2026**, menos a rodada com conta real de BigQuery e Snowflake: eles só foram testados contra servidores simulados, escritos a partir da documentação. ClickHouse roda em servidor real, no CI também | G | Mesmos testes simulados do PHP; 1 rodada com conta real de cada |
| GO-024 | **Feito em 25/12/2026.** Guardas de leitura e bloqueio de rede privada. O endereço é conferido no momento da conexão, não antes; o limite de linhas vai no próprio comando, porque em volta dele o MariaDB perde a ordem | M | Todos os casos do PHP passam, ou o Go é mais seguro, e `go test -fuzz` roda sem achar fuga |
| GO-025 | **Feito em 25/12/2026.** Normalização de tipos | M | Mesmas células que o PHP por tipo e por banco |

### Fase 3: renderização

| ID | Item | Esforço | Pronto quando |
|---|---|---|---|
| GO-030 | **Feito em 25/12/2026.** Widgets, blocos, pivô, formatos, metas. Diferenças do PHP que aparecem na tela: barra e fatia sem rótulo são desenhadas com o valor, e as colunas do pivô saem em ordem | GG | Blocos iguais às referências |
| GO-031 | **Feito em 25/12/2026.** Cache, materialização e rollups. As respostas guardadas nasceram no GO-045: a chave é a conexão e a consulta já escrita, com as linhas permitidas e a tabela que respondeu. Responde o menor resumo que serve, depois a cópia, depois a fonte. As tabelas ficam em um arquivo só delas para cada organização, que nenhuma fonte alcança; fonte com regras por linha nunca é copiada. Falta ligar `semantic.ForgetCopies` à rota que liga as regras de uma fonte, ainda no PHP; até lá, quem apaga a tabela é a varredura de cada hora, e ninguém a lê | G | Contrato passa; a cópia responde igual à fonte |
| GO-032 | **Feito em 25/12/2026**, menos a medida contra o GO-004. O navegador pede cada cartão, e os pedidos correm em paralelo; perguntas iguais dividem uma consulta, e cada fonte tem o seu limite de conexões | M | Ganho medido contra o GO-004 |
| GO-033 | **Feito em 25/12/2026**, menos em SQL Server, BigQuery e Snowflake reais, em que só o texto do SQL foi conferido. Filtro de data segue o fuso da organização, como os baldes de dia, semana e mês já seguiam. No PHP o filtro compara em UTC, e a venda das 22h cai num dia no gráfico e em outro no filtro | P | O total filtrado de um dia é igual à barra daquele dia, nos sete bancos |

Depois da fase 3, os planos de data lake e de conectores podem andar em paralelo com o resto.

### Fase 4: produto

| ID | Item | Esforço |
|---|---|---|
| GO-040 | ✅ Fontes de dados: cadastro, teste de conexão, esquema, consulta digitada, quem tem acesso | G |
| GO-045 | ✅ Modelos, prévia, valores de campo e trechos de SQL | G |
| GO-046 | ✅ Modelos como código: rotas, gravação tudo ou nada e os comandos `mad-dash:export`, `import` e `validate`. No PHP, quem não podia ver uma conexão restrita baixava os modelos dela no arquivo | M |
| GO-041 | Dashboards, rascunho, publicação, versões, coleções, governança, compartilhamento e lixeira: ✅. No PHP, depois de 30 dias na lixeira um widget sumia também do painel publicado que ainda o mostrava, e uma coleção restrita apagada de vez abria para todos o que estava nela; agora os dois ficam na lixeira enquanto estão em uso. No PHP, ler as versões e o compartilhamento de um painel não olhava se a pessoa podia ver a pasta dele, e o detalhe de uma versão mostrava o SQL dos widgets a quem só lê | G |
| GO-042 | ✅ Linhas do tempo, metadados, exploração dos dados, X-ray, kits, busca e linhagem. No PHP, a busca dizia o nome de um modelo em pasta restrita, e a linhagem mostrava a leitores o que está nos rascunhos e para quem são os tokens de embed | G |
| GO-043 | Uploads: ✅. No PHP, o envio em um passo olhava só 500 linhas para escolher o tipo das colunas, jogava fora sem avisar o que passava do cabeçalho e tirava os zeros de um código como 00123. Pacotes de solução: ✅. No PHP, guardar o painel em uma coleção ou atualizar a cópia de um modelo travava a próxima versão do pacote. Onboarding e a amostra de negócio: ✅ (o exemplo clássico não veio: o estúdio não o usa, só o seeder do PHP). Demonstração e a limpeza dela: ✅, em qualquer sistema. A resposta de uma consulta tem no máximo 64 MiB (8 na demonstração), em todos os bancos; acima disso a consulta falha e diz o que fazer. Seeders `demo`, `showcase` e `enterprise` em Go: ✅, os dois primeiros usados pelo `dev.sh` e pelo e2e do CI. No PHP, o portal do cliente do `enterprise` somava todos os clientes quando ninguém escolhia um | G |
| GO-044 | ✅ Acesso por grupo e por linha, com o inventário do que cada fonte protegida alcança | G |

Pronto quando: contrato e e2e de cada área passam com a rota PHP desligada.

### Fase 5: canais e segundo plano

| ID | Item | Esforço |
|---|---|---|
| GO-050 | ✅ Embed por JWT, link público, SDK React sem mudança. Diferenças do PHP: um token que trava um nome que nenhum cartão usa é recusado (antes o cliente via tudo), revogar vale no pedido seguinte em todos os servidores, só faz link público quem vê tudo o que ele abre, e sem `MD_EMBED_SECRET` a chave vem do `APP_KEY` | M |
| GO-051 | ✅ Alertas, resumos, Slack, webhook assinado, e-mail | G |
| GO-052 | ✅ 10 rotinas agendadas, com trava entre servidores | M |

Atenção: enquanto os dois backends existirem, só **um** roda a agenda. Dois rodando mandam alerta e
resumo em dobro.

### Fase 6: IA e MCP

| ID | Item | Esforço |
|---|---|---|
| GO-060 | ✅ Servidor MCP com as mesmas ferramentas e permissão por token | G |
| GO-061 | **Feito em 25/12/2026**, menos a rodada com provedor real: foi testado contra um provedor de mentira. O laço do modelo é nosso (`engine/llm`), e não o `ai` do framework: o cliente HTTP dele não aceita a guarda de rede e segue redirecionamento, e a pausa para aprovação deixa sem resposta as outras chamadas do mesmo passo. Diferenças do PHP: publicar, voltar versão, compartilhar e mexer em conexão também esperam aprovação; a aprovação vale uma vez, para os argumentos guardados no servidor, e o cartão mostra o nome lido do banco; o chat não aceita senha; trocar o servidor de uma conexão exige a senha de novo | G |

### Fase 7: identidade corporativa

| ID | Item | Esforço |
|---|---|---|
| GO-070 | **Feito em 25/12/2026**, menos a rodada com provedor real: foi testado contra um provedor de mentira que assina de verdade. O login só termina no navegador que começou. No PHP, o link de volta servia em qualquer um, e quem o abrisse entrava na conta de quem mandou | M |
| GO-071 | **Feito em 25/12/2026**, menos a rodada com Okta, Entra e Google reais. A assinatura é conferida pelo `goxmldsig`, e só se lê o que foi assinado. A sessão vale só na organização da conexão: no PHP, o administrador de uma organização conseguia entrar nas outras de um membro | G |
| GO-072 | **Feito em 25/12/2026**, menos a rodada com Entra, Okta e Google reais. Um diretório só decide sobre conta que mais ninguém usa: no PHP ele trocava o e-mail de qualquer membro e adotava conta feita por outra pessoa | M |

SAML exige revisão de segurança separada: validação de assinatura XML é onde esse tipo de código
costuma falhar.

### Fase 8: só Go

| ID | Item | Esforço | Pronto quando |
|---|---|---|---|
| GO-080 | **Feito em 25/12/2026.** Imagem única em Go, compose, Helm, `dev.sh`, documentação | M | Instalação nova funciona pelo guia |
| GO-081 | **Feito em 25/12/2026.** Congelar as gravações do PHP no repositório (45 MB, 2,8 MB comprimidas), para os testes de contrato e do motor continuarem sem ele | P | Os testes em Go passam numa máquina sem PHP |
| GO-082 | **Feito em 25/12/2026.** Apagar `backend/` e o que só existia por causa dele | M | Contrato, e2e e suíte Go verdes; nenhum arquivo PHP no repositório, fora o exemplo de integração |

O GO-082 apagou ou simplificou ([o esquema](../verification/schema-2026-12-25.md)):

- `backend/`, os jobs de PHP no CI, `backend-go/legacy/` e `LEGACY_URL`; `backend-go/` passa a
  ser `backend/`.
- As migrations gravadas viram um esquema só, escrito em Go, sem as tabelas de cache e fila do PHP; as do Go
  perdem o prefixo `go_`.
- A tradução de variáveis em `bootstrap/environment.go`: ficam os nomes e valores do framework.
- Formatos copiados do PHP sem uso para o produto: `App\Models\User` nos tokens e nas conversas, o nome do
  agente e os nomes dos contadores nas mensagens do assistente, números como `1.0e+25` no
  hash, nomes de cache como `array`.

Apagar o PHP não espera a versão 1.0 do framework: basta o Go cobrir tudo. **A espera vale para o primeiro
lançamento a clientes:** framework na 1.0, ou duas versões seguidas sem quebra no que usamos.

## 7. Riscos

| Risco | Resposta |
|---|---|
| Framework muda a API de novo | Versão fixada, atualização em PR próprio com a skill `upgrading-laravel-go`, motor isolado |
| Vazamento entre organizações | Pacote `tenant` que falha fechado, analisador no CI, teste por model |
| Número diferente do PHP sem ninguém notar | Referências do GO-002 e GO-003; em dev, comparar a resposta dos dois |
| Escrita repetida | A v0.5.0 refaz a consulta quando a conexão cai, inclusive gravação. Índice único no que não pode repetir |
| Projeto parado meses só em reescrita | Recurso novo entra em Go a partir da fase 3 |
| Código `engine/` copiar estrutura do PHP | Portar pelo comportamento das referências, não linha a linha |

## 8. Skills instaladas

As 9 skills oficiais (de `github.com/laravel/go`, commit `c849ba1`) estão em `.claude/skills/`, pasta
que o git ignora: `writing-laravel-go-apps`, `database-and-models`, `validation-and-input`,
`auth-and-authorization`, `queues-and-workflows`, `ai-sdk`, `testing-laravel-go-apps`,
`inertia-frontend`, `upgrading-laravel-go`.

A única mudança foi no `docs-path.sh`, que agora acha a documentação mesmo sem projeto Go na pasta. A
documentação da v0.5.0 fica em `$(go env GOMODCACHE)/go.laravel.com@v0.5.0/docs`.

A CLI `laravel` não foi instalada: o instalador altera o `PATH` do shell. Tudo do plano funciona com
`go run . <comando>`.
