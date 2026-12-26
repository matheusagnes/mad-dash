# Backup e restauração sem adivinhação

Este percurso atende à instalação de um único host com
[`docker/compose.prod.yml`](../docker/compose.prod.yml), PostgreSQL incluído e o
volume Docker de `/data`. Para a instalação de um contêiner só, veja
[self-hosting](self-hosting.md#one-container). A ferramenta requer Python
3.10+ em Linux/macOS e acesso ao Docker. Não instala pacotes Python.
Bind mounts, raízes SQLite fora desse volume, links/arquivos especiais nos
arquivos compactados e variáveis de ambiente com múltiplas linhas exigem um
procedimento específico; a ferramenta recusa esses casos.

**Backup completo e restauração verificada são estados diferentes.** O primeiro
preserva uma cópia; o segundo comprova que aquela cópia consegue inicializar o
aplicativo, ler seus segredos salvos e abrir os bancos SQLite locais.

## 1. Preparar uma janela de manutenção

Confirme o nome do projeto com `docker compose ls`. Avise os usuários sobre a
interrupção e suspenda outros operadores, deploys, tarefas externas e gravações
diretas no banco durante o backup. A ferramenta interrompe somente os containers
`app`, `worker`, `scheduler` e `lake` daquele projeto e retoma os que estavam em execução.
PostgreSQL continua ligado para produzir um dump consistente. Containers de
migração em execução e outros escritores Docker no volume impedem a operação.

Os trabalhos em curso terminam antes da pausa, o que pode levar até dez minutos.
Não encerre o Docker nem desligue o host durante a operação.
SIGINT/SIGTERM tentam retomar os serviços; queda de energia/SIGKILL exigem
verificação manual. Há bloqueio de backups concorrentes no mesmo host/usuário;
ele não coordena operadores em outros hosts.

Escolha um diretório pai existente em armazenamento privado, fora do repositório:

```bash
umask 077
mkdir -p /secure/backups
python3 deploy/recovery.py backup \
  --project minha-bi \
  --output /secure/backups/antes-da-atualizacao
```

O destino precisa ser novo. O pacote contém:

| Arquivo | O que preserva |
|---|---|
| `database.dump` | Banco da aplicação, com `pg_dump` em formato custom |
| `data.tar.gz` | Volume `/data`: planilhas e bases materializadas, com o volume do [lake](lake.md) em `lake/` |
| `runtime.json` | Configuração da instalação, incluindo as chaves, e IDs imutáveis das imagens |
| `manifest.json` | Data e SHA-256 dos três arquivos |

Os nomes reais dos volumes vêm dos containers. Não se presume um prefixo como
`docker_app-data`. Os arquivos nascem privados (diretório 0700, arquivos 0600).
**O pacote contém segredos e dados de clientes, sem criptografia adicional.**
Guarde-o em armazenamento criptografado, controle o acesso e mantenha uma cópia
fora do host. SHA-256 detecta corrupção; não autentica um pacote recebido de
terceiros. Use somente backups sob sua custódia.

Preserve também o checkout/configuração de deploy, proxy/TLS e acesso às imagens
exatas, por registro com digest ou `docker image save`. IDs locais identificam a
imagem; não incluem seus bytes no backup. A ferramenta não protege bancos de
clientes externos, Redis externo, volumes adicionais nem objetos em serviços de
armazenamento externos. Para essas topologias, complemente o procedimento.

## 2. Ensaiar a restauração

Uma conferência rápida, sem Docker:

```bash
python3 deploy/recovery.py verify /secure/backups/antes-da-atualizacao
```

O ensaio completo usa as imagens locais exatas do backup:

```bash
python3 deploy/recovery.py drill /secure/backups/antes-da-atualizacao \
  --report /secure/backups/ensaio-restauracao.json
```

Ele cria recursos descartáveis com prefixo `mad-dash-drill-`, restaura PostgreSQL
e o volume, abre a aplicação sobre a cópia e verifica:

- contagem de organizações, usuários, conexões, widgets, dashboards e versões;
- leitura dos campos criptografados de conexões, canais, SSO e chaves de IA;
- integridade SQLite, quantidade de tabelas/linhas e presença dos arquivos
  referenciados pelas conexões SQLite salvas;
- com o lake, a contagem de linhas de cada tabela publicada, feita pelo próprio motor e
  comparada com a que a aplicação tinha registrado;
- ausência de migrações pendentes para a imagem original.

O relatório não contém valores de clientes, credenciais ou nomes de conexões.
Um resultado com zero campos criptografados não comprova uma conexão com senha;
nesse caso, complete a validação com uma conexão real autorizada no ambiente de
homologação. O ensaio não consulta fontes externas nem executa workers,
scheduler ou servidor. Usa uma rede Docker interna, sem portas publicadas.
Isso não substitui isolamento contra um host Docker comprometido.

Ao terminar, os recursos criados são removidos, inclusive em falhas comuns. Se
a limpeza falhar, `cleanup_remaining` lista os nomes exatos para inspeção. Um
relatório só tem `passed: true` depois das verificações e da limpeza. Diretórios
de backup parciais não recebem um manifesto válido; não os use como restauração.

## 3. Ensaiar uma atualização antes de mexer na instalação

Leia as notas da versão e disponibilize sua imagem localmente. Depois:

```bash
python3 deploy/recovery.py drill /secure/backups/antes-da-atualizacao \
  --candidate-image minha-imagem:versao-candidata \
  --report /secure/backups/ensaio-atualizacao.json
```

A imagem original precisa passar primeiro. Só então o ensaio executa as
migrações candidatas na cópia e repete as verificações. A tag candidata é
resolvida para um ID imutável, registrado no relatório. Uma migração que falhar
interrompe o ensaio; o banco original permanece intacto.

O ensaio também recusa redução nas contagens de registros da aplicação,
credenciais e dados locais, mesmo se a migração retornar sucesso. Uma redução
intencional requer revisão específica. Essa conferência de contagens não detecta
toda alteração de valores ou de significado das métricas.

Esse teste não prova compatibilidade de toda mudança de produto. Antes da
atualização real, confira um dashboard representativo, seus filtros, permissões
e embed em homologação. Compare um número conhecido e a conexão que o produz.
Registre o tempo observado de backup/restauração, a versão de origem/destino e
as instruções específicas de rollback. Uma reversão de imagem não desfaz uma
migração incompatível: nesse caso é necessário restaurar a cópia anterior.

## 4. Restaurar em uma instalação nova

Use um projeto Compose novo, com volumes vazios; mantenha a instalação anterior
intacta até validar os dados. Não sobreponha um dump a um banco que atende
usuários. Disponibilize a imagem original e o arquivo Compose da mesma versão.

Recupere o `.env.prod` privado preservado com seu deploy. Compare `APP_KEY`,
`MD_EMBED_SECRET` e parâmetros do banco com `runtime.json` em um editor local
seguro: o arquivo registra o ambiente que estava efetivamente em execução.
Não gere novas chaves. Aponte `MD_IMAGE` para a imagem original e mantenha o
acesso HTTP restrito à homologação até concluir a verificação.

Nos comandos abaixo, ajuste o caminho do backup e o projeto **novo**. Use os
mesmos argumentos Compose em todas as etapas; os volumes vêm desse projeto:

```bash
# Somente o PostgreSQL; não inicia migrações, aplicação ou entregas.
docker compose -p bi-restaurada --env-file docker/.env.prod \
  -f docker/compose.prod.yml up -d db

# Aguarde a saúde do PostgreSQL antes de restaurar em seu banco vazio.
docker compose -p bi-restaurada --env-file docker/.env.prod \
  -f docker/compose.prod.yml exec -T db sh -c \
  'exec pg_restore --exit-on-error --no-owner --no-acl -U "$POSTGRES_USER" -d "$POSTGRES_DB"' \
  < /secure/backups/antes-da-atualizacao/database.dump

# Cria o volume e restaura os arquivos, sem iniciar o servidor.
docker compose -p bi-restaurada --env-file docker/.env.prod \
  -f docker/compose.prod.yml create --no-build app
docker run --rm -i -v bi-restaurada_app-data:/data -v bi-restaurada_lake-data:/data/lake \
  postgres:17-alpine tar xzf - -C /data < /secure/backups/antes-da-atualizacao/data.tar.gz

# Só para quem usa o lake: o motor precisa estar de pé para a conferência contar as linhas.
docker compose -p bi-restaurada --env-file docker/.env.prod \
  -f docker/compose.prod.yml up -d --no-build lake

# Lê as senhas salvas e cada arquivo da cópia.
docker compose -p bi-restaurada --env-file docker/.env.prod \
  -f docker/compose.prod.yml run --rm --no-deps app mad-dash:check-recovery /data

# Só para quem usa o lake: apaga de novo quem foi apagado (veja abaixo).
docker compose -p bi-restaurada --env-file docker/.env.prod \
  -f docker/compose.prod.yml run --rm --no-deps -v /secure/erasures:/erasures:ro \
  app mad-dash:lake-erase-again --list /erasures/list

# Inicia a aplicação na imagem original; workers/scheduler continuam parados.
docker compose -p bi-restaurada --env-file docker/.env.prod \
  -f docker/compose.prod.yml up -d --no-build app
```

**Lake com os arquivos em um bucket.** O pacote tem os catálogos do lake, com a chave de cada arquivo, e não os
arquivos: eles continuam [no bucket](lake.md#files-in-a-bucket). Leve também `docker/.env.lake`. Enquanto a
instalação original existir, a cópia restaurada só lê: ela tem outro nome, e o lake recusa gravar ou apagar na pasta de
outra instalação. Quando a original não existir mais, ponha em `MD_LAKE_S3_TAKE_FROM` o nome que o log do lake
mostra. O certificado de
`MD_LAKE_S3_CA` não vai no pacote, e com ele o ensaio não consegue ler o lake.

O catálogo restaurado é do dia do backup, e o bucket é de hoje. O lake guarda no bucket os arquivos que saíram de uso
por `MD_LAKE_VERSIONS_DAYS`, então um backup mais novo que isso encontra todos, com os dados do dia dele. Faltam
arquivos se o backup é mais velho, ou se uma pessoa foi apagada do lake depois dele. A tabela sem algum arquivo não
mostra uma parte das linhas: quem abre um painel dela recebe um erro até a próxima cópia. Não é preciso fazer nada: a
próxima cópia dessa tabela, ou a limpeza de todo dia, percebe a falta e copia todas as linhas de novo. As versões de
antes dessa tabela se perdem, e também o que o banco de origem não tem mais.

**Pessoas apagadas do lake.** Um backup antigo ainda tem quem foi
[apagado](lake.md#erasing-a-person) depois dele, e o banco restaurado não sabe disso. Guarde a lista
fora do servidor, junto dos backups, sempre que alguém for apagado:

```bash
docker compose -p minha-bi --env-file docker/.env.prod -f docker/compose.prod.yml \
  exec -T app mad-dash mad-dash:lake-erasures > /secure/erasures/list
```

Ela tem códigos, e não os dados da pessoa; só a `APP_KEY` da instalação sabe compará-los. Se a chave mudou
depois de algum apagamento, a anterior precisa estar em `APP_PREVIOUS_KEYS`: sem ela o comando para com erro, em
vez de deixar a pessoa voltar, e as cópias das tabelas dela também param
([o que muda ao trocar a chave](lake.md#changing-app_key)). O usuário
10001 do contêiner precisa conseguir ler o arquivo. Rode `mad-dash:lake-erase-again` **antes** de iniciar
a aplicação: até lá ninguém vê o lake restaurado. Sem uma lista, rode sem `--list`: ele repete os
apagamentos que o próprio backup conhece.

Abra o dashboard conhecido, consulte uma conexão salva e confira as planilhas.
Verifique `/api/v1/ready` e o embed. Só depois encaminhe tráfego e inicie
`worker scheduler` com o mesmo comando Compose. Entregas agendadas/filas
restauradas podem conter trabalho já realizado após o instante do backup:
revise-as antes de reativar os envios. Bancos de clientes externos precisam
continuar disponíveis e coerentes com o instante escolhido.

## 5. Acompanhar a idade da cópia na aplicação

A tela **Saúde da instalação**, em `/operations/runtime`, também mostra a
última cópia registrada e o ensaio associado. O acesso usa a chave de métricas da
instalação; ser administrador de uma organização não concede esse acesso.

Depois de concluir um backup, publique seu status em um diretório separado:

```bash
python3 deploy/recovery.py status /secure/backups/antes-da-atualizacao \
  --output /secure/operator-status/recovery.json
```

O diretório pai precisa existir. O comando confere novamente os hashes e os
arquivos compactados, sem Docker, e substitui o JSON de forma atômica. Esse JSON
contém somente a data da cópia, a data da conferência, o hash do manifesto e,
quando fornecido, o resultado/data do ensaio. Não contém ambiente, credenciais,
nomes de clientes ou caminhos do backup. Sem um relatório associado, a tela
mostra **Sem ensaio associado**, mesmo quando a cópia é recente.

Depois do ensaio, publique novamente incluindo seu relatório:

```bash
python3 deploy/recovery.py status /secure/backups/antes-da-atualizacao \
  --drill-report /secure/backups/ensaio-restauracao.json \
  --output /secure/operator-status/recovery.json
```

O hash do manifesto precisa coincidir com o ensaio. Um relatório de outra cópia,
uma data futura ou uma aprovação incompleta são recusados. Um relatório válido
de ensaio que falhou pode ser publicado e aparece como **Ensaio não aprovado**.
Isso inclui falhas na migração candidata ou na limpeza: consulte o relatório
privado para identificar a etapa. Publicar sem `--drill-report` remove a associação
anterior, evitando atribuir um ensaio antigo a uma nova cópia.

Configure no `.env.prod`:

```dotenv
MD_METRICS_ENABLED=true
MD_RECOVERY_STATUS_FILE=/run/mad-dash-status/recovery.json
MD_BACKUP_MAX_AGE_HOURS=48
MD_RESTORE_DRILL_MAX_AGE_HOURS=720
```

Os prazos são referências iniciais de 48 horas para a cópia e 30 dias para o
ensaio, ajustáveis de 1 a 87600 horas conforme a política da instalação. Use a
autorização de métricas descrita em [self-hosting](self-hosting.md#process-activity-and-task-completion).
Monte **somente o diretório do status**, em modo de leitura, no serviço `app`;
nunca monte a pasta dos backups. Por exemplo, em um arquivo Compose adicional:

```yaml
services:
  app:
    volumes:
      - /secure/operator-status:/run/mad-dash-status:ro
```

Use esse arquivo junto do Compose de produção ao recriar o serviço `app`. Monte o
diretório, pois montar um único arquivo impede a leitura de futuras substituições
atômicas em algumas configurações. A ferramenta cria o arquivo com modo 0600:
garanta que o usuário da aplicação (UID/GID 10001 na imagem padrão) possa atravessar
o diretório e ler o arquivo. Execute a publicação com esse proprietário ou ajuste
o proprietário após cada publicação; não amplie permissões sobre os backups.

Inclua a publicação do status no seu procedimento de backup/ensaio existente.
Não há agendamento automático novo. Se a publicação falhar, o status anterior é
preservado e continua envelhecendo; conferir a saída do comando faz parte da
operação. A tela usa a data original da cópia, portanto republicar o mesmo backup
não o torna recente. Arquivo ausente, inválido, ilegível ou maior que 8 KiB aparece
como **Sem evidência válida**, sem expor detalhes do arquivo.

Essa é uma leitura de evidência publicada pelo operador, não um inventário em
tempo real: apagar uma cópia depois da conferência não é detectado pela tela.
Disponibilidade de armazenamento remoto, custódia fora do host e backups de
bancos de clientes externos continuam exigindo verificação própria. O relatório
é confiado ao operador do host; o hash vincula a cópia, mas não é uma assinatura.

## Evidência e limites

Teste reproduzível para quem mantém o projeto, usando uma imagem já compilada:

```bash
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s deploy/tests -p 'test_*.py'
PYTHONDONTWRITEBYTECODE=1 python3 deploy/tests/recovery-integration.py \
  --image minha-imagem:versao-local --report /tmp/ensaio-integracao.json
```

O teste cria seu próprio projeto Compose e dados fictícios, verifica o retorno
dos processos após o backup, restaura um dashboard publicado e uma credencial,
rejeita uma chave errada e exercita migrações candidatas sintéticas que passam e
falham. Ao final remove seus containers, redes, volumes e imagens de teste.
O [relatório de 9 de setembro](verification/recovery-2026-09-09.json) registra o
ensaio local; não representa um upgrade entre duas releases publicadas nem mede
o tempo de recuperação de uma instalação de cliente.

Conserve o relatório de cada ensaio junto do backup e repita após mudanças de
versão, armazenamento ou rotação de segredos. Falhar no ensaio é uma descoberta
útil antes de uma emergência; boot HTTP sozinho não prova recuperação dos dados.

Fundamentos: [dump consistente do PostgreSQL](https://www.postgresql.org/docs/17/app-pgdump.html) e
[redes internas do Docker](https://docs.docker.com/engine/network/).
Instalações Kubernetes e bancos externos seguem os procedimentos específicos em
[self-hosting](self-hosting.md#backup-and-restore).
