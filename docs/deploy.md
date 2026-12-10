# Implantar o servidor

O servidor (tracker) fica num host sempre ligado. O agente roda na máquina de
cada pessoa e envia só percentuais, plano e horários (ADR 0016). Esta página
segue a ordem do deploy: publicar a imagem, escolher VPS direta ou Uirapuru,
criar a instalação e apontar o agente.

## Pré-requisitos

- Docker com Compose no host, ou uma instalação do Uirapuru.
- Um volume persistente para `/data`: guarda `tracker.db`, `vapid.json` (chaves do
  Web Push) e `vault/` (cofre local).
- TLS na frente ou rede privada (Tailscale/WireGuard). O servidor fala HTTP; o
  token do dispositivo e o token do operador passam por esse canal.
- Dois segredos, nunca no repositório:

```sh
# chave do cofre local: 32 bytes em base64, uma linha
openssl rand -base64 32

# senha exigida pelo setup fora de loopback: 32+ caracteres
openssl rand -hex 24
```

Sem `TRACKER_VAULT_KEY`, o cofre próprio fica fechado e nenhum login é gravado.
Sem `TRACKER_SETUP_TOKEN`, o setup fica desligado fora de loopback.

## 1. Publicar a imagem

O workflow `Image` constrói `linux/amd64` e `linux/arm64` quando uma tag `vX.Y.Z`
é enviada; o acionamento manual publica a tag `dev`. Cada versão atualiza apenas
a própria tag — não existe `latest` automático, e o compose exige `TAG`.

```sh
git tag v0.6.1 && git push origin v0.6.1
```

O mesmo push dispara o `Release`, que publica os binários do agente. Para
publicar da sua máquina, sem CI:

```sh
docker buildx build --platform linux/amd64,linux/arm64 \
  -t ghcr.io/lucaswilliameufrasio/ai-usage-tracker:v0.6.1 --push .
```

O pacote do GHCR nasce **privado**. Para o host puxar sem credencial, torne o
pacote público nas configurações dele; senão autentique no host:

```sh
echo "$GHCR_TOKEN" | docker login ghcr.io -u lucaswilliameufrasio --password-stdin
```

## 2a. VPS direto

Na VPS, na pasta deste repositório:

```sh
export TAG=v0.6.1
export TRACKER_VAULT_KEY='...'
export TRACKER_SETUP_TOKEN='...'
docker compose -f compose.vps.yaml up -d
curl -fsS http://127.0.0.1:8787/healthz
```

A porta é publicada só em **loopback** (`127.0.0.1:8787`). O container fala HTTP
e não deve ficar exposto na rede; use um proxy TLS no mesmo host:

```caddy
usage.exemplo.com {
    reverse_proxy 127.0.0.1:8787
}
```

O container roda como `10001:10001`, com raiz somente leitura e o volume em
`/data`. Um volume nomeado novo herda o dono da imagem; com bind mount, ajuste
antes: `sudo chown -R 10001:10001 /caminho/do/dados`. Para outra porta no host,
defina `TRACKER_PORT`.

## 2b. Uirapuru no khazgoroth

O `uirapuru.toml` já aponta para o target `forge` (cluster `khazgoroth`, gateway
`khazgoroth-edge`), que é **arm64** — a imagem publicada em `linux/arm64` cobre
esse host.

1. Grave `TRACKER_VAULT_KEY` e `TRACKER_SETUP_TOKEN` no cofre do hub (projeto →
   Variáveis). O manifesto os declara como `secure`.
2. No `uirapuru.toml`, ajuste o `host` da rota para o endereço que já aponta para
   o gateway e troque `TAG` pelo valor publicado:

```toml
  [[service.route]]
  host = "usage.seu-dominio.com"
  path_prefix = "/"
  port = 8787
  edge = "required"

  [service.env]
  TAG = { kind = "plain", value = "v0.6.1" }
```

3. Envie o commit para a branch padrão. O hub aplica o manifesto e encaminha a
   rota para a porta `8787` do container; não há `ports:` no host.

O trigger `image` reage a novas tags `ghcr.io/lucaswilliameufrasio/ai-usage-tracker:*`
quando você quiser republicar.

## 3. Primeiro acesso

O setup fora de loopback exige o cabeçalho `X-Setup-Token`; a tela do PWA ainda
não pede esse valor. Crie a instalação pelo terminal:

```sh
curl -sS -X POST -H "X-Setup-Token: $TRACKER_SETUP_TOKEN" \
  https://usage.seu-dominio.com/v1/setup
```

A resposta traz `operator_token`, mostrado uma única vez. Abra o PWA, cole em
**Token do operador** e guarde. Quem perder o token e o navegador perde o acesso
por essa API.

## 4. Apontar o agente

Na máquina da pessoa:

```sh
ai-usage setup --reenroll
```

Informe o endereço do servidor, gere um código em **Dispositivos** e cole no
assistente. O token do dispositivo fica em `~/.config/ai-usage-tracker/device.token`.

A fila pertence ao endereço **e** ao token. O `--reenroll` cria uma fila nova; a
anterior fica preservada no arquivo e **não** é enviada para a instalação nova.
Se quiser descartá-la, apague o arquivo com o serviço parado.

### Pausar e retomar o agente

A pausa não apaga configuração, token nem fila. O serviço existe em Linux
(systemd) e macOS (launchd); no Windows não há suporte.

**Linux, systemd:**

```sh
systemctl --user disable --now ai-usage.service   # para agora e tira do login
systemctl --user enable --now ai-usage.service    # retoma
systemctl --user status ai-usage.service
journalctl --user -u ai-usage.service -f
```

**macOS, launchd** (label `dev.ai-usage.agent`, plist em
`~/Library/LaunchAgents/dev.ai-usage.agent.plist`):

```sh
launchctl bootout  gui/$(id -u)/dev.ai-usage.agent    # para agora
launchctl disable  gui/$(id -u)/dev.ai-usage.agent    # não volta no login

launchctl enable    gui/$(id -u)/dev.ai-usage.agent   # retomar
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/dev.ai-usage.agent.plist
launchctl print     gui/$(id -u)/dev.ai-usage.agent | head
```

`disable`/`enable` persistem entre sessões; `bootout`/`bootstrap` valem para a
sessão atual. Se preferir, `ai-usage service uninstall` para e remove o arquivo
do serviço; `ai-usage service install` recria.

**Sem serviço (execução manual):** `ai-usage run` em primeiro plano; `Ctrl+C`
espera o envio atual e sai. Não há nada para desabilitar.

## Backup, restauração e migração

O backup é um snapshot consistente do SQLite. Preserve junto o volume, a chave
`TRACKER_VAULT_KEY` (fora do volume) e o token do operador.

O snapshot não contém `vapid.json`, nem o cofre em `vault/`, nem a chave que abre
o cofre. Para recuperar a instalação, monte um conjunto de recuperação com as
três peças copiadas na mesma janela, sem mudança de configuração entre elas:

```sh
recovery=/caminho/protegido/fora-do-host/recovery
snapshot="tracker-$(date -u +%Y%m%dT%H%M%SZ).db"
docker compose -f compose.vps.yaml run --rm --no-deps tracker \
  backup --data /data --out "/data/$snapshot"
docker compose -f compose.vps.yaml cp "tracker:/data/$snapshot" "$recovery/tracker.db"
docker compose -f compose.vps.yaml cp tracker:/data/vapid.json "$recovery/vapid.json"
# Apenas para instalações com o cofre local:
docker compose -f compose.vps.yaml cp tracker:/data/vault "$recovery/vault"
```

Guarde o conjunto, a `TRACKER_VAULT_KEY` e o token do operador separadamente. O
volume sozinho não substitui esse conjunto, e o snapshot sozinho não reabre o
cofre. Faça um ensaio de restauração antes de depender da cópia e remova o
snapshot intermediário do volume depois de conferir que ele chegou ao destino.

A restauração só grava num diretório que ainda não tem `tracker.db`. Pare o
tracker, preserve o volume antigo e restaure o snapshot num diretório novo:

```sh
recovered=/caminho/dados-recuperados
install -d -m 0700 "$recovered"
tracker restore --snapshot "$recovery/tracker.db" --dest "$recovered"
cp "$recovery/vapid.json" "$recovered/vapid.json"
cp -a "$recovery/vault" "$recovered/vault"   # instalações com cofre local
chown -R 10001:10001 "$recovered"
```

O `tracker restore` roda com o binário da release ou com `go run ./cmd/tracker`
no host. Copie `vapid.json` e `vault/` do mesmo conjunto de recuperação; sem a
chave original, os logins gravados não abrem. Suba o serviço apontando `/data`
para o diretório restaurado, com um `compose.recovery.yaml` de sobreposição:

```yaml
services:
  tracker:
    volumes:
      - /caminho/dados-recuperados:/data
```

```sh
TAG=vX.Y.Z TRACKER_VAULT_KEY=... TRACKER_SETUP_TOKEN=... \
  docker compose -f compose.vps.yaml -f compose.recovery.yaml up -d
```

Confira que `tracker.db`, `vapid.json` e o cofre estão no diretório antes de
subir; depois valide `/healthz`, um login novo e o histórico com o token do
operador original. Não use como destino o volume que estiver em uso.

Para migrar um `data/` local, pare o container e copie `tracker.db`, `vapid.json`
e `vault/` para o volume, mantendo a mesma `TRACKER_VAULT_KEY`.

## Atualizar

Troque `TAG` (compose) ou a versão do manifesto e suba de novo. O processo recebe
`SIGTERM`, espera até 15 s e fecha o SQLite antes de sair.
