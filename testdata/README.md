# Amostras para os testes dos leitores

Trechos das capturas do spike (05/12 e 06/12/2026), decodificados pelo parser do cliente (`internal/photon`) e
anonimizados. Uma mensagem por linha, no formato do log legível do spike:

```json
{"t":"2026-12-06T12:53:15.401-03:00","kind":"event","code":99,"name":"evAttachItemContainer","params":{…},"types":{…}}
```

- `kind`: `event`, `request` ou `response`; `code` e `name` pela tabela `internal/codes`.
- `params`: chave Photon → valor. Bytes viram `"hex:…"`. `types` traz o tipo Go original de cada chave (`int16`,
  `int64`, `[]uint8`…), para o teste reconstruir a mensagem como o leitor a recebe.
- **Anonimização:** nomes de jogadores viram `JogadorNN`, guilds e alianças `GuildaNN`; GUIDs (blocos de 16 bytes e
  UUIDs em texto) foram trocadas por valores derivados por hash, de forma consistente (a mesma GUID vira sempre a mesma
  falsa, então as ligações entre eventos continuam valendo). Nomes de abas, índices de itens, valores e objectIds são
  os reais.

## chest/

| Arquivo | O que tem | Resultado esperado |
| --- | --- | --- |
| `banco-pessoal.jsonl` | Banco pessoal na cidade: `evBankVaultInfo` + 50 itens + attach da aba `@BUILDINGS_T1_BANK` (128 slots) | Descartado (banco pessoal). Se somado: 50 itens, Σ `[4]`×qtd = 102.914.193.985 (10.291.419,40 prata); 5 itens sem `[4]` (índices 252, 255, 10091, 10130, 11689) |
| `ilha-guild-e-banco.jsonl` | Baú da ilha que manda `evGuildVaultInfo` (4 abas) **e** `evBankVaultInfo` juntos; abre a aba pessoal, depois 3 abas da guild | Abas da guild: "TAB 1" vazia (bytes zerados), "LEVAR PARA  HO" com 1 item (Σ = 14.844.636.417 → 1.484.463,64 prata), "VENDA" vazia. A aba `@BUILDINGS_T1_BANK` (aberta 2 vezes, vazia) é descartada |

## loot/

| Arquivo | O que tem | Resultado esperado |
| --- | --- | --- |
| `prata.jsonl` | `evOtherGrabbedLoot` com `[3]=true` (de outros e do próprio) e `evTakeSilver` | Nenhum loot (prata fica de fora) |
| `morte-e-corpo.jsonl` | `evKnockedDown`, `evDied` e o `evNewLoot` do corpo do mesmo jogador | 1 morte (Jogador485, Guilda201); 1 corpo ligado pelo objectId 614344 |
| `bau-de-mob.jsonl` | Baú de mob (`evNewLootChest` 13996) aberto; 9 itens movidos para o inventário; prata pega | 9 loots de "Baú" (desde o 0.3.0 o baú de loot conta; o `opUseLootChest` marca o baú; prata fora) |

Não há amostra de item pego de corpo nem de `evOtherGrabbedLoot` com `[3]=false`: não apareceram nas capturas
(pendência em `docs/eventos-loot.md`).

## meter/

| Arquivo | O que tem | Resultado esperado |
| --- | --- | --- |
| `combate.jsonl` | Dois trechos de PvE: 13:14:46–13:15:30 (Jogador460 por perto, via `evNewCharacter`) e 13:16:30–13:18:25 (depois do `opJoin` do próprio, Jogador153); 289 `evHealthUpdate`, 65 `evHealthUpdates`, 9 mudanças repetidas | Com deduplicação: Jogador153 dano 19.205, cura 435, dano recebido 4.479; Jogador460 dano 2.487, cura 0, recebido 303. Sem deduplicar: cura de Jogador153 = 1.015 e recebido de Jogador460 = 356 |

O objectId 25464 (o próprio jogador antes do `opJoin`) aparece no primeiro trecho sem nome: o leitor não deve
atribuir esse dano a ninguém.

## roster/

| Arquivo | O que tem | Resultado esperado |
| --- | --- | --- |
| `login-e-entradas.jsonl` | Captura de 09/12/2026: `evGuildUpdate` do login, cortado em `[0]`, `[2]`, `[3]`, `[15]`, `[36]` (102 membros, 19 online); 3 `evGuildPlayerUpdated` de entrada de quem já estava online; 3 de saída (só Jogador14 estava online) | 19 online depois da lista, 18 no fim; só a saída do Jogador14 muda a lista |

