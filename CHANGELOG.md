# Changelog

Cada versão tem uma seção `## X.Y.Z`. Um PR não escolhe a versão: põe as notas numa seção `## Unreleased` no topo
(cria se não existir), nos três arquivos (`CHANGELOG.md`, `CHANGELOG.en.md`, `CHANGELOG.es.md`). O workflow de release,
com o campo da versão vazio, troca `## Unreleased` pela próxima versão (minor se algum item não for `- Correção: …`,
senão patch), faz o commit na `main` e usa o texto das três seções como notas do GitHub Release; o GMKeep mostra a da
língua de cada jogador (ADR 0225 do GMKeep). Escreva cada item como `- Novidade` ou `- Correção: …`, em uma ou duas
frases que o jogador entenda sem saber como o cliente funciona.

## 0.19.0

- A leitura guarda a vida do inimigo também quando vários golpes caem juntos, para o GMKeep dizer com mais certeza por que um engage não matou.

## 0.18.0

- Durante a leitura, o cliente não envia mais loot, mortes nem contagens: tudo vai junto quando a leitura termina.
- O cliente informa quem está na sua PT durante a luta, para o GMKeep analisar cada engage da PT do caller.
- As leituras de ZvZ recentes, com a captura ainda no PC, são reenviadas uma vez com essa informação.

## 0.17.1

- Correção: a leitura automática abre de uma pasta protegida do Windows, que outros programas do PC não conseguem alterar.
- Correção: o ícone ao lado do relógio aparece também quando a leitura automática abre antes da barra de tarefas do Windows.

## 0.17.0

- A atualização automática só instala versão assinada pelo GMKeep: um arquivo trocado no GitHub é recusado.
- Correção: o cliente só se conecta ao GMKeep por conexão segura (https).

## 0.16.0

- O cliente informa ao GMKeep em qual servidor do Albion você está; leitura de outro servidor que não o da guild é descartada com um aviso.
- O vigia agora se chama leitura automática, como no site.

## 0.15.1

- Correção: a leitura do baú da guild acompanha o que entra e sai da aba enquanto ela está aberta; antes valia só o
  que havia na aba ao abrir.

## 0.15.0

- O cliente manda as habilidades (Q, W, E, R, D e F) de quem morre na luta, para o GMKeep mostrar na morte do
  killboard e do regear e avisar quando estão diferentes da build.

## 0.14.0

- O vigia não lê mais os baús da guild sozinho: os baús são lidos só pelo botão no site ("Ler baús agora" e "Ler o
  baú agora").

## 0.13.3

- Correção: o "Baixar" do site sempre baixa o cliente com o mesmo nome, `gmkeep-client.exe`, em vez de um arquivo com o
  número da versão.

## 0.13.2

- Correção: o vigia volta a criar a tarefa de início com o Windows, que a 0.13.1 não conseguia registrar.

## 0.13.1

- Correção: o vigia cria a tarefa de início com o Windows de outro jeito e só quando ela falta; o jeito antigo fazia o Windows
  Defender bloquear o cliente.

## 0.13.0

- Com o vigia ligado, o Quadro do Destino e o patrimônio dos seus bancos vão sozinhos para a tela Specs do GMKeep.
- Com o vigia ligado, as abas de baú da guild ligadas a um bem no Financeiro atualizam sozinhas quando você as abre.
- Com o vigia ligado, abrir a janela da temporada da guild no jogo atualiza a tela Temporada do GMKeep.
- O meter agora vai para o GMKeep só no fim da leitura, junto com o resto.

## 0.12.0

- Depois de atualizar, o aviso "GMKeep atualizado" mostra as duas primeiras novidades da versão. Clique no aviso para
  ver todas no site.

## 0.11.2

- Correção: no meter, quem trocava de arma depois da luta, enquanto outro leitor ainda lia, aparecia com a arma nova.
  Agora vai a arma mais usada na leitura.

## 0.11.1

- Meter: as leituras de ZvZ dos últimos 7 dias são enviadas de novo, sozinhas, para o GMKeep medir o desempenho pelo
  tempo em ação de cada jogador e contar puxões e paredes. Precisa do GMKeep atualizado.

## 0.11.0

- Meter: o cliente manda a vida do alvo em cada golpe e as habilidades usadas por cada jogador, para o GMKeep medir o
  desempenho por função (cura na hora certa, controle que interrompeu, dano que matou).
- Meter: as leituras de ZvZ dos últimos 7 dias são enviadas de novo, sozinhas, com esses dados. Precisa do GMKeep
  atualizado.

## 0.10.2

- Correção: depois de uma ZvZ, o "Comparar com baú" deixava o PC ocupado e o próximo logger não abria ("O cliente não
  abriu"). Agora, ao iniciar outra leitura, o "Comparar com baú" encerra na hora; as abas já lidas já foram enviadas.

## 0.10.1

- Correção: o aviso de versão nova voltou. Quando sai uma versão, a bandeja avisa "Atualizando o GMKeep" antes de
  trocar e "GMKeep atualizado" depois, e a procura por versão nova passa a ser de hora em hora.
- Correção: a vigia da guild, que fica aberta desde o logon, passa a reiniciar sozinha na versão nova depois de uma
  atualização, em vez de seguir na versão antiga até o próximo logon.

## 0.10.0

- Meter: o cliente manda quanto tempo cada jogador ficou na tela, para o "Meter viu" medir a presença e não só quem
  bateu. Quem faz a leitura passa a ter 100% quando ficou a luta toda.
- Meter: a cura passa a separar a cura efetiva (vida que de fato voltou) da cura que passou do máximo.
- Meter: a arma de quem faz a leitura aparece, inclusive quando troca de arma no meio da luta.
- Meter: as leituras de ZvZ dos últimos 7 dias são enviadas de novo, sozinhas, para o GMKeep recalcular o impacto com
  esses dados. Precisa do GMKeep atualizado.

## 0.9.3

- Meter: as leituras de ZvZ dos últimos 7 dias são enviadas de novo, sozinhas, para o GMKeep recalcular a assistência
  real, o controle que virou kill e o "Meter viu" de cada jogador. Precisa do GMKeep atualizado.

## 0.9.2

- Correção: depois que o cliente se atualiza sozinho, o aviso "baixe a versão nova" no GMKeep some na hora, sem
  precisar fazer uma leitura. Precisa do GMKeep atualizado.
- Meter: as leituras de ZvZ dos últimos 7 dias são enviadas de novo, sozinhas, para o GMKeep calcular controle e
  debuff que viraram kill, assistências reais e cobertura de cada jogador.

## 0.9.1

- Meter: as leituras de ZvZ dos últimos 7 dias são enviadas de novo, sozinhas, para o GMKeep contar os debuffs que
  faltavam (vida máxima reduzida, como o do Quebra-Reino, e os que uma habilidade aplica junto). Precisa do GMKeep
  atualizado.

## 0.9.0

- Meter: o cliente passa a mandar os efeitos que cada jogador aplica em outro (stun, silence, root, knockback, slow,
  redução de resistência, purge e outros), para o GMKeep contar controles e debuffs. Precisa do GMKeep atualizado.
- Meter ao vivo e logger avulso: os controles e debuffs também chegam durante a leitura, na luta ao vivo.
- Meter: as leituras de ZvZ dos últimos 7 dias são refeitas da captura guardada no PC e enviadas de novo, sozinhas,
  para ganhar controles e debuffs.

## 0.8.0

- Meter: o cliente manda cada golpe (quem, em quem, quando e quanto), e não só o total de cada jogador, para que o
  GMKeep junte o que vários leitores viram sem perder dado. Precisa do GMKeep atualizado.
- Meter: as leituras de ZvZ dos últimos 7 dias feitas antes da 0.7.1 são refeitas da captura guardada no PC e enviadas
  de novo, sozinhas, na primeira vez que o cliente abre.

## 0.7.1

- Meter: quem já estava na tela quando você trocava de mapa ficava sem dano, cura e dano recebido até sair e voltar
  para a sua tela; agora conta desde a entrada no mapa. Quem já estava perto quando a leitura começou passa a contar
  desde o início assim que aparece de novo no mesmo mapa, e o seu próprio dano antes da primeira troca de mapa também
  entra.
- Loot: corpos e itens que já estavam no mapa novo ao entrar não se perdem mais na troca de mapa.

## 0.7.0

- O cliente abre com o Windows e fica no ícone da bandeja, sem pedir administrador nem código. "Sair" no ícone fecha
  até o próximo logon; para não abrir mais, desligue "GMKeep" em Configurações › Aplicativos › Inicialização.
- Atualização automática: o cliente procura a versão nova depois do logon e a cada 6 horas, baixa, confere e se
  instala sozinho, e o PC continua conectado. Abrir o cliente pelo arquivo também atualiza.

## 0.6.0

- Vigia da guild: em "Vigiar a guild" (Cliente GMKeep), o cliente fica na bandeja desde o logon do Windows lendo só a
  lista de membros da guild, e a staff vê no evento quem está online no jogo e fora do ping. A lista fica completa quando
  você entra no jogo com o vigia ligado. O Windows pede administrador uma vez; "Parar leitura" na bandeja desliga o
  vigia. Se o jogo já estava aberto quando o vigia ligou, um aviso pede para trocar de personagem ou relogar, que é
  quando o jogo manda a lista inteira. Precisa do GMKeep atualizado.

## 0.5.0

- O cliente fala português, inglês e espanhol: janelas, ícone da bandeja e avisos seguem o idioma do Windows
  (português e espanhol quando o Windows está neles; inglês nos outros).

## 0.4.0

- Leitura de loot e meter ao vivo: enquanto lê, o cliente manda ao GMKeep o que viu de novo (loot, mortes e o meter)
  junto do sinal de vida, a cada 15 s, ou no intervalo que o GMKeep pedir. A tela da leitura mostra a luta enquanto
  ela acontece. Precisa do GMKeep atualizado; com o GMKeep antigo, o cliente segue como antes e manda tudo ao parar.
- O envio ao parar continua igual e é o que vale no fim: o que se perder no caminho durante a leitura entra nele.
- Baús nunca vão no envio ao vivo.

## 0.3.4

- A versão nova não apaga mais os arquivos antigos da pasta do download: na 0.3.3 isso fazia o Windows Defender acusar
  o cliente como vírus ao baixar. Ela continua substituindo a versão instalada, sem voltar para uma mais velha, e o PC
  continua conectado. Os arquivos baixados podem ser apagados à mão.

## 0.3.3

- A janela do código explica o que fazer: abrir Meus PCs na guild, gerar o código e digitar. O botão "Abrir Meus PCs"
  abre a página no navegador. Antes ela apontava para um menu que não existe mais.
- Depois de conectar, o cliente diz que não precisa ser aberto de novo e como começar uma leitura pelo GMKeep.
- Abrir uma versão nova substitui a antiga e apaga os `gmkeep-client-vX.Y.Z.exe` mais antigos da pasta do download.
  O PC continua conectado.
- Abrir um arquivo mais antigo que a versão instalada não a substitui mais.
- O cliente usa o logo do GMKeep (o escudo da app) no arquivo, nas janelas e no ícone ao lado do relógio.

## 0.3.2

- O release mostra a versão: título "GMKeep Client v0.3.2" e arquivo `gmkeep-client-v0.3.2.exe`. Depois de
  aberto, o cliente continua se instalando como `gmkeep-client.exe`.

## 0.3.1

- Iniciar uma leitura logo depois de cancelar a anterior funciona: o cliente pede à leitura em andamento para conferir
  com o GMKeep na hora e, se ela foi cancelada ou parada na página, ela termina e a nova começa (antes dava "Já há uma
  leitura em andamento" por até 1 minuto).
- Leitura cancelada ou encerrada na página bem na hora de parar mostra o aviso "Leitura encerrada no GMKeep" em vez de
  uma janela de erro.
- Quando há versão nova, o Windows avisa no começo da leitura (antes só a dica do ícone da bandeja mudava). O aviso
  passa a funcionar com o GMKeep v0.16.8, que manda a última versão.

## 0.3.0

- Loot logger e meter avulsos: ligados pelo Logger do GMKeep, o cliente lê só o que foi pedido (o loot, o meter ou os
  dois).
- "Ler o baú agora" no GMKeep abre o cliente direto na leitura do baú da guild, para comparar o loot quando quiser.
- O loot logger passa a contar os itens tirados de baú de castelo, de outpost e de baú de loot do mundo, além dos de
  corpo. Baú da guild, banco e baú de casa continuam de fora.
- O meter manda a arma principal de cada jogador que o cliente viu (menos a sua).

## 0.2.1

- Leitura que o GMKeep recusa (formato ou sessão inválida) deixa de ser reenviada toda vez que o cliente abre; uma versão
  nova do cliente tenta mais uma vez.
- Leitura cancelada no GMKeep para na hora e é apagada do PC, sem enviar nada.
- Ao terminar, o Windows avisa "Leitura enviada" ou, para quem confere o loot, "Agora abra o baú da guild para comparar
  o loot".

## 0.2.0

- Durante a leitura, o GMKeep mostra quantos loots, mortes e jogadores no meter o cliente já viu.
- Depois de parar a leitura da ZvZ, o cliente continua aberto para você abrir o baú da guild e conferir o loot: as
  abas e o conteúdo do baú da guild vão na hora para o GMKeep. O banco pessoal nunca sai do PC.

## 0.1.2

- "Conectar este PC" abre o cliente pelo link já com o código e conecta sozinho, sem digitar.
- Corrige "Conectar este PC" (erro `invalid_body`): o nome do PC ia num campo que o GMKeep não aceita.

## 0.1.1

- README do repositório público com instalação, privacidade e compilação; documentação interna fora do pacote.

## 0.1.0

- Primeira versão publicada: abre pelo link `gmkeep://`, conecta o PC com o código de 6 dígitos, grava a leitura e
  envia o lote ao parar.
- Avisa "Versão nova disponível" (com o link de download) quando o GMKeep tem uma versão mais recente.
