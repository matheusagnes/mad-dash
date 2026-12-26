# Análise de produto, UI, UX e crescimento — mad-dash

Data: 8 de setembro de 2026.

O mad-dash já reúne uma base ampla de BI. A próxima etapa deve tornar essa capacidade mais fácil de descobrir, configurar e repetir em clientes reais. Minha recomendação é começar por software houses e pequenos SaaS que entregam indicadores a pequenas empresas, usando a experiência do gestor como critério de simplicidade.

Esta é uma análise estática do código, documentação, site e seis capturas existentes no repositório, complementada por consulta à documentação oficial do Metabase. Não houve execução da aplicação, da suíte de testes, benchmark comparativo ou entrevistas. As capturas podem refletir uma versão anterior. Recursos encontrados não equivalem a certificação de maturidade em produção; prioridades, metas e hipóteses comerciais abaixo precisam de validação.

**1. O que já existe e deve ser aproveitado**

O projeto possui React, TypeScript e componentes Radix na interface; backend Laravel; renderização compartilhada entre Studio, embed e página pública; tokens visuais e temas; internacionalização em português, inglês e espanhol; e fluxos de instalação e CI documentados.

Há implementação e documentação para exploração sem SQL, SQL, pivôs, sete engines, upload CSV, modelos semânticos, métricas, metadados amigáveis, X-ray, publicação versionada, filtros, drill-down, favoritos, coleções, recentes, verificação, alertas, resumos, assistentes, SDK React, cache, materialização, SSO e observabilidade. A CI inclui verificações de frontend, backend e E2E. Não executei essas verificações nem confirmei a contagem de testes anunciada.

Consequência: adicionar onboarding, favoritos, CSV, IA, responsividade ou alertas como se fossem novidades desperdiçaria o que já existe. Oportunidades melhores estão na continuidade desses fluxos e na aplicação a problemas específicos.

Evidências: [README](../README.md), [onboarding](onboarding.md), [embed](embedding.md), [camada semântica](semantic-layer.md), [notificações](notifications.md), [CI](../.github/workflows/ci.yml).

**2. Público prioritário e promessa de produto**

| Público | Trabalho que precisa resolver | Barreiras a remover | Papel inicial |
| --- | --- | --- | --- |
| Software house / pequeno SaaS | Colocar relatórios no sistema de vários clientes | Integração, separação de dados, repetição de configuração e manutenção | Cliente prioritário e canal de distribuição |
| Gestor de pequena empresa | Entender vendas, caixa, inadimplência e operação | Vocabulário técnico, preparação de dados, telas vazias e falta de tempo | Usuário cuja experiência define a simplicidade |
| Analista / responsável técnico | Preparar indicadores confiáveis e corrigir problemas | Definições inconsistentes e investigação trabalhosa | Autor e administrador |

Hipótese de posicionamento: **“BI open source para entregar dashboards aos seus clientes e acompanhar o negócio sem complicação.”**

Para software houses: **“Crie uma vez, adapte aos seus clientes e incorpore no seu sistema.”** Essa segunda promessa exige completar a distribuição de templates e configurações; não deve ser anunciada como capacidade pronta hoje.

Não usar “pequenas empresas, software houses e empresas em geral” como um único segmento de aquisição. Uma software house pode preparar os dados de vários gestores, enquanto a aquisição direta de uma PME exige resolver também a origem e a qualidade dos dados. Testar inicialmente três a cinco software houses, escolhendo um caso recorrente, como vendas e recebimentos.

**3. Melhorias de UI apoiadas nas telas e no código**

| Observação | Mudança proposta | Resultado esperado |
| --- | --- | --- |
| A sidebar tem dez destinos no mesmo nível, incluindo Explorar, Explorar dados, Widgets, Modelos e Linhagem | Navegação principal com Início, Dashboards, Análises e Dados; administração com subnavegação; eventos acessíveis no contexto de um dashboard | Menos conceitos para decidir a próxima ação |
| A lista de dashboards exibe fixados, favoritos e recentes antes da biblioteca; a captura repete os mesmos dashboards em mais de uma região | Criar Início com “Continuar de onde parou” e destaques do time; deixar a biblioteca com busca, coleções, ordenação e filtros; evitar repetição entre faixas da home | Encontrar conteúdo sem percorrer várias regiões redundantes |
| O editor visual apresenta três painéis, uma faixa extensa de ícones e várias preferências ao mesmo tempo | Área principal de resultado; edição em Dados, Visual e Interações; quatro visualizações recomendadas com nome; demais opções em galeria | Mais espaço para o gráfico e menor carga inicial |
| A captura de dashboard desktop tem várias ações de peso semelhante: eventos, versões, compartilhar, assinaturas, embed e exportações | No modo leitura, priorizar filtros e compartilhar; agrupar distribuição em um menu; mostrar edição a quem pode editar | Hierarquia orientada à tarefa e ao papel |
| Configurações empilha membros, organização, cache, canais, modelos como código, MCP, SSO, uso, desempenho e metadados | Subrotas com Equipe e acesso, Organização, Entregas, Integrações e Operação; metadados junto de Dados | Encontrar configurações e compartilhar um link direto para a seção |
| No mobile, o título é truncado e os selos disputam espaço; o cabeçalho ocupa grande parte da primeira tela | Título em até duas linhas, estado em linha secundária, ações compactas e leitura dos KPIs mais cedo | Melhor consulta rápida no celular |

Preservar a linguagem visual sóbria, os tokens, os temas e o renderer compartilhado. A prioridade visual é hierarquia e densidade, não uma troca completa de identidade. Refinar espaçamentos, títulos, rótulos e cores semânticas a partir dos componentes existentes.

Nos gráficos, estabilizar a cor da mesma categoria entre cards; dar exemplos e prévias às opções; explicar comparações e unidades perto do número; oferecer definição da métrica, origem e atualização sob demanda. Já há sinais de atualização e ajuda em partes do produto: padronizar sua presença. Distinguir a data de publicação do layout da atualização dos dados.

Acessibilidade deve incluir validação de teclado no editor, alternativas ao arrastar, foco visível, leitura textual dos resultados e contraste em ambos os temas. Não foi feita medição de contraste ou auditoria assistiva; isso é critério de validação, não uma lista de falhas comprovadas.

Evidências: [Sidebar](../frontend/src/app/layouts/Sidebar.tsx), [lista de dashboards](../frontend/src/features/dashboards/pages/DashboardListPage.tsx), [faixas da home](../frontend/src/features/governance/components/HomeGovernanceSections.tsx), [configurações](../frontend/src/app/pages/settings.tsx), [tokens](../frontend/src/styles/tokens.css), [captura do editor](../site/public/assets/shots/widget-builder.png), [captura mobile](../site/public/assets/shots/mobile-studio.png).

**4. Melhorias de UX: do dado à primeira resposta**

O fluxo recomendado para iniciantes é:

**Escolher o que acompanhar → conectar ou enviar dados → confirmar campos principais → receber um dashboard editável → compartilhar ou incorporar.**

O modo avançado continua disponível. A pessoa não precisa aprender primeiro a diferença entre conexão, modelo, widget e dashboard para obter uma resposta.

Prioridades concretas:

1. **Mudar a entrada “Novo widget”.** `KindChooserDialog` inicia com `sql`, e `/widgets/new` também assume SQL quando não há tipo. Apresentar “Criar análise” com “Visual, sem SQL” como caminho principal, “Usar template” quando disponível e SQL como opção explícita. Reutilizar `/explore`, que já aceita tabelas sem modelo previamente preparado. Trocar apenas o padrão por `model` ainda deixaria um iniciante sem modelos bloqueado.
2. **Melhorar o onboarding existente.** Dar três entradas claras: “Enviar planilha CSV”, “Conectar banco” e “Experimentar exemplo”. Atualmente a primeira etapa oferece banco e exemplo, embora CSV exista em Conexões. Diferenciar “Acompanhar meu negócio” e “Entregar no meu sistema” para adaptar sugestões, mantendo permissões independentes dessa preferência.
3. **Escolher a fonte do primeiro dashboard.** `SetupPage` usa o primeiro modelo disponível ou a primeira tabela indexada. Oferecer uma sugestão com confirmação e prévia. Uma tabela de logs pode ser válida tecnicamente e irrelevante para a primeira experiência. Usar “Gerar dashboard” como ação principal; X-ray pode ficar no texto de apoio.
4. **Continuar após o CSV.** O sucesso atual fecha o diálogo e oferece abrir a conexão em um toast. Transformar o próximo passo em “Criar dashboard com estes dados”, já levando a tabela enviada. Manter a prévia atual e explicar problemas de datas, moeda e colunas com exemplos concretos.
5. **Guiar pelas perguntas.** Exibir sugestões como “Vendas por mês”, “Receita por vendedor” e “Clientes que mais compraram”, construídas com campos disponíveis. Mostrar a pergunta em linguagem simples durante a edição: “Somar valor dos pedidos pagos, por mês”.
6. **Configurar antes de gerar com confiança.** Pedir confirmação de data, valor, status e cliente quando um template depender desses papéis. Inferência de tipo não confirma o significado de receita, nem se pedidos cancelados devem entrar no cálculo.
7. **Salvar sem interromper a análise.** O Explore já salva como widget e pode adicionar ao dashboard no mesmo fluxo. Tornar essa saída mais visível e consistente com os demais editores, incluindo indicação clara de rascunho salvo e mudanças ainda não publicadas.

Microcopy sugerida: “Widgets” → “Análises”; “Dimensão” → “Agrupar por”; “Métrica” → “Medir”; “Materialização” → “Cópia para acelerar consultas”, com o termo técnico no detalhe. Preservar linguagem técnica onde ela ajuda um autor experiente.

Evidências: [seleção de tipo](../frontend/src/features/widgets/pages/WidgetListPage.tsx), [rota do editor](../frontend/src/features/widgets/pages/WidgetBuilderPage.tsx), [SetupPage](../frontend/src/features/onboarding/pages/SetupPage.tsx), [upload CSV](../frontend/src/features/uploads/components/CsvUploadDialog.tsx), [Explore](explore.md).

**5. Funcionalidades novas e extensões com maior potencial**

| Proposta | Base existente | Escopo inicial recomendado | Prioridade |
| --- | --- | --- | --- |
| Kits de dashboards por negócio | X-ray, modelos semânticos e exemplos | Kits de vendas, recebimentos e operação, com mapeamento de campos, definições dos indicadores e dados de exemplo | Alta |
| Pacotes reutilizáveis entre clientes | Modelos em YAML, organizações e versões de dashboard | Exportar/importar modelos, widgets e dashboards com referências portáveis, remapeamento de conexão e prévia de alterações; nunca incluir credenciais | Alta para software houses |
| Central de integração | SDK React, modal de embed e tokens | Assistente com exemplo backend, configuração de tema, filtros travados e prévia com dois clientes de teste | Alta |
| Permissões por grupo e recurso | Papéis organizacionais e restrições de coleção/conexão | Separar visualizar, editar e administrar; testar visibilidade como outro papel; avaliar RLS para usuários do Studio | Alta para colaboração e uso externo do Studio |
| Metas e alertas de variação | KPIs, alertas de limiar e detector de anomalias em resumos | Meta por período; queda percentual; falta de atualização; janela mínima, silêncio e contexto do alerta | Média/alta para retenção |
| Planilhas recorrentes | Upload CSV com criação/substituição | Importação XLSX com escolha de aba, validação de tipos e histórico de atualização; depois Google Sheets sincronizado | Média, alta se pilotos dependerem de planilhas |
| Visão de carteira da software house | Organizações, conexões e uso | Ver clientes com conexão quebrada, dashboard sem atualização e falha de entrega; acesso delegado explícito por organização | Média, após replicação básica |
| Migração assistida do Metabase | SQL e modelos existentes | Inventário de compatibilidade; importar um subconjunto de consultas SQL e mapear conexões; listar o que exige reconstrução | Posterior, se houver demanda real |

Templates são a ponte entre desenvolvimento e distribuição: uma integração feita por uma software house pode ser repetida em vários clientes. Começar por três kits de qualidade; um marketplace só faz sentido depois que houver criadores e demanda recorrente.

No embed, a prévia “Cliente A / Cliente B” precisa exercitar as regras efetivas do backend. Um filtro visual não comprova isolamento. O projeto já possui segurança baseada nos parâmetros travados do token; o objetivo é facilitar a configuração correta, não substituir essa garantia por UI.

A sugestão de importador do Metabase não pressupõe compatibilidade total. Sem relatório de perdas, migração automática tende a transferir para o suporte o trabalho que a propaganda escondeu.

Não priorizar agora novos engines apenas para aumentar a contagem, aplicativos móveis nativos, write-back, outro chat genérico ou uma plataforma ampla de ETL. O roadmap já exclui algumas dessas frentes; isso combina com o foco proposto.

**6. Confiança necessária para adoção**

O próprio README registra lacunas específicas: cadastro público sem chave para desativar, permissões binárias em coleções/conexões, ausência de RLS para usuários autenticados do Studio e cobrança/quotas ainda não implementadas. Essas lacunas devem influenciar a oferta e os fluxos suportados.

Priorizar configuração de cadastro aberto versus convite; clareza sobre o que cada papel pode fazer; e documentação distinta para isolamento entre organizações, restrições no Studio e parâmetros travados do embed. Não tratar os três mecanismos como equivalentes.

Para software houses, publicar exemplos completos de integração e uma explicação acessível das licenças do servidor e SDK. O pacote React declara AGPL-3.0-or-later. A sugestão é reduzir dúvidas de adoção com documentação revisada; esta análise não determina os efeitos jurídicos de uma integração proprietária.

Já existem documentação de backup, restore e atualização, além de observabilidade. Evoluir para uma tela de saúde operacional compreensível, instruções de atualização por versão e evidência de restauração testada. Esses itens devem fazer parte dos pilotos, não de uma promessa apoiada somente no número de testes.

Evidências: [lacunas](../README.md#roadmap), rotas de autenticação (`backend/routes/api/auth.php`, no backend em PHP), [licença declarada do SDK](../packages/mad-dash-react/package.json), [operação](self-hosting.md).

**7. Como competir com o Metabase**

O Metabase já oferece exploração visual, SQL e X-rays automáticos. Ter geração de dashboards e análise sem SQL estabelece uma base competitiva, mas não prova diferenciação. [Documentação de X-rays](https://www.metabase.com/docs/latest/exploration-and-organization/x-rays).

Na consulta de 08/09/2026, a página de preços anuncia funcionalidades de IA no Open Source e coloca SSO, controles avançados de permissões e personalização de marca no Pro. Portanto, “tem IA” também é uma promessa fraca isoladamente. [Preços e funcionalidades](https://www.metabase.com/pricing).

Há diferentes modalidades de embedding no Metabase, inclusive guest; os cenários com SSO têm requisitos de plano. Uma comparação comercial precisa explicitar modalidade, edição e data. Não afirmar que todo embed exige plano pago. [Introdução ao embedding](https://www.metabase.com/docs/latest/embedding/introduction).

O espaço de diferenciação proposto é uma hipótese: menor tempo para uma software house entregar relatórios úteis e consistentes aos seus clientes, combinando integração, reutilização e consulta simples. Demonstrar essa vantagem com tarefas repetíveis:

| Tarefa comparativa | O que medir |
| --- | --- |
| CSV de vendas → dashboard com período e vendedor | Tempo, abandono, ajuda necessária e correção dos números |
| Novo usuário → receita por mês sem SQL | Decisões exigidas, erros e conclusão sem assistência |
| Dashboard → embed com dois clientes isolados | Tempo de integração, quantidade de configuração e testes de acesso |
| Aplicar o mesmo kit a outro cliente | Passos manuais, referências quebradas e retrabalho |
| Atualizar um indicador compartilhado | Clareza sobre impacto, preservação de personalizações e reversão |

Usar o mesmo dataset, hardware comparável e versões fixadas. Medir separadamente tempo de instalação e tempo dentro do produto. Não anunciar superioridade de desempenho a partir do benchmark interno de pré-agregação.

**8. Divulgação e sustentabilidade**

O site atual abre com instalação e catálogo de features, e apresenta muitos argumentos de arquitetura. Existe um público técnico para isso, mas a primeira tela deveria também mostrar o resultado de negócio e uma experiência acessível sem instalação.

Mudanças propostas:

- CTA principal “Experimentar com dados de exemplo”, com ambiente isolado e reinicializável; secundário “Instalar”; entrada explícita “Para software houses”.
- Demo de PME com vendas do mês, ticket médio, inadimplência e meta. A demo executiva atual é útil para provar capacidade, mas ARR/NRR e dezenas de milhões em receita podem dificultar identificação do pequeno cliente.
- Páginas por tarefa: dashboard para ERP, relatórios incorporados em Laravel/React e análise de CSV. Cada página com demo, resultado e instruções reproduzíveis.
- Documentação guiada em português e inglês, além da referência técnica existente. Um vídeo curto de primeira resposta e outro de integração.
- Comparativo nominal com Metabase, datado e com fontes, distinguindo equivalente, diferente e ausente. A página atual compara decisões com uma abordagem genérica de BI; ela não comprova superioridade contra o Metabase.
- Recrutar pilotos, observar tarefas, corrigir as três maiores dificuldades e publicar casos reais com autorização. Acompanhar contribuições, discussões e releases com instruções de atualização.
- Divulgar em comunidades de Laravel, React, SaaS e dados com exemplos úteis e código executável. Não depender de posts genéricos pedindo estrelas.

O funil sugerido é conteúdo/template → demo → primeiro resultado → instalação ou integração → uso recorrente → indicação. Medir cada passagem antes de ampliar canais.

O modelo comercial proposto no código preserva o produto self-hosted e cobra pela operação gerenciada. É coerente com a estratégia, mas o arquivo de planos marca preços como proposta e o README informa que billing e quotas não foram implementados. A análise não verificou a disponibilidade real de um serviço MadCloud.

Validar disposição a pagar por hospedagem, atualização, suporte e onboarding. Para software houses, testar uma estrutura por capacidade e clientes ativos, com regras claras para autores e consumidores do embed. Não estabelecer preço final sem custo de operação e entrevistas. Não prometer uso ilimitado com custo operacional indefinido.

Revisar a coerência do site: `CtaFinal.astro` contém valor de preço literal apesar da proposta de centralização em `plans.ts`. Mais relevante que o detalhe técnico é garantir que página de preços, CTAs e disponibilidade do serviço descrevam a mesma oferta.

Evidências: [home do site](../site/src/pages/index.astro), [comparação](../site/src/pages/comparison.astro), [planos](../site/src/data/plans.ts), [CTA](../site/src/components/CtaFinal.astro).

**9. Sequência sugerida para 90 dias**

As janelas abaixo organizam decisões; não são estimativas fechadas de entrega. Esforço depende da equipe, da qualidade atual das implementações e dos resultados dos pilotos.

| Janela | Trabalho principal | Critério de saída |
| --- | --- | --- |
| Dias 1–15 | Observar 5–8 usuários; medir fluxo atual; priorizar navegação, entrada visual, CSV no onboarding, escolha da tabela e controle de cadastro | Baseline registrada e primeiros usuários concluindo a jornada com menos assistência |
| Dias 16–30 | Refinar home/editor/configurações; demo de PME; primeiro kit de vendas; centralizar a jornada de integração existente | Uma software house consegue demonstrar o caso a um cliente com instruções reproduzíveis |
| Dias 31–60 | Pacote portável mínimo e prévia de aplicação; integração com dois clientes; permissões necessárias aos pilotos | Reaplicar um kit a uma segunda organização com dados e acesso corretos |
| Dias 61–90 | Corrigir fricções reais, consolidar operação, publicar casos e kits; escolher metas/alertas ou planilhas recorrentes conforme demanda | Uso recorrente documentado e motivos claros de adoção, abandono e compra |

Não tentar entregar integralmente todo o catálogo de funcionalidades neste período. Escolher um percurso de vendas/recebimentos de ponta a ponta e medir sua repetição.

Métricas propostas, sem baseline ainda:

- Tempo até primeiro dashboard útil: distinguir dados de exemplo, CSV e banco; a pessoa deve confirmar que o resultado responde sua pergunta.
- Ativação: organização publica um dashboard com dados próprios e registra uma segunda consulta em até sete dias.
- Integração: tempo entre início do guia e primeiro embed funcional com isolamento validado.
- Retenção: organizações ativadas que consultam ou recebem um relatório útil na quarta semana.
- Suporte: intervenções necessárias por onboarding e por cliente incorporado.
- Distribuição: software houses ativas, clientes atendidos por elas e conversão de demo para instalação.
- Confiabilidade: falhas de consulta/entrega e atraso de atualização percebido pelo usuário.

Como metas iniciais de experimento, buscar conclusão sem ajuda em pelo menos 80% das sessões moderadas, primeiro dashboard de CSV em até cinco minutos e integração de exemplo em até trinta minutos após instalação. São alvos a revisar com os testes, não capacidades verificadas ou compromissos comerciais.

Instrumentar eventos de produto com política de privacidade clara e adesão explícita quando houver envio externo de telemetria em instalações self-hosted; não enviar SQL, dados de clientes ou conteúdo dos resultados para medir ativação.

**Primeiro pacote recomendado:** entrada visual para análises, onboarding com CSV e escolha de fonte, simplificação da navegação, kit de vendas e guia completo de embed para dois clientes. Ele aproveita o núcleo existente e testa diretamente a promessa de facilidade para quem integra e para quem consulta.
