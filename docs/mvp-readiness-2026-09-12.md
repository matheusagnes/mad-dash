# MVP: estado consolidado e critérios de liberação

Revisão local de 12 de setembro de 2026. Este documento compacta o contexto de
trabalho para continuidade; não declara uma release publicada ou o objetivo geral
concluído. Referências: [plano](product-analysis-2026-09-08.md),
[entregas](product-execution.md) e [aceitação de UI/UX](product-acceptance-ui-ux.md).

> **Atualização de 25/12/2026.** O congelamento de funções abaixo foi substituído: o
> backend será reescrito em Laravel Go primeiro e as novidades vêm depois. Ver
> [plano da reescrita](plans/2026-12-25-laravel-go.md). O item "testes portáveis" foi
> resolvido com `npm run test:e2e:isolated`.

## Decisão recomendada

A plataforma já tem amplitude funcional suficiente para um MVP. Congelar novas
funcionalidades e fechar uma jornada de vendas para pequenos clientes, com uma
software house como integradora. O MVP inicial é self-hosted, com piloto
acompanhado; hospedagem comercial gerenciada exige outra definição operacional.
Ser mais fácil que o Metabase e conquistar adoção continuam hipóteses a validar.

Jornada mínima: instalar → importar uma planilha ou conectar uma fonte suportada
→ revisar campos e significado dos indicadores → criar e salvar dashboard de
vendas → aplicar filtros → entregar ao usuário autorizado → atualizar os dados.
Para a software house, acrescentar incorporar no sistema e repetir para um
segundo cliente, demonstrando isolamento. Escolher uma fonte e uma topologia para
o primeiro piloto; não exigir validar todo o catálogo para começar.

## O que já existe

- Onboarding por intenção, CSV/banco/exemplo, perguntas guiadas e kits de negócio.
- Editor organizado, filtros, publicação, informações dos indicadores e melhorias
  de teclado, celular e movimento reduzido.
- Importações recorrentes, pacotes portáveis, integração React/Laravel e controles
  de acesso a recursos; embed com parâmetros bloqueados.
- Monitoramento operacional, saúde de processos e evidência de backup/restauração.
- Guias, vídeos e ambiente de demonstração preparados em rodadas anteriores.

Há evidências específicas no registro de entregas, incluindo ensaios isolados de
restauração. Elas não equivalem a uma execução completa sobre o estado atual nem
a uma validação com dados de clientes. Esta revisão não repetiu suítes ou iniciou
serviços e não confirma que os previews anteriores continuam ativos.

## O que falta, em ordem

| Prioridade | Lacuna comprovada ou evidência ausente | Critério de saída |
| --- | --- | --- |
| P0 — candidato reproduzível | O Git tinha 699 entradas modificadas/não rastreadas antes deste documento. O site está ignorado. Não há nesta revisão evidência de CI verde para esse conjunto final. | Revisar e selecionar o conteúdo da versão, preservar alterações preexistentes, construir de checkout limpo, identificar commit e imagem; definir como versionar/entregar o site se fizer parte do lançamento. |
| P0 — testes portáveis | A configuração E2E padrão inclui `forced-colors.spec.ts`, que fixa API local na porta 18773 e credenciais de uma fixture própria. A CI prepara outra stack. | Separar explicitamente os testes isolados ou provisionar suas fixtures na CI; auditar os demais testes de revisão. Executar checks e jornadas críticas na mesma versão candidata. |
| P0 — jornada sem falha conhecida | O contexto anterior registra dois cenários de cores forçadas aprovados e um cenário de teclado no embed falhando ao trocar para Dados. O log temporário anterior já não está disponível nesta revisão. | Reproduzir, identificar se a causa é produto ou teste, corrigir e guardar evidência durável. Verificar teclado, foco, erros, celular e leitura dos indicadores no percurso escolhido. |
| P0 — modelo de isolamento | A documentação de segurança por linha do Studio declara ativação não suportada e auditoria incompleta. Permissões de recurso não substituem restrição por linha. | Para o piloto, usar fontes/credenciais efetivamente separadas por cliente, ou um fluxo embed de escopo validado. Testar cliente A/B, cache, exportação e revogação. Se vendedores no mesmo Studio precisarem ver linhas diferentes, concluir e auditar essa funcionalidade antes desse caso de uso. |
| P0 — operação da versão | Existem ferramentas e ensaios de recuperação, mas o registro mantém pendente atualização de uma release real. | Instalar a candidata na topologia escolhida, configurar backup e responsável, restaurar uma cópia e ensaiar atualização/recuperação desde a versão de origem suportada. Em instalação inicial, delimitar explicitamente essa condição. |
| P1 — utilidade com dados reais | A matriz registra usabilidade e interpretação dos dados ainda não observadas com usuários novos. | Um integrador e um gestor completam a jornada com dados representativos; reconciliam totais, datas, moeda e filtros com a origem. Registrar tempo, erros e ajuda necessária; corrigir impedimentos antes de ampliar o piloto. |
| P1 — oferta e entrada pública | Material de apresentação existe, mas esta revisão não confirma publicação, aquisição ou suporte operacional. | Definir público, instalação suportada, responsável/canal de suporte e limitações. Revisar consistência das promessas do README/site e explicar quais licenças se aplicam ao servidor, SDK e exemplos, sem presumir direitos de integração proprietária. Preparar uma release e demo verificadas antes da divulgação autorizada. |

A incompatibilidade da configuração E2E foi identificada por leitura de
`.github/workflows/ci.yml`, `frontend/playwright.config.ts` e
`frontend/e2e/forced-colors.spec.ts`; não é resultado de uma nova execução da CI.
O limite de segurança está em [Studio row security](studio-row-security.md).

## Validação de mercado e itens posteriores

Depois do primeiro piloto técnico, ampliar para 3–5 software houses e 5–8 usuários.
Como hipóteses de avaliação, buscar 80% de conclusão sem ajuda e primeiro dashboard
útil com CSV em até cinco minutos; não são resultados já alcançados. Acompanhar
retorno semanal, atualização dos dados e uso pelo segundo cliente. Comparações
devem seguir o [protocolo](product-comparison-protocol.md), com tarefas equivalentes.

Não bloquear esse MVP por billing, planos/quotas, cloud gerenciada, marketplace,
migração do Metabase, muitos conectores novos, notebooks ou expansão de IA.
Conectores e recursos adicionais só entram se impedirem o caso real escolhido.
Zoom nativo, ampliação de texto e leitor de tela permanecem sem aceitação completa;
incluir no teste do percurso e priorizar qualquer barreira encontrada, sem declarar
conformidade ampla a partir de Axe ou de larguras equivalentes.

## Handoff da sessão

- Última entrega documentada: evidência de backup na saúde da instalação, em
  [recovery-status](verification/recovery-status-2026-09-09.json).
- Trabalho em aberto: CSS compartilhado de cores forçadas, marcador no switch,
  imports Studio/embed e teste/configuração Playwright específicos. Não marcar
  como aceito antes de resolver o cenário pendente.
- Preservar o trabalho local; `EnterpriseSeeder.php` já tinha alteração de três
  adições e três remoções. Não limpar/reverter em massa nem executar seeders na
  base habitual para preparar a release.
- Evidências históricas de suítes extensas não certificam esta candidata.
  Logs em `/tmp` podem desaparecer; guardar resultados finais no repositório de
  evidências, sem segredos ou dados de clientes.
- Próxima ação técnica: tornar a seleção de E2E reproduzível e encerrar a falha de
  teclado; depois executar a jornada mínima na candidata e registrar os gates.
- Não houve nesta revisão publicação, contato com clientes ou alteração do produto.

**Veredito:** base funcional suficiente para preparar um piloto controlado;
liberação do MVP ainda depende dos gates técnicos e operacionais acima. Validação
de mercado e superioridade de usabilidade exigem evidência externa posterior.
