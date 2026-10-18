# 🤝 Guia de contribuição
 
Este guia reúne as convenções do `backup-client`. Ele segue o guia do `backup-server` nas regras de base (idioma, formatação, testes e fluxo de trabalho) e troca os exemplos e as regras que dependem do tipo de programa: aqui o foco são os **arquivos do usuário** e a **rede**. Ele é curto de propósito: o objetivo é que o código seja fácil de ler e de testar, sem burocracia. Antes de começar, leia também [docs/architecture.md](docs/architecture.md), que mostra onde fica cada arquivo.
 
## Índice
 
* [Idioma](#idioma)
* [Estilo do código](#estilo-do-código)
* [Testes](#testes)
* [Fluxo de trabalho](#fluxo-de-trabalho)
* [Usando IA](#usando-ia)
---
 
## Idioma
 
| 💻 Em **inglês** | 💬 Em **português** |
|---|---|
| Código: nomes, comentários, mensagens de erro e textos que o programa mostra no terminal | Issues, Pull Requests, discussões da equipe e documentos (`README.md`, `CONTRIBUTING.md` e a pasta `docs/`) |
 
---
 
## Estilo do código
 
**1. Formatação e verificação automáticas**
 
> [!IMPORTANT]
> **Regra:** antes de enviar, rode `gofmt -l .` (não deve listar nada) e `go vet ./...` (não deve apontar nada).
 
O `gofmt` reescreve o código no formato padrão do Go, então ninguém discute estilo na revisão (`gofmt -w .` corrige os arquivos). O `go vet` acha erros que o compilador aceita mas que quase sempre são bugs. A maioria dos editores roda o `gofmt` ao salvar.
 
**2. Nomes que não repetem o pacote**
 
Quem usa o código escreve o nome do pacote antes (`httpclient.Client`), então repeti-lo só polui:
 
| ❌ Evitar | ✅ Preferir |
|---|---|
| `httpclient.HTTPClient` | `httpclient.Client` |
| `config.ConfigFile` | `config.Config` |
 
Em Go, só o que começa com letra **maiúscula** é visível para outros pacotes.
 
**3. Comentários**
 
Todo item exportado (visível para outros pacotes) tem um comentário curto, em inglês, que começa pelo nome dele e diz o que ele faz. Comente o resto só quando o motivo não for óbvio.
 
```go
// Propose sends the hashes of the files to back up and returns the ones the
// server does not have yet, in the order received.
func (c *Client) Propose(ctx context.Context, hashes []string) ([]string, error)
```
 
**4. `context.Context` como primeiro parâmetro**
 
Funções que usam a rede ou que trabalham com arquivos que podem ser grandes (calcular o hash, enviar, baixar, gravar) recebem `ctx context.Context` como **primeiro** parâmetro e o repassam para o que chamam. Ele carrega o aviso de cancelamento: se a pessoa apertar `Ctrl+C` no meio de um backup de gigabytes, a função percebe e para, em vez de continuar até o fim.
 
**Exceções:** funções curtas e locais, como ler e gravar o arquivo de configuração, e funções que só mexem na memória, não recebem `ctx`, porque não há o que cancelar no meio. Nesses casos, a assinatura que a issue define é a que vale.
 
**5. Erros: devolver, nunca `panic`**
 
> [!IMPORTANT]
> **Regra:** funções devolvem o erro em vez de usar `panic`. Ao repassar um erro, acrescente contexto com `%w`. Erros enviados pelo servidor viram um tipo do pacote `httpclient`, que guarda o código do protocolo (como `NOT_FOUND`) e é reconhecido com `errors.As`. Erros fixos do próprio cliente são conferidos com `errors.Is`.
 
```go
data, err := os.ReadFile(path)
if err != nil {
    return fmt.Errorf("reading config file: %w", err)
}
```
 
O texto acrescentado descreve o que a função tentava fazer, em minúsculas e sem ponto final. Use `%w` (e não `%v`), senão o erro original se perde. Nunca reconheça um erro pelo texto da mensagem nem com `==`.
 
A mensagem que a **pessoa** vê no fim deve dizer o que aconteceu e o que fazer a respeito (por exemplo: `not logged in: run backup-client login first`). Quem lê o terminal quer saber o próximo passo, não o nome interno de uma função.
 
> [!WARNING]
> O `panic` derruba o programa e deixa a pessoa sem saber o que aconteceu. Tudo o que pode dar errado em uso normal (arquivo inexistente, servidor fora do ar, JSON inválido, disco cheio) vira um `error` devolvido.
 
**6. Saída no terminal e segredos**
 
> [!CAUTION]
> **Regra:** **nunca** escreva a chave, a credencial nem o cabeçalho `Authorization` em nenhum lugar que alguém possa copiar: tela, mensagens de erro, arquivos de teste ou issues. A credencial só existe no arquivo de configuração (permissão `0600`) e no cabeçalho enviado ao servidor.
 
Mensagens e erros são copiados e colados em conversas e issues. Quem pegar uma chave consegue baixar e apagar os backups do membro.
 
Funções que mostram algo na tela recebem os `io.Writer` de saída, em vez de escrever direto em `os.Stdout` ou `os.Stderr`, para os testes conferirem o texto. O resultado normal vai para a **saída padrão**, e os avisos e erros vão para a **saída de erros**:
 
```go
fmt.Fprintf(stdout, "snapshot %s created\n", snapshotID)
fmt.Fprintf(stderr, "warning: skipping %s (not a regular file)\n", path)
```
 
**7. Sem variáveis globais que mudam**
 
Dados que mudam durante a execução ficam dentro de uma `struct` criada por um construtor `NewX(...)`, e não em variáveis soltas fora das funções. Assim os testes não interferem uns nos outros. Variáveis de erro fixas (como `var ErrNotLoggedIn = errors.New(...)`) são exceção, pois nunca mudam.
 
**8. Cuidado com os arquivos do usuário**
 
> [!IMPORTANT]
> **Regra:** o cliente **nunca apaga** um arquivo do usuário, e só **altera** arquivos ao restaurar um retrato (sobrescrever é o comportamento documentado). Ao ler arquivos para o backup, abra-os só para leitura. Ao restaurar, grave em um arquivo temporário e só troque o arquivo final depois de conferir o hash e o tamanho, e **nunca** grave fora da pasta de destino.
 
Os detalhes estão na seção **Escrita segura ao restaurar** do [docs/architecture.md](docs/architecture.md). Um erro nessas regras é o mais grave que o cliente pode ter, porque destrói dados de quem confiou nele.
 
O cliente faz **uma coisa por vez** (um arquivo por vez). Se uma issue introduzir *goroutines*, todo dado em memória que elas compartilham precisa de um `sync.Mutex`, e os testes precisam passar com `go test -race`.
 
---
 
## Testes
 
**1. Onde ficam e como rodar**
 
O teste de `scan.go` fica em `scan_test.go`, na mesma pasta e com o mesmo `package`. Cada teste é uma função `TestAlgo(t *testing.T)`.
 
```
go test ./...                     # roda todos os testes
go test ./scan                    # roda os de uma pasta
go test -run TestScan ./...       # roda só os que têm esse trecho no nome
```
 
> [!NOTE]
> Antes de enviar, rode também `go test -race ./...` se a sua máquina permitir: ele detecta tarefas mexendo na mesma variável ao mesmo tempo. Ele exige `CGO_ENABLED=1` e um compilador C (como o `gcc`); se não tiver, não se preocupe: o workflow do GitHub roda os testes com `-race` no Linux e no macOS a cada Pull Request.
 
**2. Testes em tabela**
 
Quando uma função recebe várias entradas, liste os casos em uma tabela e percorra-a com `t.Run`, que dá um nome a cada caso:
 
```go
func TestParseCredential(t *testing.T) {
    tests := []struct {
        name string
        in   string
        ok   bool
    }{
        {"valid", "m_3f9a1c7e5b2d4a60:" + strings.Repeat("a", 32), true},
        {"no colon", "m_3f9a1c7e5b2d4a60", false},
        {"uppercase key", "m_3f9a1c7e5b2d4a60:" + strings.Repeat("A", 32), false},
    }
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            _, _, err := ParseCredential(tt.in)
            if got := err == nil; got != tt.ok {
                t.Errorf("ParseCredential(%q) error = %v, want ok = %v", tt.in, err, tt.ok)
            }
        })
    }
}
```
 
**3. Disco e rede sem efeitos colaterais**
 
* Testes de disco usam `t.TempDir()`, uma pasta temporária exclusiva do teste, apagada no fim.
* Testes que falam com o servidor usam `net/http/httptest.NewServer`, que abre um servidor de mentira em uma porta local escolhida pelo sistema: nada sai da sua máquina, e nenhum teste depende de um servidor de verdade rodando.
* **Nenhum teste pode tocar a pasta de configuração real do usuário.** O pacote `config` recebe a pasta como parâmetro, e os testes passam uma pasta temporária. Caso contrário, rodar os testes apagaria o seu `login`.
**4. O que cobrir**
 
Cubra o que importa, sem caçar todos os casos possíveis:
 
| Categoria | Exemplo |
|---|---|
| ✅ Caminho feliz | percorrer uma pasta de teste e obter o hash certo de cada arquivo |
| ❌ Erros principais | o servidor responde `401` e a mensagem manda rodar `login` de novo |
| 🚫 Entrada inválida | credencial sem `:`, endereço de servidor sem `http://`, arquivo cujo nome o protocolo não aceita |
| 🔒 Segurança do disco | restaurar recusa um caminho com `../`, e um arquivo baixado com hash errado **não** é gravado |
 
Casos de fronteira (arquivo vazio, o maior valor permitido) só quando a função tem uma regra de limite. Não é preciso testar a biblioteca padrão nem getters triviais.
 
**5. Nomes de ajudantes e de objetos falsos**
 
Todos os arquivos `_test.go` de uma pasta compartilham os mesmos nomes. Se duas pessoas criarem, em Pull Requests diferentes, uma função `fake` ou `startServer`, o código para de compilar quando os dois forem mesclados. Por isso:
 
* Dê nomes específicos aos ajudantes e aos falsos (`fakeServer`, e não `fake`). Cada issue já diz os nomes que deve usar.
* Um ajudante usado por **mais de uma** issue é escrito em uma issue **anterior**, e as outras o reaproveitam.
---
 
## Fluxo de trabalho
 
* Uma branch por issue.
* O Pull Request cita a issue (`Closes #N`) e precisa da aprovação de **outro integrante**, que deve responder em até um dia útil.
* O Pull Request só é mesclado com o workflow do GitHub (`gofmt`, `go vet` e testes nos três sistemas) verde.
* Cada issue entrega o código **junto com seus testes**.
* Dependências externas só entram com justificativa escrita no Pull Request (o que ela resolve e por que a biblioteca padrão não basta).
> [!IMPORTANT]
> **Documentação junto com o código:** o Pull Request que muda o comportamento, o protocolo ou a estrutura de pastas atualiza o documento correspondente em `docs/` **no mesmo Pull Request**.
>
> Os arquivos [docs/protocol.md](docs/protocol.md) e [docs/functioning.md](docs/functioning.md) contam a mesma coisa que os arquivos de mesmo nome do repositório do servidor, só que do ponto de vista do cliente: o foco muda, os fatos não. Qualquer mudança de comportamento ou de protocolo precisa ser feita **nos dois repositórios**, e a equipe do outro repositório precisa ser avisada.
 
Para o revisor, o checklist é curto: o código faz o que a issue pede, os testes cobrem o principal, nenhum segredo vai para a tela, e a documentação está atualizada.
 
---
 
## Usando IA
 
A equipe pode (e deve) usar IA para escrever e entender código. Combinados:
 
* **Você é responsável pelo que envia.** Leia e entenda o código gerado antes de abrir o Pull Request. Se não consegue explicar uma parte, peça à IA que explique, ou pergunte à equipe.
* **Passe o contexto certo:** cole a issue, o trecho relevante deste guia e, se mexer em mensagens HTTP, o [docs/protocol.md](docs/protocol.md). Peça para respeitar o idioma (código em inglês) e as regras de importação de [docs/architecture.md](docs/architecture.md).
* **Rode e confira:** `gofmt`, `go vet` e os testes. Código que a IA escreveu "de cabeça" costuma errar nomes de funções da biblioteca padrão ou ignorar erros.
* **Nunca cole** credenciais, chaves, o arquivo de configuração do cliente nem dados reais de backup em uma ferramenta de IA.
