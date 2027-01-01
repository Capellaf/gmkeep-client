# GMKeep Client

Cliente do [GMKeep](https://gmkeep.com) para Windows. Ele lê o tráfego de rede do Albion Online de forma **passiva** e
envia ao GMKeep os dados que a sua guild usa: baús, desempenho na ZvZ (dano e cura) e o loot pego na luta.

## O que ele faz e o que não faz

- **Só lê.** Nunca envia, altera, injeta ou automatiza nada no jogo. Não lê a memória do jogo nem mexe nos arquivos
  dele. É a mesma abordagem do [Albion Data Client](https://github.com/ao-data/albiondata-client), de onde vêm o
  parser do protocolo e a tabela de códigos.
- **Leitura de luta e de baú, só quando você pede.** Começa pelo botão no GMKeep e termina quando você para. O resumo
  (itens dos baús, dano e cura por jogador, loot e mortes vistas) vai para a sua guild no GMKeep. Enquanto a
  leitura de luta está aberta, o cliente só avisa que continua lendo: loot, mortes, dano e contagens vão no fim. Na
  comparação com o baú da guild, cada aba vai assim que você a abre.
- **Leitura automática, enquanto estiver ligada.** Com o cliente na bandeja, ele envia ao GMKeep quem da guild está
  online, os níveis do seu Quadro do Destino, o valor e a quantidade de itens de cada banco seu (nunca quais são) e a
  pontuação da guild, quando você abre a janela da temporada.
- **Preços para a comunidade.** Também na leitura automática, as ofertas de mercado que você abre no jogo podem ir para o
  [Albion Online Data Project](https://www.albion-online-data.com), um projeto público, sem o seu nome nem o do
  personagem. Como em qualquer conexão, ele recebe o seu endereço IP.
- **O que ele vê.** O tráfego do Albion Online no seu PC, o que o jogo recebe e o que envia. O resto da rede é descartado
  na hora. A gravação da leitura fica no seu PC e é apagada 7 dias depois do envio.

## Instalação

1. Baixe o `gmkeep-client-vX.Y.Z.exe` da [última versão](https://github.com/Capellaf/gmkeep-client/releases/latest). O
   `checksums.txt` traz o SHA-256 para conferir.
2. Abra o arquivo. Como o programa não tem assinatura de código, o Windows pode mostrar o aviso do SmartScreen: clique
   em "Mais informações" e "Executar assim mesmo".
3. A janela "GMKeep: conectar este PC" pede um código. No GMKeep, abra a sua guild, entre em **Meus PCs**, clique em
   "Gerar código" e digite os 6 números na janela.
4. Pronto: você não precisa abrir o cliente de novo. Para ler, clique no GMKeep em "Ler baús agora", "Iniciar logger"
   ou no Logger, e o cliente abre sozinho.

**Início com o Windows:** a partir da 0.7.0, o cliente abre com o Windows e fica no ícone da bandeja, sem pedir
administrador. "Sair" no ícone fecha até o próximo logon; para não abrir mais, desligue "GMKeep" em Configurações ›
Aplicativos › Inicialização.

**Versão nova:** a partir da 0.7.0, o cliente se atualiza sozinho. Ele procura a versão nova um minuto depois do logon e
a cada hora, baixa o `.exe` da última versão para a própria pasta, confere o SHA-256 com o `checksums.txt` dela e a
assinatura (`.exe.sig`, Ed25519, com a chave pública que já vem no cliente) e se instala, mantendo o PC conectado. Também dá para
baixar e abrir o arquivo uma vez: ele substitui a versão instalada. Abrir um arquivo mais antigo que a versão
instalada não a substitui.

**Leitura automática:** quem liga essa opção ganha uma tarefa do Windows, "GMKeep Leitura automatica", que abre no logon
uma cópia do cliente em `Arquivos de Programas\GMKeep`. "Parar leitura" no ícone da bandeja apaga a tarefa; a pasta pode
ser apagada depois.

Cada leitura pede permissão de administrador, porque a captura usa o socket nativo do Windows. Não precisa instalar
Npcap nem outro programa.

## Compilar a partir do código

Requer Go 1.24 ou mais novo.

```
go test ./...
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o gmkeep-client.exe ./cmd/gmkeep-client
```

## Licença

MIT. Ver [LICENSE](LICENSE). O parser Photon e os códigos do jogo vêm do Albion Data Client (MIT), com a licença em
`third_party/`.
