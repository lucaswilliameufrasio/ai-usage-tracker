# ADR 0033 — Conjunto de recuperação na área administrativa

- Status: proposto
- Data: 2026-12-15
- Relacionado: ADR 0007, ADR 0009, ADR 0010, ADR 0011

## Contexto

O ADR 0010 entregou o snapshot do SQLite pelo comando `tracker backup`. O ADR 0011
recusou um botão no PWA e apontou a recuperação do produto para o replicador. O
replicador não está ligado ao processo que escuta, e o operador continua sem caminho
pela área administrativa.

O snapshot sozinho também não recupera a instalação: `vapid.json`, `vault/`, a
`TRACKER_VAULT_KEY` e o token do operador ficam fora dele. Quem restaura só o banco
reabre o histórico e perde push, logins do cofre próprio e acesso.

## Decisão

- A área administrativa ganha a rota `/recuperacao`, autenticada só pelo token de
  operador. Token de dispositivo recebe 403; sessão de pessoa não entra.
- Toda ação acontece no servidor. O navegador nunca recebe `tracker.db`,
  `vapid.json` nem o conteúdo de `vault/`; recebe só metadados.
- O conjunto de recuperação é: snapshot `VACUUM INTO` do SQLite, cópia de
  `vapid.json`, cópia de `vault/` quando o backend ativo é o cofre próprio, e um
  manifesto. O manifesto é gravado por último, depois de `fsync`. Sem manifesto o
  conjunto não é listado como completo, e um parcial é apagado.
- O manifesto traz id, instante UTC, versão do binário, `user_version`, contagens,
  hashes, `kind` do backend e a lista do que ficou de fora. Nunca traz chave,
  token nem conteúdo de segredo.
- O conjunto fica em `TRACKER_BACKUP_DIR`, obrigatório: diferente de
  `TRACKER_DATA_DIR`, fora de `/tmp` e gravável pelo uid do processo. Vazio desliga
  a função; criar conjunto responde 404.
- Nesta fatia não há cifra nem envio para fora do host. A cópia externa continua
  sendo procedimento operacional, com a chave e o token guardados à parte.
- Não há agendamento, retenção automática nem remoção de conjunto antigo.
- Restaurar grava num diretório novo, sem `tracker.db`, diferente do diretório vivo,
  com confirmação explícita. Não troca o `data dir` do processo e não chama
  `FlushDue`; a cópia restaurada não sobe sozinha nem dispara push ou e-mail.
- O restore exige a mesma `user_version` do binário. Aceitar versão anterior com
  migração no `Open` fica para depois.
- O token do operador não é reemitido nem rotacionado por esta fatia.
- Esta decisão altera o ADR 0011 no ponto que recusava um botão no PWA: a tela
  continua sem download, mas passa a existir. Acrescenta `/recuperacao` às rotas do
  ADR 0009.

## Alternativas rejeitadas

- Baixar o banco pela tela: entrega hashes de sessão e de dispositivo e chaves de
  push ao navegador, e não prova restauração.
- Usar só o snapshot do ADR 0010: não reabre cofre, login nem push.
- Apontar o processo vivo para o diretório restaurado: exige reinício, troca de
  volume e volta atrás; é operação separada, no `docs/deploy.md`.
- Cifrar já nesta fatia: formato criptográfico novo e custódia de uma chave que não
  pode viajar ao lado do arquivo, antes de existir destino externo definido.
- Agendar antes de fechar RPO/RTO: cria expectativa de proteção que a retenção ainda
  não sustenta.

## Consequências

- Enquanto o conjunto não sair do host, perder o host continua sendo perder tudo.
- O conjunto em claro contém dados sensíveis; o diretório precisa de permissão
  restrita e de um volume próprio.
- Restaurar não devolve o serviço ao ar. A troca de volume e o reinício continuam
  manuais, com o volume antigo preservado.
- Cada conjunto só restaura com o binário da mesma `user_version`.
- O ADR 0010 ainda cita `user_version` 3; o valor real hoje é 9, e a correção entra
  na implementação.

## Quando revisitar

Quando houver destino externo definido (cifra e custódia da chave), RPO/RTO
fechados (agendamento e retenção), ou restore de versão anterior com migração no
`Open`.
