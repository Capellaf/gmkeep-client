# Spike: eventos de baú (onda 0)

Objetivo: descobrir, no patch atual, quais mensagens do jogo trazem o conteúdo de um baú e o histórico da aba Log,
e se dá para distinguir baú da guild de banco pessoal. Sem isso não dá para fechar o schema (`chest_snapshot`,
`chest_item`, `chest_log_entry`) nem a API do cliente.

## Antes

1. Baixar `gmkeep-spike.exe` e colocar numa pasta só para ele (os arquivos de captura são gravados ao lado).
   O Windows pode mostrar o aviso do SmartScreen (o .exe não é assinado): "Mais informações" → "Executar assim mesmo".
2. **Não precisa de Npcap.** A captura padrão usa o socket nativo do Windows (`SIO_RCVALL`), que exige administrador:
   ao abrir, o programa pede a permissão (UAC) e reabre numa janela nova. Se o Firewall do Windows perguntar, permita.
3. Se a captura nativa não pegar nada (o console avisa depois de 1 minuto com "Nenhum pacote do jogo"), o plano B é o
   [Npcap](https://npcap.com/#download) com "WinPcap API-compatible Mode" marcado e rodar `gmkeep-spike.exe -captura=npcap`.
   No modo `auto` ele também cai no Npcap sozinho se o socket nativo falhar ou se você negar o administrador.

## Roteiro (uns 10 minutos)

1. Abrir o `gmkeep-spike.exe` **antes** de entrar no jogo (ou antes de trocar de mapa) e só depois entrar.
2. Para cada passo abaixo, **escrever no console o que vai fazer e teclar Enter**, e só então fazer no jogo:
   1. `banco pessoal cidade X`: abrir o seu banco numa cidade, abrir uma aba, fechar.
   2. `baú guild HO`: abrir um baú da guild no HO, rolar o conteúdo, fechar.
   3. `log baú guild HO`: no mesmo baú, abrir a aba Log.
   4. `deposito 1 item`: colocar 1 item no baú da guild e tirar de volta.
   5. `log de novo`: abrir a aba Log outra vez (deve aparecer o depósito e a retirada).
   6. `baú regear`: abrir um baú usado no regear (casa/ilha), se tiver acesso, e a aba Log dele.
3. Escrever `sair` e Enter.
4. Mandar os **dois** arquivos `gmkeep-spike-AAAAMMDD-HHMMSS.jsonl` e `.raw.jsonl` da pasta.

O console mostra a cada 15 s quantos pacotes e mensagens já gravou e ecoa as mensagens com nome de baú, container ou
item. Se ficar em "pacotes 0" com o jogo aberto, a captura não está pegando a placa certa: avise.

## O que os arquivos têm

- `.jsonl`: uma mensagem por linha (pedido, resposta ou evento), com código, nome conhecido (tabela do Albion Data
  Client), parâmetros e tipos. Movimento e vida ficam de fora (use `-all` para gravar também). Suas anotações entram
  como `"kind":"note"`.
- `.raw.jsonl`: os pacotes brutos (base64), para reprocessar se o parser mudar.
- Tudo o que o jogo trocou no período, inclusive chat e nomes de outros jogadores. Os arquivos ficam no seu PC até você
  mandar; não vão para o repositório.

## Captura nativa × Npcap

| | Socket nativo (padrão) | Npcap |
| - | - | - |
| Instalação extra | nenhuma | instalador do Npcap |
| Administrador | sim (UAC a cada abertura) | não |
| Firewall | pode bloquear a entrada; permitir quando perguntar | não interfere |
| Alcance | só IPv4 (o Albion usa IPv4) | IPv4 |

O spike também responde se o socket nativo basta no PC real: o arquivo registra a captura usada (`"kind":"capture"`).

## O que sai do spike

- Códigos e parâmetros de: abrir container (conteúdo e slots), itens dentro dele, log do baú.
- Se o tipo do container separa banco pessoal × baú da guild (privacidade).
- Um registro desses eventos em `docs/eventos-bau.md` e uma amostra anonimizada em `testdata/` para os testes do parser.
