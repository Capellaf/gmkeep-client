# Eventos de loot (patch de 05/12/2026)

Mapeados com as capturas de 05/12 e 06/12/2026 (2º teste: PvE em mapa aberto, baú de mob, corpos de jogadores e
prata). Os logs legíveis do 2º teste não tinham os eventos de alta frequência; tudo aqui saiu do `.raw.jsonl`
decodificado de novo com o parser do cliente. Amostras em `testdata/loot/` (ver `testdata/README.md`).

Convenções: `[n]` é a chave n dos parâmetros Photon; "×10⁴" quer dizer que o valor vem multiplicado por 10.000.

## Quem é quem

- `opJoin` (2, resposta), a cada troca de mapa: `[0]` objectId do próprio jogador, `[1]` GUID dele, `[2]` nome,
  `[58]` guild, `[79]` tag da aliança. O próprio jogador não recebe `evNewCharacter`.
- `evNewCharacter` (29): `[0]` objectId, `[1]` nome, `[7]` GUID do jogador, `[8]` guild (ausente se não tem guild),
  `[9]` GUID da guild, `[51]` tag da aliança (vazia se não tem), `[52]` GUID da aliança. Chega de novo cada vez que o
  jogador entra no alcance; o objectId vale só naquele mapa.
- `evNewMob` (123): `[0]` objectId de mob; útil para saber que o objectId não é jogador.

## Corpo de jogador e morte

- `evKnockedDown` (165): `[0]` objectId de quem caiu, `[1]` hora do servidor (ms), `[3]` nome, `[4]` objectId e `[5]`
  nome de quem derrubou.
- `evDied` (164): `[0]` posição, `[1]` objectId e `[2]` nome do morto, `[3]` guild e `[4]` GUID da guild do morto,
  `[9]` objectId, `[10]` nome, `[11]` guild e `[12]` GUID da guild de quem matou, `[7]` fama.
- `evNewLoot` (98): o corpo (saco de loot) no chão. `[0]` objectId do corpo, `[2]` objectId de quem morreu, `[3]` nome,
  `[4]` posição, `[10]`/`[23]` GUID do jogador morto, `[12]` hora da morte (ticks .NET), `[20]` GUID da guild do morto
  (bate com `[4]` do `evDied`). Ao entrar num mapa o servidor manda de novo os corpos que já estavam lá (mesmo `[0]` e
  `[12]`): deduplicar por `[0]` + `[12]`.

Exemplo (`testdata/loot/morte-e-corpo.jsonl`):

```json
{"name":"evKnockedDown","params":{"0":614344,"1":21667874,"2":614344,"3":"Jogador485","4":614344,"5":"Jogador485"}}
{"name":"evDied","params":{"0":[-22.69,48.26],"1":614344,"2":"Jogador485","3":"Guilda201","4":"hex:59e1…","9":614344,"10":"Jogador485","11":"Guilda201","12":"hex:59e1…","7":14126.805}}
{"name":"evNewLoot","params":{"0":615852,"2":614344,"3":"Jogador485","10":"hex:4359…","12":639321708407182270,"20":"hex:59e1…"}}
```

No teste o morto aparece como o próprio matador (`[9]` = `[1]`), provavelmente morte para mob; morte de jogador por
outro jogador não foi vista.

## Prata (fica de fora)

- `evOtherGrabbedLoot` (278) com `[3]=true`: alguém pegou prata. `[0]` objectId de quem pegou, `[2]` nome, `[5]` valor
  ×10⁴. Vem para o próprio jogador e para os outros por perto.
- `evTakeSilver` (62): a mesma prata. `[0]` quem pegou, `[1]` hora do servidor (ms), `[2]` objectId da prata no chão
  (`evNewSilverObject` 44), `[3]` valor ×10⁴.
- Nos três testes foram 59 `evOtherGrabbedLoot`, **todos com `[3]=true`**.

```json
{"name":"evOtherGrabbedLoot","params":{"0":556551,"2":"Jogador433","3":true,"5":160000000}}
{"name":"evTakeSilver","params":{"0":16819,"1":22003060,"2":16864,"3":3037500,"7":true,"8":27000}}
```

## Baú de mob (fica de fora)

1. `evNewLootChest` (392): `[0]` objectId do baú, `[1]` posição, `[3]`/`[4]`/`[18]` nomes internos
   (ex.: `AVALON_SMALL_SOLO_BASE`, `LOOTCHEST_REGULAR_01`). Repete enquanto o jogador está perto.
2. `opUseLootChest` (253): `[1]` objectId do baú; `evUpdateLootChest` (393) com o progresso.
3. `opRegisterToObject` (45, `[0]` baú) → `evAttachItemContainer` (99): `[0]` objectId do baú, `[1]` GUID do container,
   `[3]` objectIds dos itens; antes chegam os `evNewEquipmentItem`/`evNewSimpleItem` (formato em `eventos-bau.md`).
4. `evLootChestOpened` (394): `[0]` objectId do baú.
5. Cada item pego: `opInventoryMoveItem` (30: `[1]` container de origem, `[4]` de destino, `[5]` slot) →
   `evInventoryPutItem` (26: `[0]` objectId do item, `[2]` container de destino).

**Para o leitor:** o container é de baú de mob quando o `[0]` do attach é um objectId de `evNewLootChest`; é de corpo
quando é o `[0]` de um `evNewLoot`. Só o segundo entra no loot log.

## Loot de item (o que o leitor precisa e não foi visto)

O objetivo do loot log é "quem pegou qual item de quem". Nas capturas não houve:

- `evOtherGrabbedLoot` com `[3]=false` (item pego por qualquer pessoa, inclusive por outros);
- o próprio jogador abrindo um corpo (`evAttachItemContainer` com `[0]` = objectId de `evNewLoot`).

Loggers da comunidade leem, quando `[3]=false`: `[1]` de quem (nome do morto ou do mob), `[2]` quem pegou, `[4]` índice
do item e `[5]` quantidade. **Não confirmado aqui**; a qualidade do item não deve vir nesse evento.

## Pendências

- Formato de `evOtherGrabbedLoot` com item (`[3]=false`): chaves, de quem, índice, quantidade, qualidade.
- Abrir um corpo de jogador e pegar itens (container de `evNewLoot`), e ver outra pessoa pegando item.
- Morte de jogador por outro jogador (`evDied` com matador diferente do morto).
- Significado de `[1]` (0/1), `[22]` e `[25]` de `evNewLoot`.
