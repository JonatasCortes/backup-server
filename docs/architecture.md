# 🏗️ Arquitetura
 
Este documento mostra com o que o `backup-client` é feito e onde fica cada coisa no código. Para saber o que o sistema faz, veja [functioning.md](functioning.md). Para o formato das mensagens trocadas com o servidor, veja [protocol.md](protocol.md). Para as regras de código, veja [CONTRIBUTING.md](../CONTRIBUTING.md).
 
## Índice
 
* [Tecnologias](#tecnologias)
* [Estrutura de pastas do cliente](#estrutura-de-pastas-do-cliente)
* [Quem pode importar quem](#quem-pode-importar-quem)
* [Quem valida o quê](#quem-valida-o-quê)
* [Configuração em disco](#configuração-em-disco)
* [Como cada comando funciona por dentro](#como-cada-comando-funciona-por-dentro)
* [Escrita segura ao restaurar](#escrita-segura-ao-restaurar)
* [Mensagens e códigos de saída](#mensagens-e-códigos-de-saída)
* [O servidor](#o-servidor)
---
 
## Tecnologias
 
O cliente é escrito em **Go 1.22 ou mais novo**, sem CGO, para compilar em Windows, Linux e macOS com um único `go build`.
 
> [!TIP]
> **Por que a mesma versão do servidor?** O cliente não usa o roteador de HTTP do Go 1.22, mas manter a mesma versão nos dois repositórios deixa a equipe com uma instalação só do Go.
 
Usamos **somente a biblioteca padrão**:
 
| Pacote | Para quê |
|---|---|
| 🌐 `net/http` | falar com o servidor |
| 🧾 `encoding/json` | ler e escrever JSON (corpo das requisições e arquivo de configuração) |
| 🔐 `crypto/sha256` | calcular o hash de cada arquivo e conferir o que foi baixado |
| 💾 `os`, `io`, `io/fs`, `path/filepath` | arquivos e pastas do usuário |
| 🔄 `context` | cancelamento (`Ctrl+C` no meio de um backup) |
| 🚩 `flag` | parâmetros e subcomandos |
| 🧪 `testing`, `net/http/httptest` | testes, com um servidor de mentira em porta local |
| 🧪 `os/exec` | só no teste ponta a ponta: ligar o programa do servidor |
 
> [!NOTE]
> Não usar frameworks de linha de comando nem bibliotecas externas. Uma dependência externa só entra com justificativa escrita no Pull Request (o que ela resolve e por que a biblioteca padrão não basta).
 
**Verificação automática:** um workflow do GitHub Actions (`.github/workflows/ci.yml`) roda `gofmt`, `go vet`, `go build` e `go test ./...` em Linux, Windows e macOS a cada Pull Request. Isso garante que o código funciona nos três sistemas sem depender da máquina de cada pessoa. No Linux e no macOS, o teste roda também com `-race`, o detector de acessos simultâneos à mesma variável.
 
> [!NOTE]
> O programa **não usa CGO**: o `go build` roda com `CGO_ENABLED=0`. Só o passo de teste liga o CGO (`CGO_ENABLED=1`), porque o `-race` do Go exige. O Windows fica de fora do `-race` por depender de um compilador C; como o código é o mesmo nos três sistemas, rodar nos outros dois basta.
 
---
 
## Estrutura de pastas do cliente
 
```
backup-client/
├── README.md
├── CONTRIBUTING.md
├── docs/
│   ├── architecture.md
│   ├── functioning.md
│   └── protocol.md
├── .github/workflows/ci.yml
│
├── go.mod
├── main.go                ← escolhe o subcomando, liga tudo e devolve o código de saída
├── main_test.go
├── e2e_test.go            ← teste ponta a ponta (servidor real, cliente real)
│
├── config/                ← arquivo de configuração e formato da credencial
│   ├── config.go
│   └── *_test.go
│
├── scan/                  ← percorre a pasta e calcula os hashes
│   ├── scan.go
│   └── *_test.go
│
├── httpclient/            ← fala com as rotas do protocolo
│   ├── client.go          ← as sete rotas
│   ├── types.go           ← tipos do protocolo (arquivo, retrato, resumo)
│   ├── errors.go          ← erros do servidor como tipos Go
│   └── *_test.go
│
└── commands/              ← a lógica de cada subcomando
    ├── login.go
    ├── backup.go
    ├── list.go
    ├── delete.go
    ├── restore.go
    └── *_test.go
```
 
> [!NOTE]
> Cada arquivo de teste (`_test.go`) fica na mesma pasta do arquivo que ele testa. Veja a seção **Testes** do [CONTRIBUTING.md](../CONTRIBUTING.md).
 
| Pacote | Responsabilidade |
|---|---|
| `config` | Ler, gravar e conferir o arquivo de configuração (endereço do servidor e credencial) e o formato da credencial |
| `scan` | Percorrer uma pasta, listar só os arquivos comuns, avisar do que foi pulado e calcular o SHA-256 de cada arquivo em fluxo |
| `httpclient` | Falar com as sete rotas do protocolo: montar as requisições, enviar o cabeçalho `Authorization`, ler as respostas e transformar os erros do servidor em erros Go |
| `commands` | A lógica de cada subcomando (`login`, `backup`, `list`, `restore`, `delete`): junta os outros pacotes e escreve o resultado na tela |
| `main` | Escolher o subcomando, ler a configuração, cancelar tudo no `Ctrl+C` e devolver o código de saída |
 
---
 
## Quem pode importar quem
 
Esta regra evita dependências circulares e permite que várias pessoas trabalhem em paralelo. Cada seta significa "importa":
 
```mermaid
flowchart TD
    main["main.go"] --> commands["commands/"]
    main --> config["config/"]
    main --> httpclient["httpclient/"]
    commands --> scan["scan/"]
    commands --> httpclient
    commands --> config
 
    classDef entry fill:#fde68a,stroke:#b45309,color:#000
    classDef layer fill:#bfdbfe,stroke:#1d4ed8,color:#000
    classDef leaf fill:#bbf7d0,stroke:#15803d,color:#000
    class main entry
    class commands layer
    class config,scan,httpclient leaf
```
 
* `config`, `scan` e `httpclient` **não importam nenhum outro pacote do projeto**, nem um ao outro.
* `commands` importa os três, mas **nunca** o `main`.
* `main.go` importa todos e é quem os conecta.
> [!TIP]
> Para o `commands` ser testado sem rede e sem a pasta de configuração, ele declara no próprio arquivo uma **interface** com só os métodos que usa do `httpclient` e do `config`. O `main.go` entrega o objeto real, e os testes entregam uma versão falsa.
 
O `main.go` tem uma função `run` que recebe os argumentos e os destinos de saída e devolve o código de saída. O `main` só a chama e encerra o programa com esse código. Assim, os testes executam o programa inteiro sem precisar de um terminal de verdade. O `main` escolhe o subcomando (a primeira palavra) e entrega o resto dos argumentos à função do `commands`, que lê os próprios parâmetros com um `flag.FlagSet`.
 
---
 
## Quem valida o quê
 
O **servidor é a autoridade** sobre o formato dos dados: ele aplica todas as regras do [protocol.md](protocol.md) e recusa o que estiver errado. Como o cliente é outro repositório e não pode importar o código do servidor, ele repete só o que precisa para **agir com segurança** ou para **falhar cedo, com uma mensagem útil**:
 
| O que o cliente confere | Quando | Por quê |
|---|---|---|
| Forma da credencial (`ID:chave`) e do endereço do servidor (começa com `http://` ou `https://` e tem endereço) | no `login` | Um erro de digitação aparece na hora, e não só no primeiro backup |
| A pasta do backup existe e é uma pasta | no `backup`, antes de qualquer envio | Falhar sem ter feito nada |
| Cada caminho de arquivo é aceito pelo protocolo (sem `\`, sem caracteres de controle, até 4096 caracteres) | no `backup`, **antes** de enviar qualquer arquivo | O servidor só diria `INVALID_REQUEST`, sem dizer qual arquivo é o problema. O cliente sabe, e mostra |
| Cada caminho do retrato é seguro (relativo, sem `..`) | no `restore`, **antes** de baixar qualquer coisa | Nunca gravar fora da pasta de destino, mesmo que o servidor tenha aceitado o caminho |
| O hash e o tamanho do que foi baixado | no `restore`, antes de gravar o arquivo final | Nunca gravar um arquivo corrompido |
 
O cliente **não** repete as regras do nome da pasta (`--name`) nem do rótulo (`--label`): se o servidor recusar o retrato com `INVALID_REQUEST`, a mensagem pede para conferir esses dois valores e os nomes dos arquivos. Isso custa pouco, porque os arquivos já enviados ficam guardados no servidor e **não** são reenviados na próxima tentativa (veja o [protocol.md](protocol.md)).
 
> [!NOTE]
> Se uma regra do [protocol.md](protocol.md) mudar, as conferências do cliente que a repetem (as duas de caminho) precisam mudar junto, no mesmo Pull Request.
 
---
 
## Configuração em disco
 
A configuração é um arquivo `config.json` dentro da pasta `backup-client` do diretório de configuração do usuário (`os.UserConfigDir()`):
 
| Sistema | Caminho |
|---|---|
| Linux | `~/.config/backup-client/config.json` |
| macOS | `~/Library/Application Support/backup-client/config.json` |
| Windows | `%AppData%\backup-client\config.json` |
 
```json
{
  "server": "http://192.168.0.10:8080",
  "credential": "m_3f9a1c7e5b2d4a60:b3f1c2d4e5f60718293a4b5c6d7e8f90"
}
```
 
| Regra | Por quê |
|---|---|
| O endereço do servidor é guardado **sem a barra final** (`http://host:8080`, e não `http://host:8080/`) | As rotas começam com `/v1`, e uma barra a mais quebraria o endereço |
| A pasta é criada com permissão `0700` e o arquivo com `0600` | Só o próprio usuário lê a credencial (o Windows ignora esses valores) |
| O arquivo é gravado em um arquivo temporário e depois renomeado | Se o computador desligar no meio, o arquivo nunca fica pela metade |
| O `login` **não fala com o servidor**: só confere a forma dos dados e grava | Um endereço ou uma credencial errados aparecem no primeiro comando que falar com o servidor |
| Rodar o `login` de novo substitui o arquivo inteiro | É assim que se troca de servidor ou de credencial |
| Os outros comandos, sem o arquivo, param com `not logged in: run backup-client login first` | A mensagem diz o que fazer |
| O pacote `config` recebe o caminho da pasta como parâmetro | Os testes usam uma pasta temporária e nunca tocam a configuração real |
 
---
 
## Como cada comando funciona por dentro
 
| Comando | O que acontece |
|---|---|
| `login` | O `commands` confere a forma do endereço e da credencial e o `config` grava o arquivo |
| `backup` | **1.** o `scan` percorre a pasta e calcula o hash de cada arquivo; **2.** `POST /v1/backup/propose` com todos os hashes; **3.** `PUT /v1/blobs/{hash}` para cada hash que falta, **um por vez**; **4.** `POST /v1/snapshots` com a lista de arquivos; **5.** imprime o ID do retrato |
| `list` | `GET /v1/snapshots` (com `?folder=` se o `--folder` foi informado) e imprime uma linha por retrato |
| `delete` | `DELETE /v1/snapshots/{id}` e imprime a confirmação |
| `restore` | **1.** `GET /v1/snapshots/{id}`; **2.** confere se todos os caminhos são seguros; **3.** para cada arquivo, `GET /v1/blobs/{hash}` e a escrita segura da próxima seção |
 
Detalhes do `backup`:
 
* O `size` de cada arquivo é o número de bytes **lidos ao calcular o hash**, e não o tamanho que o sistema operacional informou, para os dois números nunca discordarem. O `mod_time` vem do sistema operacional e é enviado em UTC.
* Os caminhos são guardados com `/` como separador (`filepath.ToSlash`), relativos à pasta protegida.
* O hash é calculado lendo o arquivo em fluxo, e o arquivo é lido **de novo** no envio, sem nunca ser carregado inteiro na memória.
* Se um arquivo mudar entre o cálculo do hash e o envio, o servidor responde `INVALID_HASH`: o cliente avisa qual arquivo mudou, **para** e **não** cria o retrato. Rodar o backup de novo resolve.
* Só entram arquivos comuns. Links simbólicos e outros tipos de arquivo ficam de fora, e o cliente avisa quais foram pulados na saída de erros. Pastas vazias não entram.
* Se uma etapa falhar, nenhum retrato é criado, e os arquivos já enviados continuam no servidor.
Detalhes do `list`: cada linha mostra o ID, o nome da pasta, a data de criação **em UTC** (`2026-10-15 11:35`), a quantidade de arquivos e, se houver, o rótulo, como no exemplo do [functioning.md](functioning.md).
 
---
 
## Escrita segura ao restaurar
 
O cliente escreve arquivos no computador de quem o usa, então esta é a parte em que um erro causa mais dano. O servidor só entrega os dados: quem decide **onde** e **como** gravar é o cliente.
 
| Regra | Como |
|---|---|
| **Nada é baixado antes de conferir todos os caminhos** | Se **algum** caminho do retrato for absoluto ou tiver `..`, o restore para com erro, sem baixar nem gravar nenhum arquivo |
| **Nunca fora do destino** | O caminho do retrato (com `/`) é convertido para o separador do sistema (`filepath.FromSlash`), juntado à pasta de destino, e o resultado precisa continuar **dentro** dela (confira com `filepath.Rel`: o resultado não pode começar com `..`) |
| **Pastas que faltam são criadas** | `os.MkdirAll` com permissão `0755`. Isso vale também para a própria pasta de destino |
| **Arquivo temporário na mesma pasta do destino final** | `os.CreateTemp` na pasta do arquivo final (renomear só é um passo único dentro do mesmo disco) |
| **Conferir antes de trocar** | Enquanto grava, o cliente calcula o SHA-256 (`io.MultiWriter`) e conta os bytes. No fim, o hash precisa ser o do retrato e o tamanho precisa ser o `Content-Length` da resposta |
| **Se não conferir** | O temporário é apagado, o arquivo final **não é tocado** e o restore para com um erro que cita o arquivo |
| **Trocar** | `os.Rename` do temporário para o arquivo final, que **substitui** o que já existia |
| **Data de modificação** | `os.Chtimes` com o `mod_time` do retrato |
| **Permissões** | Os arquivos nascem com `0644` e as pastas com `0755`, ajustadas pela `umask` do sistema. As permissões originais não são guardadas (veja o [functioning.md](functioning.md#limitações-do-mvp)) |
| **Nada é apagado** | O cliente só apaga os **próprios** arquivos temporários. Os arquivos que já estavam na pasta de destino e não fazem parte do retrato ficam como estão |
| **Falha no meio** | Os arquivos já restaurados ficam, os temporários são apagados e a mensagem diz qual arquivo falhou. Rodar o restore de novo refaz tudo |
| **Nomes que só diferem em maiúsculas** | Em Windows e macOS, um sobrescreve o outro. O MVP não trata esse caso (veja o [protocol.md](protocol.md)) |
 
> [!WARNING]
> Esta regra de conferir **antes** de trocar existe para o cliente **nunca** destruir um arquivo bom do usuário por causa de um download corrompido ou interrompido. Nenhuma issue pode simplificá-la, por exemplo, gravando direto no arquivo final.
 
---
 
## Mensagens e códigos de saída
 
* Os textos que o programa mostra são em **inglês** (regra do [CONTRIBUTING.md](../CONTRIBUTING.md)).
* O resultado normal vai para a **saída padrão**. Avisos (como arquivos pulados) e erros vão para a **saída de erros**.
* O programa termina com código **0** quando tudo deu certo e **1** quando algo falhou (inclusive um uso errado dos parâmetros). `--help` mostra o texto de uso e termina com `0`.
* Se a pessoa apertar `Ctrl+C`, o `main` cancela o contexto, o comando em andamento para (apagando os temporários que criou), e o programa termina com código `1` e a mensagem `interrupted`.
* **Nenhuma mensagem, em nenhuma situação, mostra a chave nem a credencial.**
O `httpclient` transforma as respostas de erro do servidor em um tipo Go com o código do protocolo, e o `commands` as traduz em mensagens que dizem o que fazer:
 
| Situação | Mensagem (exemplo) |
|---|---|
| Nenhuma configuração gravada | `not logged in: run backup-client login first` |
| Não conseguiu conectar | `cannot reach the server at http://host:8080: <motivo>` |
| `UNAUTHORIZED` | `the server did not accept your credential: run backup-client login again` |
| `INVALID_HASH` (durante o backup) | `the file <caminho> changed while it was being backed up: run the backup again` |
| `MISSING_BLOBS` | `the server is missing files that were just uploaded: run the backup again` |
| `INVALID_REQUEST` (ao criar o retrato) | `the server refused the snapshot: check --name, --label and the file names` |
| `NOT_FOUND` | `snapshot <id> not found` |
| `INTERNAL_ERROR` | `the server failed: look at the server terminal` |
 
---
 
## O servidor
 
O `backup-server` fica em **outro repositório**, por organização, mas faz parte do mesmo projeto.
 
* O cliente **não importa código do servidor**. A única ligação entre os dois é o [protocol.md](protocol.md), que é o contrato, e os exemplos de JSON dele são válidos de verdade e podem ser copiados para os testes do cliente.
* Os testes de cada pacote usam um servidor de mentira (`httptest.NewServer`). Só o teste ponta a ponta (`e2e_test.go`) usa o servidor **de verdade**: ele liga o executável do servidor cujo caminho está na variável de ambiente `BACKUP_SERVER_BIN`, em uma porta e uma pasta de dados temporárias. Se a variável não estiver definida, o teste é **pulado**, e por isso o workflow do GitHub roda sem ele.
* [functioning.md](functioning.md) e [protocol.md](protocol.md) contam o **mesmo comportamento** e o **mesmo contrato** dos arquivos de mesmo nome do repositório do servidor, só que do ponto de vista do cliente. O foco muda, os fatos não: regras, limites, nomes, códigos e exemplos de JSON são os mesmos nos dois repositórios.
