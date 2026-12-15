# Brief — Backup e restauração na área administrativa do tracker

Status: proposta para revisão. Nada implementado.

Base: `main` = `origin/main` = `b86c215`. Análise anterior: aba `w2:t6Q`.

## Objetivo

Dar ao operador, dentro do próprio tracker, um caminho manual, seguro e verificável
para (1) criar um conjunto de recuperação completo da instalação e (2) restaurá-lo
num diretório novo. Sem download do banco pelo navegador, sem trocar o volume em uso
e sem depender do Uirapuru.

## Fato de partida (verificado no código)

O snapshot de SQLite não é o conjunto de recuperação. Ficam fora:

| Peça | Origem | No snapshot |
|---|---|---|
| `tracker.db` | `/data/tracker.db` | sim (`VACUUM INTO`) |
| `vapid.json` | `/data/vapid.json` | não |
| `vault/` | `/data/vault/` | não |
| `TRACKER_VAULT_KEY` | ambiente | não |
| token do operador | hash no banco; claro no navegador | só o hash |
| credenciais de backend externo | ambiente (Ciphera/HashiCorp/AWS/Infisical) | não |

Hoje existem só `tracker backup` e `tracker restore` (CLI), documentados em
`docs/deploy.md`. Não há rota `/v1/admin/*` nem tela. `restore` grava apenas em
diretório sem `tracker.db` e exige a mesma `user_version` do binário (hoje 9;
o ADR 0010 ainda cita 3).

## Decisões fechadas para esta fatia (confirmar antes de implementar)

- **D1.** Tudo no servidor. O navegador nunca recebe `tracker.db`, `vapid.json` nem
  conteúdo de `vault/`. A tela só comanda e lê metadados.
- **D2.** Conjunto gravado em `TRACKER_BACKUP_DIR`, diretório novo e obrigatório.
  Vazio ⇒ função desligada. Precisa ser gravável pelo uid do processo (10001),
  diferente de `TRACKER_DATA_DIR` e fora de `/tmp`.
- **D3.** Sem cifra e sem envio externo nesta fatia. O diretório deve ser um volume
  próprio; a cópia para fora do host continua sendo procedimento operacional.
  (Se você exigir cifra antes do primeiro uso, vira fatia 1b.)
- **D4.** Sem agendamento, sem retenção automática e sem apagar conjunto antigo.
- **D5.** Restaurar grava num diretório novo e **não** aponta o processo vivo para
  ele. A troca de volume continua no `docs/deploy.md`, com o volume antigo guardado.
- **D6.** Manifesto é o último arquivo, depois de `fsync`. Sem manifesto o conjunto
  não é listado como completo; parcial é apagado.
- **D7.** Restore só aceita a mesma `user_version` do binário. Aceitar versão menor
  (deixando o `Open` migrar) fica para depois.
- **D8.** Token do operador não é reemitido nem rotacionado por esta fatia.

## Decisões que continuam abertas (não bloqueiam a fatia 1)

1. Onde `TRACKER_BACKUP_DIR` será montado fora do host e com que periodicidade.
2. RPO/RTO aceitáveis — definem agendamento e retenção depois.
3. Se a cópia para fora do host precisa ser cifrada com chave separada da
   `TRACKER_VAULT_KEY`.
4. Se restore de versão anterior deve ser aceito com migração no `Open`.

## Jornada do operador

Rota `/recuperacao`, só com token de operador:

1. Vê o estado: backend de segredo ativo, cofre próprio aberto ou não,
   `vapid.json` presente, `user_version` e a lista de conjuntos completos.
2. Cria conjunto com a confirmação digitada `criar-conjunto`; vê id e contagens.
3. Pré-visualiza um conjunto: integridade, contagens, hashes, compatibilidade e
   avisos (vapid/vault/backend externo/versão).
4. Restaura informando diretório novo e a confirmação
   `restaurar-em-diretorio-novo`; a tela diz que o serviço em uso não mudou.

## Contrato de API (todas com `s.operator(...)`)

- `GET /v1/admin/recovery` → 200
  `{enabled, secret_backend, own_vault_open, vapid_present, user_version, sets:[{id,created_at,size_bytes,counts,user_version}]}`.
  Sem `TRACKER_BACKUP_DIR`: `enabled=false`, demais campos do ambiente, `sets=[]`.
- `POST /v1/admin/recovery/sets` corpo `{"confirm":"criar-conjunto"}` →
  201 `{id, counts}`.
  - confirmação ausente/errada → 400
  - `TRACKER_BACKUP_DIR` indefinido → 404
  - destino do snapshot já existe → 409
- `GET /v1/admin/recovery/sets/{id}` → 200 manifesto (sem segredos).
- `POST /v1/admin/recovery/sets/{id}/preview` → 200
  `{integrity_ok, user_version, compatible, counts, hashes, warnings:[...]}`.
  Só leitura.
- `POST /v1/admin/recovery/sets/{id}/restore`
  corpo `{"dest":"...","confirm":"restaurar-em-diretorio-novo"}` →
  200 `{counts}`; recusas com 400/409 e motivo estável.

Motivos estáveis de recusa: `dest_has_database`, `dest_is_live_dir`,
`dest_invalid`, `set_incomplete`, `set_version_mismatch`, `vault_missing`.

## Critérios de aceite

Cada critério é verificável isoladamente, por teste automatizado ou comando.

### Fundação e autorização

- **AC-01** Existe ADR novo (`0033-...`) registrando o conjunto de recuperação, a
  ausência de download e o limite de não trocar o volume; o ADR 0011 é citado como
  superado no ponto da tela. Verificação: arquivo existe, é referenciado em
  `docs/adr/0009-...` (lista de rotas) e no `README`/índice se houver.
- **AC-02** `GET /v1/admin/recovery` com token de operador devolve 200 e o JSON do
  contrato. Verificação: teste `internal/httpapi` comparando campos.
- **AC-03** Token de dispositivo nas cinco rotas devolve 403 e não executa efeito
  (nenhum arquivo criado em `TRACKER_BACKUP_DIR`). Verificação: teste com token de
  dispositivo + listagem do diretório.
- **AC-04** Sessão de pessoa (cookie) nas cinco rotas devolve 401. Verificação:
  teste com cookie de sessão.
- **AC-05** Sem `TRACKER_BACKUP_DIR`, `GET` devolve `enabled=false`, `sets=[]`, e
  `POST /sets` devolve 404 sem criar nada. Verificação: teste com env vazio.

### Criação do conjunto

- **AC-06** `POST /sets` com `confirm` correto cria `tracker.db` consistente
  (`VACUUM INTO`), copia `vapid.json`, copia `vault/` quando o backend ativo é o
  cofre próprio, e grava o manifesto por último. Verificação: teste que compara
  `integrity_check` e contagens com a origem e confere a ordem pelo manifesto.
- **AC-07** O manifesto contém id, instante UTC, versão do binário, `user_version`,
  contagens, hashes de cada arquivo, `kind` do backend e a lista do que ficou de
  fora. Verificação: teste de campos obrigatórios.
- **AC-08** O manifesto, a resposta HTTP e o log não contêm `TRACKER_VAULT_KEY`,
  token do operador, `private_key` do VAPID nem conteúdo de segredo. Verificação:
  teste que injeta valores sintéticos e falha se aparecerem em qualquer saída.
- **AC-09** Falha no meio da cópia (erro injetado em `vault/` ou `vapid.json`) não
  publica manifesto, remove o parcial e não lista o conjunto como completo.
  Verificação: teste com falha injetada e `GET` seguinte.
- **AC-10** Disco cheio/sem permissão no destino devolve erro estável e deixa
  `TRACKER_DATA_DIR` byte a byte igual (hash antes/depois). Verificação: teste com
  diretório somente leitura + comparação de hash.
- **AC-11** Gravação de login/e-mail/Sabiá fica bloqueada durante a cópia (lock) e
  volta a funcionar depois. Verificação: teste concorrente determinístico com canal
  de sincronização, sem `sleep`.

### Listagem e prévia

- **AC-12** `GET` lista apenas conjuntos completos, do mais novo para o mais velho,
  com contagens e tamanho. Verificação: dois conjuntos + um parcial no diretório.
- **AC-13** `GET /sets/{id}` inexistente devolve 404; id com path traversal é
  recusado. Verificação: tabela de ids inválidos.
- **AC-14** `preview` não altera nenhum arquivo do conjunto nem do diretório vivo
  (hashes e mtime idênticos antes/depois) e reporta aviso quando `vapid.json` ou
  `vault/` estão ausentes no conjunto. Verificação: teste com conjunto incompleto.

### Restauração

- **AC-15** Restore em diretório novo e vazio grava `tracker.db`, `vapid.json` e
  `vault/`, e o `store.Open` no destino devolve as mesmas contagens e
  `user_version`. Verificação: teste de ida e volta.
- **AC-16** Restore recusa destino que já tem `tracker.db` e o arquivo existente
  permanece intacto (hash igual). Verificação: teste de recusa.
- **AC-17** Restore recusa destino igual ao `TRACKER_DATA_DIR` e destino com `..`.
  Verificação: dois testes de recusa.
- **AC-18** Restore recusa conjunto incompleto e conjunto com `user_version`
  diferente, com os motivos estáveis do contrato. Verificação: testes por motivo.
- **AC-19** Falha durante o restore (erro injetado ao copiar `vault/`) remove a
  cópia parcial ou a marca inutilizável, e o diretório vivo continua com o mesmo
  hash. Verificação: teste de falha + comparação.
- **AC-20** O restore não dispara `FlushDue`: nenhuma entrega de push/e-mail é
  registrada. Verificação: teste que conta entregas antes/depois.

### Interface

- **AC-21** A rota `/recuperacao` aparece na navegação apenas para operador
  (`personView === false`) e a navegação de pessoa não a mostra. Verificação: teste
  de view em `web/src/view.test.ts` ou script de tela equivalente.
- **AC-22** Criar e restaurar exigem a confirmação digitada; sem ela o botão não
  envia e a tela explica o efeito. Verificação: teste de tela com DOM simulado.
- **AC-23** A tela não oferece download de `tracker.db`/`vapid.json` e mostra, no
  sucesso do restore, que o serviço em uso não mudou e qual passo do
  `docs/deploy.md` troca o volume. Verificação: asserção sobre o HTML renderizado.

### Documentação e gate

- **AC-24** `docs/deploy.md` ganha a seção de conjunto de recuperação pela área
  administrativa, incluindo `TRACKER_BACKUP_DIR` no Compose e o passo de troca de
  volume. Verificação: leitura do arquivo + teste de doc existente em
  `internal/deploy/docs_test.go`.
- **AC-25** O ADR 0010 deixa de citar `user_version` 3 e passa a apontar o valor
  real ou a remover o número. Verificação: grep sem ocorrência do valor obsoleto.
- **AC-26** `make quality` passa no SHA final (fmt, vet, `go test ./...`,
  `pnpm install --frozen-lockfile`, `pnpm test`, `pnpm build`). Verificação: saída
  do comando + `git rev-parse HEAD`.

## Fora de escopo

Agendamento, retenção, cifra para fora do host, envio a S3, troca automática de
volume, restore de versão antiga, rotação/reemissão do token do operador, ligar o
replicador, backup do hub do Uirapuru e de recursos gerenciados por ele.

## Riscos

- Sem cifra, o conjunto é cópia em claro de hashes, amostras e chaves de push.
  Exige volume com permissão restrita e destino final definido antes de uso real.
- O lock durante a cópia precisa cobrir login, e-mail e Sabiá; se ficar só no
  SQLite, `vapid.json` e `vault/` podem sair inconsistentes com o banco.
- `TRACKER_BACKUP_DIR` no mesmo disco não protege contra perda do host; é só o
  primeiro passo.
- A tela convive com o ADR 0011 até o ADR novo entrar; implementar antes disso
  cria contradição documentada.
