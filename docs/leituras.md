# Leituras do cliente

Decisões do Filipe (05/12/2026) e o que o tráfego já mostrou. Os eventos detalhados de cada leitura ficam em
`docs/eventos-*.md`.

## Como o cliente roda

- A app comanda: o usuário clica numa ação no GMKeep (ex.: "Sincronizar baús"), a app abre o cliente local e ele
  começa a leitura. Recomendação da sessão: link `gmkeep://sync?acao=baus&sessao=<id>` registrado pelo instalador.
- O cliente junta tudo no PC e só envia ao **finalizar** o sync (botão "Finalizar" no cliente ou na app). A app
  persiste uma vez, sem gravar em tempo real enquanto o baú é mexido.
- Integração com a app vem depois; por ora só o cliente.

## 1. Baús (leitura fechada)

Conteúdo por aba com item, quantidade, qualidade e valor estimado; guild e banco pessoal se distinguem. Detalhes em
`eventos-bau.md`. Pendente só a aba Log e a conferência do total com a print.

## 2. Mercado → Albion Data Project

- Objetivo: o mesmo cliente alimenta o AODP (fonte de preço do GMKeep), e o usuário não precisa de dois clientes.
- O Albion Data Client (MIT) já decodifica ofertas, pedidos, histórico e ouro (`opAuctionGetOffers`,
  `opAuctionGetRequests`, `opAuctionGetItemAverageStats`, `opGoldMarketGetAverageInfo`) e envia com prova de trabalho
  (PoW). Dá para portar essas operações e o envio.
- **Limites:** desde jan/2024 parte das contas recebe as ordens de mercado criptografadas; nesse caso só histórico e
  ouro chegam (FAQ do AODP). O AODP não documenta envio por cliente de terceiros; recomendação: o cliente se
  identifica como `gmkeep-client` e o Filipe avisa o AODP (Discord deles) antes de ligar o envio.

## 3. Loot logger (ZvZ)

Visto no 1º teste:
- `evNewLoot` (98): saco de loot no chão; `[3]` nome do morto, `[4]` posição.
- `evOtherGrabbedLoot` (278): alguém pegou loot; `[2]` quem pegou, `[3]` true = prata, `[5]` valor × 10.000. Falta ver
  o formato quando é item (índice e quantidade).
- Só vê o que acontece perto do jogador (alcance da tela).

## 4. Meter (ZvZ)

Visto no 1º teste: `evCastSpell` (19) e `evCastHit` (21) com quem lançou e a spell. Dano e cura vêm em
`evHealthUpdate`/`evHealthUpdates` (o spike passou a gravá-los no log legível). `evNewCharacter` (29)
liga o id do objeto ao nome e à guild.
- Só mede o que chega ao cliente (alcance da tela); numa ZvZ grande, cada jogador vê uma parte. Juntar os meters de
  vários jogadores da mesma luta melhora a cobertura (deduplicar por evento).
