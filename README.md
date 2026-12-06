# gmkeep-client

Cliente do [GMKeep](https://gmkeep.com) para Windows. Lê de forma **passiva** o tráfego de rede do Albion Online
(protocolo Photon, porta 5056) para alimentar o GMKeep, começando pelos baús da guild. Só lê: nunca envia, altera,
injeta ou automatiza nada no jogo, como o [Albion Data Client](https://github.com/ao-data/albiondata-client), de onde
vêm o parser Photon e a tabela de códigos (MIT).

## Estado

Onda 1: **base do cliente**. `cmd/gmkeep-client` abre pelo link da app, conecta o PC ao GMKeep, grava a leitura e envia
o lote ao parar. Os leitores (baús, loot, meter) ainda são stubs e não acrescentam nada ao lote. O spike continua em
`cmd/gmkeep-spike` (roteiro em [docs/spike-baus.md](docs/spike-baus.md)).

## Como funciona

1. **Instalação.** Ao abrir, o `.exe` se copia para `%LOCALAPPDATA%\GMKeep\gmkeep-client.exe` e registra o link
   `gmkeep://` em `HKCU\Software\Classes\gmkeep` (só para o usuário, sem administrador). Abrir uma versão nova
   substitui a cópia instalada.
2. **Conexão.** Sem token, o cliente pede o código de 6 dígitos (Ferramentas › Cliente GMKeep › Conectar este PC) numa
   janela simples e chama `POST /api/client/v1/pair`. O token fica em `%LOCALAPPDATA%\GMKeep\device.token`, cifrado
   com o DPAPI do usuário. Token recusado (`invalid_token`) é apagado e o próximo início pede um código novo.
3. **Leitura.** A app abre `gmkeep://start?session=<id>[&modes=chests,zvz]` (sem `modes`, liga todos os leitores). O
   cliente pede administrador (UAC) para o socket nativo, mostra o ícone na bandeja com "Parar leitura" e grava os
   pacotes em `%LOCALAPPDATA%\GMKeep\sessions\<id>\raw.jsonl.gz`. Manda `heartbeat` a cada 60 s; para pela bandeja,
   pela resposta `stop: true` do sinal ou quando o servidor recusa a sessão. Só uma leitura por vez.
4. **Envio.** Ao parar, chama `stop`, roda os leitores ligados sobre a gravação, monta o lote (`batch.json`, com
   `import_hash` = SHA-256 do conteúdo) e envia com gzip para `import`, repetindo com espera crescente (2 s, 4 s… até
   2 min, 6 tentativas). O que não foi enviado (ou a leitura cortada por queda do PC) vai na próxima abertura. Reenviar
   o mesmo lote manda o mesmo `import_hash`. As pastas das sessões são apagadas 7 dias depois do envio.
5. **Versão.** Toda chamada leva `X-GMKeep-Client-Version`; resposta 426 mostra o link da versão nova.

Log em `%LOCALAPPDATA%\GMKeep\gmkeep-client.log`. Flag `-base-url` (padrão `https://app.gmkeep.com`) aponta para outro
ambiente.

## Estrutura

- `cmd/gmkeep-client`: o cliente (bandeja, sem console).
- `cmd/gmkeep-spike`: gravador do spike (console).
- `internal/app`: link `gmkeep://`, instalação, registro, pareamento, interface Win32 (janela do código, bandeja).
- `internal/api`: contrato do lote e cliente HTTP de `/api/client/v1`, espelho do `docs/client-api.md` do GMKeep.
- `internal/session`: gravação, `heartbeat`, parada, leitores, lote e fila de envio.
- `internal/protocol`: mensagens Photon decodificadas, interface `Reader`, gravação e releitura dos pacotes.
- `internal/store`: token (DPAPI) e pastas das sessões.
- `internal/readers/{chest,loot,meter}`: leitores (stubs por enquanto).
- `internal/capture`: captura passiva (socket nativo do Windows ou Npcap/libpcap).
- `internal/photon`: parser Photon (do Albion Data Client).
- `internal/codes`: códigos de evento e operação do jogo (do Albion Data Client; mudam a cada patch).
- `third_party/`: licenças de terceiros.

## Desenvolvimento

- Go 1.24+. No Windows a captura padrão é o socket nativo (`SIO_RCVALL`, precisa de administrador), sem instalar nada;
  o [Npcap](https://npcap.com) é a alternativa (`-captura=npcap`). No Linux usa libpcap (só para desenvolvimento).
- `go test ./...`
- Build do cliente: `GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=0.1.0" -o dist/gmkeep-client.exe ./cmd/gmkeep-client`
- Build do spike: `GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/gmkeep-spike.exe ./cmd/gmkeep-spike`

## Release

O `.exe` sai pelo workflow `release.yml` (Actions › release › Run workflow, na `main`, com a versão `X.Y.Z`), que roda
só no runner `[self-hosted, Windows]` e só por `workflow_dispatch`. Antes, a versão precisa ter uma seção `## X.Y.Z` no
[CHANGELOG.md](CHANGELOG.md) (vira as notas do release). O workflow roda `go test ./...`, gera o `.exe` com ícone e
versão (`go-winres`, config em `winres/`), copia a árvore do commit (sem `.claude/`, `CLAUDE.md` e `.github/`) para o
repositório público `Capellaf/gmkeep-client` como um commit "release vX.Y.Z" e cria lá a tag e o release com
`gmkeep-client.exe` e `checksums.txt`. Precisa do secret `PUBLIC_REPO_TOKEN` (escrita no repositório público).

Ao abrir, o cliente consulta `GET /api/client/v1/version` (`internal/update`) e avisa "Versão nova disponível" com o
link de download: na janela quando aberto à mão e na dica do ícone da bandeja durante a leitura.

## Licença

MIT. Ver `LICENSE`.
