# Eventos do meter (patch de 05/12/2026)

Mapeados com a captura de 06/12/2026, 13:11–13:29 (PvE em mapa aberto, sozinho e com outro jogador por perto). O log
legível não tinha os eventos de vida (o spike rodou sem `-all`); tudo aqui saiu do `.raw.jsonl` decodificado de novo
com o parser do cliente: 909 `evHealthUpdate` e 172 `evHealthUpdates`. Amostra em `testdata/meter/combate.jsonl`.

Convenções: `[n]` é a chave n dos parâmetros Photon.

## Dano e cura

`evHealthUpdate` (6): uma mudança de vida.

| Chave | Tipo | Significado |
| --- | --- | --- |
| `[0]` | int64 | objectId do **alvo** |
| `[1]` | int32 | hora do servidor em ms (mesmo relógio de `evTimeSync` 159 `[0]`) |
| `[2]` | float32 | **delta**: negativo = dano, positivo = cura |
| `[3]` | float32 | vida do alvo depois; **ausente quando chega a 0** (golpe final) |
| `[4]` | uint8 | tipo do efeito: 1 ou 2 (fixo por spell; hipótese: físico/mágico), 0 sem causador |
| `[5]` | uint8 | origem: 0/1 ataque básico, 2 e 3 spell direta, 5 efeito contínuo (DoT/HoT), 6 raro, 8 sem causador |
| `[6]` | int64 | objectId de **quem causou**; ausente quando `[5]=8` |
| `[7]` | int16 | índice da spell; −1 = ataque básico |

`evHealthUpdates` (7): várias mudanças no **mesmo alvo** de uma vez. `[0]` é o alvo (um só); `[1]`, `[2]`, `[3]`,
`[6]`, `[7]` são listas paralelas; `[4]` e `[5]` vêm como bytes (um por mudança).

Exemplos (`testdata/meter/combate.jsonl`):

```json
{"name":"evHealthUpdate","params":{"0":25464,"1":21310980,"2":-25,"3":2784,"4":1,"5":1,"6":24314,"7":-1}}
{"name":"evHealthUpdates","params":{"0":25125,"1":[21315390,21315463],"2":[-354,-67],"3":[4,0],"4":"hex:0102","5":"hex:0302","6":[25464,25464],"7":[2986,2962]}}
```

Contagem na captura (1.271 mudanças): dano do próprio jogador em mob 955, de outro jogador em mob 73, de mob no
próprio jogador 199, de mob em outro jogador 9, sem causador 3; cura em si mesmo 28 (próprio) e 4 (outro). `[5]`: 5 →
509, 2 → 417, 0 → 183, 1 → 86, 3 → 72, 8 → 3, 6 → 1. `[4]` e `[5]` não mudam o que se soma; o leitor pode ignorá-los.

## Como somar

- **Dano feito** por X: Σ −`[2]` dos eventos com `[2]<0` e `[6]` = X, alvo diferente de X.
- **Cura feita** por X: Σ `[2]` dos eventos com `[2]>0` e `[6]` = X (inclui cura em si mesmo).
- **Dano recebido** por X: Σ −`[2]` dos eventos com `[2]<0` e `[0]` = X.
- objectId → nome e guild: `evNewCharacter` (outros) e `opJoin` (o próprio), formatos em `eventos-loot.md`. Os
  objectIds mudam a cada mapa; o mapeamento vale até o próximo `opJoin`.
- **Duplicatas:** 17 de 1.271 mudanças chegaram repetidas (retransmissão; até 3 vezes, com até 0,65 s de diferença na
  hora local, às vezes cruzando o segundo). No trecho da amostra, sem deduplicar a cura do próprio jogador dá 1.015;
  deduplicando, 435. Recomendação para a T-657: o hash do evento usar a hora do servidor `[1]` (ms) em vez da hora local
  arredondada: (alvo, causador, `[2]`, `[7]`, `[1]`). Entre leitores, trocar os objectIds pelos nomes; a hora do
  servidor deve ser a mesma para todos no mesmo mapa (não conferido com dois leitores).

Resultado esperado da amostra (nomes anonimizados, com deduplicação):

| Jogador | Dano feito | Cura feita | Dano recebido |
| --- | ---: | ---: | ---: |
| Jogador153 (o próprio, via `opJoin`) | 19.205 | 435 | 4.479 |
| Jogador460 (`evNewCharacter`) | 2.487 | 0 | 303 |

Sem deduplicar, Jogador153 ficaria com cura 1.015 e Jogador460 com dano recebido 356.

## Morte perto

`evKnockedDown` (165) e `evDied` (164), formatos em `eventos-loot.md`. Uma morte vista no teste.

## Pendências

- **Início da leitura no meio de um mapa:** sem `opJoin`, o objectId do próprio jogador não tem nome (na amostra, o
  25464 do primeiro trecho). Dá para ligar pelo `evOtherGrabbedLoot` (`[0]` + `[2]`) quando ele pega prata; ou o cliente
  orienta a começar a leitura antes de entrar no mapa.
- Cura em outros jogadores e luta em grupo grande (o teste não teve grupo nem ZvZ).
- Dano de invocações e de efeitos de área: se `[6]` aponta para o jogador ou para o objeto invocado.
- Golpe final: se `[2]` traz o dano inteiro ou só a vida que restava.
- Hora do servidor igual entre leitores diferentes no mesmo mapa (para deduplicar entre leitores).
- Nome da spell pelo índice `[7]` (não é necessário para o meter).
