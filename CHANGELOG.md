# Changelog

Cada versão tem uma seção `## X.Y.Z`. O workflow de release usa o texto da seção da versão publicada como notas do
GitHub Release e falha se ela não existir.

## 0.1.2

- "Conectar este PC" abre o cliente pelo link já com o código e conecta sozinho, sem digitar.
- Corrige "Conectar este PC" (erro `invalid_body`): o nome do PC ia num campo que o GMKeep não aceita.

## 0.1.1

- README do repositório público com instalação, privacidade e compilação; documentação interna fora do pacote.

## 0.1.0

- Primeira versão publicada: abre pelo link `gmkeep://`, conecta o PC com o código de 6 dígitos, grava a leitura e
  envia o lote ao parar.
- Avisa "Versão nova disponível" (com o link de download) quando o GMKeep tem uma versão mais recente.
