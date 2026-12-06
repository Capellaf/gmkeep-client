# Eventos de baú (patch de 05/12/2026)

Mapeados com o spike no PC do Filipe em 05/12 (1º teste) e 06/12/2026 (2º teste: banco pessoal, Asset Overview e
mercado). Códigos pela tabela do Albion Data Client (commit c6edd94); mudam a cada patch, então o leitor deve se guiar
pelos nomes desta tabela e por testes com as amostras de `testdata/chest/` (ver `testdata/README.md`).

Convenções: `[n]` é a chave n dos parâmetros Photon; "×10⁴" quer dizer que o valor vem multiplicado por 10.000
(ex.: `41971617` = 4.197,16 prata).

## Sequência ao abrir um baú

1. `opRegisterToObject` (45) → `[0]` objectId do baú no mapa.
2. Cabeçalho do baú. **Um mesmo baú pode mandar os dois**: na ilha, o objeto 247 mandou `evGuildVaultInfo` e
   `evBankVaultInfo` juntos (o baú da guild e a aba pessoal do banco da ilha).
   - `evGuildVaultInfo` (412): **baú da guild**. `[0]` objectId, `[1]` local (`guildId@ownerId@@ISLAND@ilhaId` numa
     ilha), `[2]` GUIDs das abas concatenados (16 bytes cada), `[3]` nomes das abas, `[4]` ícones.
   - `evBankVaultInfo` (413): **banco pessoal**. `[1]` `playerId@cluster` (cidade) ou `ownerId@@ISLAND@ilhaId`,
     `[2]` GUIDs das abas, `[3]` nomes (a aba principal se chama `@BUILDINGS_T1_BANK`), `[4]` ícones.
   - Junto vêm `evRecoveryVaultGuildInfo` (415) / `evRecoveryVaultPlayerInfo` (414), vazios nos testes.
3. `evAccessStatus` (209) por aba: `[3]` GUID da aba, `[4]` grupos/jogadores (`@P_<guid>`, `@G_<guid>`), `[5]` papel
   (owner, coowner, user, supplier, noaccess), `[6]` nomes. Traz dados de outros jogadores: o cliente não envia.
4. Antes do attach chega um evento por item, ligado pelo objectId (ver "Itens").
5. `evAttachItemContainer` (99): conteúdo da aba aberta. `[0]` objectId do baú, `[1]` GUID do container, `[2]` GUID
   da aba, `[3]` slots: lista (`[]int64`) de objectIds de item, 0 = vazio. **Aba toda vazia chega como bytes zerados**
   (`[]uint8`, tipo diferente), não como lista. O banco da cidade tem 128 slots; a aba da guild na ilha, 500.
6. Trocar de aba: `opContainerClose` (99) + `opContainerOpen` (98, `[2]` GUID da aba) → `evDetachItemContainer` (100,
   `[0]` GUID do container) + novo `evAttachItemContainer`. Fechar o baú: `opUnRegisterFromObject` (46).

**Para o leitor:** a aba é da guild se a GUID de `[2]` do attach está entre as GUIDs de `[2]` de um `evGuildVaultInfo`;
é pessoal se está num `evBankVaultInfo`. Não dá para usar "o último cabeçalho recebido", porque os dois chegam juntos.
A GUID da aba pessoal `@BUILDINGS_T1_BANK` se repete entre cidade e ilha (`d225…` nos dois); a chave do baú precisa
do local (`[1]` do cabeçalho) + GUID da aba.

Exemplo (`testdata/chest/ilha-guild-e-banco.jsonl`, anonimizado):

```json
{"name":"evGuildVaultInfo","params":{"0":247,"1":"77eaf60e-…@33cfa756-…@@ISLAND@0dc2adce-…",
 "2":"hex:5f848332…(4 × 16 bytes)","3":["LEVAR PARA  HO","ARMAS--OFFH","VENDA","TAB 1"],"4":["icon_tag_aim",…]}}
{"name":"evAttachItemContainer","params":{"0":247,"1":"hex:…","2":"hex:<GUID da aba>","3":[264,0,0,…]}}
```

## Itens

| Evento | Código | Parâmetros |
| --- | --- | --- |
| `evNewEquipmentItem` | 30 | `[0]` objectId, `[1]` índice do item, `[2]` quantidade, `[4]` valor estimado por unidade ×10⁴, `[6]` quem fabricou, `[7]` qualidade (1 a 5), `[8]` durabilidade, `[9]` spells |
| `evNewSimpleItem` | 32 | `[0]` objectId, `[1]` índice, `[2]` quantidade, `[4]` valor estimado por unidade ×10⁴ |
| `evNewEquipmentItemLegendarySoul` | 37 | artefato com alma: `[0]` objectId, `[1]` GUID; **sem índice de item e sem `[4]`** (ver pendências) |
| `evNewJournalItem` | — | diário; sem `[4]` no teste |

- Índice → nome único pela `ao-bin-dumps/formatted/items.txt` (ex.: 7470 = `T6_MAIN_ARCANESTAFF_UNDEAD@3`,
  6463 = `T6_2H_LONGBOW_UNDEAD@2`, 772 = `T7_MEAL_PIE`; o encantamento é o `@N`).
- `[4]` é **por unidade**: o mesmo item com quantidades diferentes traz o mesmo `[4]` (índice 2005: qtd 16 e 26, ambos
  `95371`). Itens sem mercado (tokens e intransferíveis: 252, 255, 10091, 10130, 11689 no banco do teste) não trazem `[4]`.
- `[6]` (quem fabricou) e `[9]` (spells) não interessam ao GMKeep e não são enviados.

Exemplo (`testdata/chest/banco-pessoal.jsonl`):

```json
{"name":"evNewSimpleItem","params":{"0":282,"1":772,"2":1,"4":41971617}}
{"name":"evNewEquipmentItem","params":{"0":308,"1":6463,"2":1,"4":4924506164,"6":"Jogador156","7":4,"8":964850000,"9":[3012,3023,3040]}}
```

## Valor estimado de mercado

- O jogo não manda o total da aba: soma os valores por item. Total da aba = Σ `[4]` × `[2]` ÷ 10⁴.
- `[4]` é o mesmo número que o servidor devolve em `evEstimatedMarketValueUpdate` (465) para o mesmo item (índice 610:
  `117460705` nos dois). Esse evento responde a `opRequestEstimatedMarketValue` (417, `[0]` índice, `[1]` qualidade),
  que o jogo pede ao abrir o **Asset Overview** (`opAssetOverview` 520, `opAssetOverviewTabs` 521,
  `opAssetOverviewTabContent` 522). Formato: `[0]`/`[1]` índices e valores de itens sem qualidade; `[2]` índices,
  `[3]` qualidades (bytes), `[4]` valores ×10⁴ dos itens com qualidade.
- Conferência da aba "Banco" (`@BUILDINGS_T1_BANK`, 50 itens), mesma no 1º e no 2º teste: Σ `[4]` × quantidade =
  **10.291.419 prata**. A print do 1º teste mostrava 11,3 M, tirada minutos depois. **Não chegou print do mesmo momento
  no 2º teste**, então a igualdade com o "Valor est. de Mercado" segue sem conferência (pendência). Os 5 itens sem `[4]`
  são tokens, que não explicam a diferença de ~1 M.
- O conteúdo das abas no Asset Overview (`opAssetOverviewTabContent`) não apareceu decodificado: só a requisição.

## Movimentação feita pelo próprio jogador

- `opInventoryMoveItem` (30): `[1]` container de origem, `[0]` slot de origem, `[4]` container de destino, `[3]`/`[5]`
  slots, `[2]` quantidade. Confirmado por `evInventoryPutItem` (26: `[0]` objectId do item, `[1]` slot, `[2]` container).
- `opInventoryDropAll` (37): "depositar/retirar tudo", com containers de origem e destino.
- Isso só mostra o que o **próprio** jogador move; o que os outros movem só aparece na aba Log (pendência).

## Mercado (Albion Data Project)

No 2º teste o mercado **não veio criptografado**: 12 respostas de `opAuctionGetOffers` (81) com as ofertas em JSON
legível (`[0]` lista de strings `{"Id":…,"UnitPriceSilver":…,"Amount":…,"Tier":…,"AuctionType":"offer",…}`), e nenhuma
linha `encrypted` no log. Vale só para a conta do Filipe; outras contas podem receber criptografado (FAQ do AODP).

## Pendências

- **Aba Log** (`opGetChestLogs`, 157): não apareceu em nenhuma das três capturas (o 2º teste não abriu baú da guild).
  Falta: abrir a aba Log num baú da guild com itens, depositar 1, retirar 1 e abrir o Log de novo.
- **Total da aba × "Valor est. de Mercado"**: print e captura do mesmo momento.
- **Artefato com alma** (`evNewEquipmentItemLegendarySoul`): sem índice de item e sem valor; falta descobrir de onde o
  jogo tira o valor (talvez pela GUID `[1]` ou por `[6]`/`[7]`, que no teste valiam 479404 e 997160320).
- Baú do HO e baú da guild com muitos itens (o da ilha tinha 1 item).
