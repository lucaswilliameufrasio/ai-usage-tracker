# Rastreador de uso de IA

O agente lê, na máquina do usuário, o cache ou o status line do Claude, os `rate_limits` dos rollouts do Codex e, se estiver ligado, as janelas do Antigravity pelo comando `agy`. O servidor guarda só percentuais, plano e horários de reset. O PWA mostra visão, histórico, dispositivos e alertas. Cada janela do cartão e do histórico tem a própria régua (ADR 0023). Quem administra vê uma seção por conta; cada pessoa vê só a própria (ADR 0017).

Credenciais de IA, prompts, conversas e caminhos não são enviados. O e-mail da instalação sai por Resend, MillionSend, Cloudflare Email ou Amazon SES (ADR 0024). O Sabiá não é dependência do produto público. Em Acesso, esta instalação edita um template e sincroniza com o Sabiá; a chave de deploy não volta para a tela (ADR 0019). Cobrança continua fora. O PWA mostra horários no fuso do dispositivo. O servidor guarda UTC (ADR 0021).

O MVP pessoal foi validado em 2026-10-30. Cada pessoa entra por Gitea, GitHub, Google ou Apple e vê os próprios dispositivos. O administrador configura esses logins em Acesso e continua com o token do operador. O segredo vai para o cofre selecionado e não volta para a tela. A URL de retorno é a origem da instalação mais `/v1/login/github/callback`, e o mesmo caminho com `gitea`, `google` ou `apple`.

## Executar localmente

```sh
cd web && pnpm install && pnpm build
go run ./cmd/tracker --addr 127.0.0.1:8787 --data data --web web/dist
```

Para rodar num servidor, a imagem, o `compose.vps.yaml` e o `uirapuru.toml` estão na raiz; o passo a passo está em [`docs/deploy.md`](docs/deploy.md).

Abra `http://127.0.0.1:8787` e crie a instalação. O token do operador aparece uma vez. Fora de loopback, defina `TRACKER_SETUP_TOKEN`; se a variável existir, o setup exige o cabeçalho `X-Setup-Token` também em loopback. As telas ficam em `/`, `/historico`, `/dispositivos`, `/alertas` e `/acesso`. Um endereço antigo com `#/` abre a mesma tela (ADR 0009).

No PWA, gere um código de enrolamento. No terminal, `go run ./cmd/agent run` abre o setup na primeira vez: endereço, código, Claude, Codex, Antigravity e atualização automática. Enter deixa o Antigravity e a atualização desligados. Ele propõe `~/.claude.json` e `~/.codex/sessions` e só grava o que você confirmar (ADR 0014 e ADR 0020). A configuração fica em `~/.config/ai-usage-tracker/agent.json`. O próximo `run` sem flags fica em execução e repete a cada 5 minutos. Ctrl+C espera o envio atual; o que o servidor não confirmou continua na fila (ADR 0016). Quando a fila chega a 100 itens e o servidor não aceita o lote antigo, as observações pendentes mais antigas dão lugar às novas. `ai-usage setup`, ou `go run ./cmd/agent setup`, refaz a escolha e, como o `run` com flags, envia uma vez e sai. Com o Codex configurado, o envio pergunta o limite ao comando local `codex app-server` e só usa a pasta de sessões se essa leitura falhar (ADR 0015). O agente não lê o token do Codex. Com o Antigravity ligado, cada passagem chama `agy -p /usage` e também não lê o token (ADR 0022). Para rodar em segundo plano, `ai-usage service install` registra o agente como serviço de usuário (systemd no Linux, launchd no macOS), `ai-usage service uninstall` remove só o serviço e `ai-usage service doctor` diagnostica e diz a correção (ADR 0032). `install --dry-run` mostra o arquivo e os comandos sem mudar nada. Windows não tem suporte. Para trocar o agente de servidor: gere um código em Dispositivos no servidor novo, rode `ai-usage setup`, troque o endereço em Servidor e cole o código. O token antigo só vale no servidor antigo, então ao mudar o endereço o setup pede o código de novo e substitui o token. A fila local não é apagada. Se o serviço em segundo plano estiver instalado, rode `ai-usage service install` depois para ele usar a configuração nova, e `ai-usage service doctor` para conferir. O `doctor` também pergunta ao servidor se ele aceita o token (`GET /v1/device`); servidores anteriores a esta rota respondem 404 e saem como aviso.

Os flags continuam o caminho de script. Nesse modo o agente não procura o diretório pessoal.

Cada fila pertence ao endereço **e à credencial do dispositivo**. Ao trocar de servidor ou rodar `ai-usage setup --reenroll`, o agente guarda o token e a fila anteriores separadamente. Voltar ao endereço com um token novo abre uma fila nova; para enviar as pendências antigas é preciso usar a credencial original ainda válida.

O agente recusa uma fila antiga não vazia e sem identificação. No Linux, o serviço gerado não reinicia após essa saída (código 2). Faça uma cópia privada do arquivo da fila e preserve junto seus marcadores `.owner` e `.destination`, se existirem. Só rode `ai-usage run --adopt-legacy-queue` se tiver confirmado o servidor e o token de dispositivo originais: o comando vincula a fila e tenta enviá-la. Com a configuração original salva, use apenas essa flag. Em scripts, informe `--api`, `--token-file` e `--spool` originais junto das flags de coleta. Se não souber qual era o vínculo, preserve a fila antiga e use outro arquivo para novas observações.

Se a atualização automática estiver habilitada, o agente consulta a release antes da primeira coleta e volta a consultar após seis horas, ou após 30 minutos se a tentativa falhar. Cada tentativa tem prazo de 30 segundos. Uma fila legada sem vínculo detectada na partida impede a primeira consulta. As últimas 100 observações rejeitadas ficam disponíveis para diagnóstico fora do limite de envio.

```sh
go run ./cmd/agent run
go run ./cmd/agent enroll --api http://127.0.0.1:8787 --code CODIGO --name notebook --out device.token
go run ./cmd/agent run --api http://127.0.0.1:8787 --token-file device.token --spool spool.json --claude-file CAMINHO --codex-dir DIRETORIO
```

## Instalar o binário

O script da release instala só o comando `ai-usage` em `~/.local/bin`. Ele não grava um comando chamado `agent`. O painel continua neste host. Este script não procura outra release. A atualização fica no agente, desligada por padrão; `go run` não se atualiza (ADR 0018, ADR 0020 e ADR 0025).

A primeira release foi a tag `v0.1.0` e instalava em `agent`. A `v0.2.0` muda o comando para `ai-usage`. Não houve release anterior à `v0.1.0`, e o contrato público ainda muda, então a versão fica em `0.y.z`.

```sh
curl -fsSL https://github.com/lucaswilliameufrasio/ai-usage-tracker/releases/latest/download/agent-installer.sh | sh
```

O script baixa o pacote e o `checksums.txt` da mesma release, confere o SHA256 e grava o binário. O checksum protege contra arquivo corrompido no download. Não protege contra uma release alterada por quem publica. Há pacote para Linux e macOS, em amd64 e arm64. Quem tem o código deste repositório continua com `go run ./cmd/agent`.

`data/`, `device.token`, `spool.json` e a chave VAPID ficam fora do Git. Não commite credenciais nem capturas pessoais.

O backup do SQLite é um snapshot consistente. A restauração só grava num diretório que ainda não tem `tracker.db`. Para recuperar a instalação, preserve também `data/vault/`, a chave `TRACKER_VAULT_KEY` separadamente, `data/vapid.json` e o token de operador. Faça o conjunto de recuperação com a instalação parada ou sem alterações de configuração entre as cópias. Para cofre externo, preserve o backend, as referências e o acesso fora do SQLite. Restaure os arquivos privados com acesso somente do usuário do serviço. O ensaio isolado `go test ./internal/httpapi -run TestInstallationRecovery` verifica login novo, histórico e envio de e-mail e push locais.

O SQLite usa WAL e `user_version` 9. O ensaio do replicador usa a versão publicada de `sqlite-replication-go` fixada no `go.mod`. Push e e-mail têm filas independentes de até 32 pendências, com novas tentativas por até 24 horas. O Sabiá confirma aceitação na fila, não entrega na caixa. Para receber avisos de dispositivos no Sabiá, planeje e aplique em **Acesso** a sincronização que publica `device.watch`, além do template de consumo `usage.alert`.

Em **Dispositivos**, configure a tolerância sem contato por dispositivo; zero desliga. O servidor verifica a cada minuto e avisa pelos canais da instalação. Durante o horário silencioso, reavalia a situação quando o silêncio termina: um atraso que começou e terminou nesse intervalo não gera aviso. A confirmação de retomada exige novo contato.

Em **Histórico → Comparar ciclos ou exportar CSV**, escolha conta, provedor e período (datas inclusivas, em UTC). A comparação usa até 14 dias e mostra a última leitura de cada trecho do ciclo. Se uma consulta passar de 10.000 amostras, escolha um período menor; o painel não baixa um CSV parcial.

```sh
go run ./cmd/tracker backup --data data --out snapshot.db
go run ./cmd/tracker restore --snapshot snapshot.db --dest restaurado
```

## Cofre e login

Os quatro adapters externos estão implementados e têm testes com servidores HTTP sintéticos (`internal/vault/remote_test.go`). Esses testes não comprovam acesso a uma instalação real. Configure o ambiente do servidor e selecione o backend em Acesso (ADR 0027); a troca não copia os segredos.

| Backend | Variáveis necessárias |
|---|---|
| Ciphera | `TRACKER_CIPHERA_ORIGIN`, `TRACKER_CIPHERA_PROJECT`, `TRACKER_CIPHERA_ENVIRONMENT` e `TRACKER_CIPHERA_TOKEN` ou `TRACKER_CIPHERA_SERVICE_KEY` |
| HashiCorp Vault | `TRACKER_HASHICORP_ADDR`, `TRACKER_HASHICORP_TOKEN` |
| AWS Secrets Manager | `AWS_REGION` ou `AWS_DEFAULT_REGION`, `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` e, para credenciais temporárias, `AWS_SESSION_TOKEN` |
| Infisical | `TRACKER_INFISICAL_ORIGIN`, `TRACKER_INFISICAL_PROJECT`, `TRACKER_INFISICAL_ENVIRONMENT`, `TRACKER_INFISICAL_CLIENT_ID`, `TRACKER_INFISICAL_CLIENT_SECRET` |

Para usar o cofre próprio, defina `TRACKER_VAULT_KEY` com 32 bytes em base64 fora do diretório `data/vault`. Uma chave ausente ou inválida deixa esse backend indisponível. A coleta não depende do cofre. Gravar um login exige que o backend selecionado esteja aberto.

Estas variáveis só semeiam um provedor que ainda não tem linha. Uma gravação pela interface não é reescrita no próximo arranque. Um provedor pela metade, com só o id ou só o segredo, também impede a subida.

- `TRACKER_LOGIN_GITHUB_CLIENT_ID` e `TRACKER_LOGIN_GITHUB_CLIENT_SECRET`
- `TRACKER_LOGIN_GITEA_BASE_URL`, `TRACKER_LOGIN_GITEA_CLIENT_ID` e `TRACKER_LOGIN_GITEA_CLIENT_SECRET`
- `TRACKER_LOGIN_GOOGLE_CLIENT_ID` e `TRACKER_LOGIN_GOOGLE_CLIENT_SECRET`
- `TRACKER_LOGIN_APPLE_TEAM_ID`, `TRACKER_LOGIN_APPLE_KEY_ID`, `TRACKER_LOGIN_APPLE_SERVICES_ID` e `TRACKER_LOGIN_APPLE_PRIVATE_KEY`

A chave da Apple é o arquivo `.p8`, não um JWT. Não coloque credencial de IA, prompt ou caminho nessas variáveis.

A pessoa entra pelo provedor ativo. A sessão fica num cookie por 14 dias. `Secure` entra quando o endereço já é HTTPS. Sem acesso ao segredo de login no backend selecionado, a coleta continua e o login novo falha fechado.

## Verificação

A avaliação do [OpenCode Go](docs/evidence/opencode-go.md) tem fixture sintética de cotas e resets. Não há coletor OpenCode habilitado nesta versão.

O quality gate está em `TESTING_STANDARD.md`. A jornada sintética e os limites do que não foi provado estão em `docs/evidence/slice-1.md`. O plano completo continua em `DEVELOPMENT_PLAN.md`.
