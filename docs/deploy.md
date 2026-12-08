# Implantar o servidor

O servidor (tracker) fica num host sempre ligado. O agente roda na máquina de
cada pessoa e envia só percentuais, plano e horários (ADR 0016). Esta página cobre
a imagem de container, o deploy direto numa VPS e o deploy pelo Uirapuru.

## Requisitos

- Docker com Compose no host, ou uma instalação do Uirapuru.
- Um volume persistente para `/data`: guarda `/data/tracker.db`,
  `/data/vapid.json` (chaves do Web Push) e `/data/vault/` (cofre local).
- TLS na frente ou rede privada (Tailscale/WireGuard). O servidor fala HTTP; o token
  do dispositivo e o token do operador passam por esse canal.
- Dois segredos, nunca no repositório:

```sh
# chave do cofre local: 32 bytes em base64, uma linha
openssl rand -base64 32

# senha exigida pelo setup fora de loopback: 32+ caracteres
openssl rand -hex 24
```

Sem `TRACKER_VAULT_KEY`, o cofre próprio fica fechado e nenhum login é gravado.
Sem `TRACKER_SETUP_TOKEN`, o setup fica desligado fora de loopback.

## Publicar a imagem

A imagem é publicada em `ghcr.io/lucaswilliameufrasio/ai-usage-tracker`. O workflow
`Image` constrói `linux/amd64` e `linux/arm64` quando uma tag `vX.Y.Z` é enviada;
o acionamento manual publica a tag `dev`.

Para publicar da sua máquina, sem CI:

```sh
docker buildx build --platform linux/amd64,linux/arm64 \
  -t ghcr.io/lucaswilliameufrasio/ai-usage-tracker:dev --push .
```

## Opção A: deploy direto na VPS

Na VPS, na pasta deste repositório:

```sh
export TRACKER_VAULT_KEY='...'
export TRACKER_SETUP_TOKEN='...'
docker compose -f compose.vps.yaml up -d
curl -fsS http://127.0.0.1:8787/healthz
```

A porta é publicada só em **loopback** (`127.0.0.1:8787`) por padrão. O proxy TLS
roda no mesmo host e encaminha para ela; o container fala HTTP e não deve ficar
exposto na rede. Para acessar por uma rede privada (Tailscale/WireGuard), informe
o endereço explicitamente:

```sh
TRACKER_BIND_IP='<IP privado da VPS>' docker compose -f compose.vps.yaml up -d
```

Não use `TRACKER_BIND_IP=0.0.0.0`: o Docker publica a porta direto nas interfaces e
o firewall do host não a fecha (é preciso regra em `DOCKER-USER`). O container roda
como `10001:10001`, com raiz somente leitura e o volume em `/data`.
Um volume nomeado novo herda o dono da imagem. Se você trocar por bind mount,
ajuste o dono antes: `sudo chown -R 10001:10001 /caminho/do/dados`.

Deixe TLS na frente (Caddy, nginx) ou publique só na rede privada. Para usar outra
porta no host, defina `TRACKER_PORT`.

## Opção B: deploy pelo Uirapuru

1. Grave `TRACKER_VAULT_KEY` e `TRACKER_SETUP_TOKEN` no cofre do hub (projeto →
   Variáveis). O manifesto os declara como `secure`.
2. Edite `uirapuru.toml`: troque o target (`cluster`/`gateway`), o `host` da rota e,
   se quiser, o nome do serviço. O arquivo usa `usage.example.com` como exemplo.
3. Envie o commit para a branch padrão; o hub aplica o manifesto. A rota do gateway
   encaminha para a porta `8787` do container, sem `ports:` no host.

`TAG` aceita `latest` para teste. Em produção, trave a versão (`v0.1.0`).

## Primeiro acesso

O setup fora de loopback exige o cabeçalho `X-Setup-Token`; a tela do PWA ainda não
pede esse valor. Crie a instalação pelo terminal:

```sh
curl -sS -X POST -H "X-Setup-Token: $TRACKER_SETUP_TOKEN" \
  https://seu-host/v1/setup
```

A resposta traz `operator_token`, mostrado uma única vez. Abra o PWA, cole esse
token em **Token do operador** e guarde-o. Quem perder o token e o navegador perde
o acesso por essa API.

## Apontar o agente

Na máquina da pessoa:

```sh
ai-usage setup
```

Informe o endereço do servidor (`https://seu-host` ou o IP da rede privada), gere um
código em **Dispositivos** e cole no assistente. O token do dispositivo fica em
`~/.config/ai-usage-tracker/device.token`. Trocar de servidor exige código novo e
cria uma fila nova; a fila anterior não é apagada.

## Backup, restauração e migração

Para recuperar uma instalação mesmo se o volume for perdido, guarde o snapshot
do SQLite, `vapid.json` e o diretório `vault/` juntos, fora do volume. Pare o
tracker antes de copiar para que os três correspondam ao mesmo estado.
Guarde a chave `TRACKER_VAULT_KEY` e o token do operador separadamente.
Se usar cofre externo, preserve o acesso e as referências desse backend.

```sh
umask 077
recovery=$(mktemp -d ./tracker-recovery.XXXXXXXX)
snapshot="$(basename "$recovery").db"
docker compose -f compose.vps.yaml stop tracker
docker compose -f compose.vps.yaml run --rm --no-deps tracker \
  backup --data /data --out "/data/$snapshot"
docker compose -f compose.vps.yaml cp "tracker:/data/$snapshot" "$recovery/tracker.db"
docker compose -f compose.vps.yaml cp tracker:/data/vapid.json "$recovery/vapid.json"
# Apenas para instalações com cofre local:
docker compose -f compose.vps.yaml cp tracker:/data/vault "$recovery/vault"
```

Mova o conjunto para armazenamento protegido fora do host e teste a
restauração em um diretório isolado antes de depender dele. Depois de conferir
a cópia, remova o snapshot intermediário do volume e retome o tracker.

Para restaurar, pare o tracker e preserve o volume antigo para recuperação.
Prepare um novo diretório vazio que será montado em `/data`. Com o binário
`tracker` disponível no host, restaure o snapshot nesse diretório:

```sh
tracker restore --snapshot "$recovery/tracker.db" --dest /caminho/dados-recuperados
```

Copie `vapid.json` e `vault/` do mesmo conjunto de recuperação e ajuste o
acesso para o UID/GID `10001:10001` do container. No Compose, substitua
`ai-usage-data:/data` por `/caminho/dados-recuperados:/data` e mantenha a chave
original. Confira que o diretório contém `tracker.db` antes de subir o serviço;
depois, valide `/healthz` e o histórico com o token do operador original.

Para migrar uma instalação local, pare o servidor de origem e o container de
destino. Na origem, gere um snapshot com `tracker backup --data data --out tracker-snapshot.db`
e restaure-o em um diretório de dados vazio no destino. Copie também
`vapid.json` e `vault/` da origem parada e mantenha a mesma
`TRACKER_VAULT_KEY`. Sem a chave, os logins gravados não abrem.

## Atualizar

Troque `TAG` (compose) ou a versão do manifesto e suba de novo. O processo recebe
`SIGTERM`, espera até 15 s e fecha o SQLite antes de sair.
