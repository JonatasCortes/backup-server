# 🤝 Guia de contribuição
 
Este guia reúne as convenções do `backup-server`. O `backup-client` tem um guia próprio, no repositório dele, que segue este nas regras de base. Ele é curto de propósito: o objetivo é que o código seja fácil de ler e de testar, sem burocracia. Antes de começar, leia também [docs/architecture.md](docs/architecture.md), que mostra onde fica cada arquivo.
 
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
| Código: nomes, comentários, mensagens de erro e de log, mensagens da API e textos que o programa mostra no terminal | Issues, Pull Requests, discussões da equipe e documentos (`README.md`, `CONTRIBUTING.md` e a pasta `docs/`) |
 
---
 
## Estilo do código
 
**1. Formatação e verificação automáticas**
 
> [!IMPORTANT]
> **Regra:** antes de enviar, rode `gofmt -l .` (não deve listar nada) e `go vet ./...` (não deve apontar nada).
 
O `gofmt` reescreve o código no formato padrão do Go, então ninguém discute estilo na revisão (`gofmt -w .` corrige os arquivos). O `go vet` acha erros que o compilador aceita mas que quase sempre são bugs. A maioria dos editores roda o `gofmt` ao salvar.
 
**2. Nomes que não repetem o pacote**
 
Quem usa o código escreve o nome do pacote antes (`storage.Blobs`), então repeti-lo só polui:
 
| ❌ Evitar | ✅ Preferir |
|---|---|
| `storage.BlobStorage` | `storage.Blobs` |
| `model.MemberModel` | `model.Member` |
 
Em Go, só o que começa com letra **maiúscula** é visível para outros pacotes.
 
**3. Comentários**
 
Todo item exportado (visível para outros pacotes) tem um comentário curto, em inglês, que começa pelo nome dele e diz o que ele faz. Comente o resto só quando o motivo não for óbvio.
 
```go
// Missing returns the hashes the member does not have yet, in the order received.
func (b *Blobs) Missing(ctx context.Context, memberID string, hashes []string) ([]string, error)
```
 
**4. `context.Context` como primeiro parâmetro**
 
Funções que fazem I/O (disco ou rede) recebem `ctx context.Context` como **primeiro** parâmetro e o repassam para o que chamam. Ele carrega o aviso de cancelamento: se o cliente fechar a conexão no meio de um envio, a função percebe e para, em vez de trabalhar para ninguém.
 
**Exceções:** funções que só mexem na memória (como `Members.List`) ou que fazem uma única gravação curta em disco local (como `WriteFileAtomic`) não recebem `ctx`, porque não há o que cancelar no meio. Nesses casos, a assinatura que a issue define é a que vale.
 
**5. Erros: devolver, nunca `panic`**
 
> [!IMPORTANT]
> **Regra:** funções devolvem o erro em vez de usar `panic`. Ao repassar um erro, acrescente contexto com `%w`. Erros de negócio ficam em `model/errors.go` e são conferidos com `errors.Is`.
 
```go
data, err := os.ReadFile(path)
if err != nil {
    return fmt.Errorf("reading member file: %w", err)
}
```
 
O texto acrescentado descreve o que a função tentava fazer, em minúsculas e sem ponto final. Use `%w` (e não `%v`), senão o erro original se perde. Para reconhecer um erro, use `errors.Is(err, model.ErrNotFound)`, nunca `==` nem o texto da mensagem.
 
> [!WARNING]
> O `panic` derruba o programa (ou corta a conexão do cliente). Tudo o que pode dar errado em uso normal (arquivo inexistente, JSON inválido, disco cheio) vira um `error` devolvido.
 
**6. Logs com `log/slog`**
 
> [!CAUTION]
> **Regra:** registre eventos com `log/slog`, e **nunca** registre chaves, credenciais, o cabeçalho `Authorization` nem o corpo de requisições de login.
 
```go
slog.Info("snapshot created", "member_id", memberID, "snapshot_id", snapshotID)
```
 
Logs são copiados e colados em conversas e issues. Quem pegar uma chave num log consegue baixar e apagar os backups do membro. O mesmo vale para a mensagem de erro que a API devolve: nunca inclua nela caminhos ou detalhes internos do servidor.
 
**7. Sem variáveis globais que mudam**
 
Dados que mudam durante a execução ficam dentro de uma `struct` criada por um construtor `NewX(...)`, e não em variáveis soltas fora das funções. Assim os testes não interferem uns nos outros. As variáveis de erro de `model/errors.go` são exceção, pois nunca mudam.
 
**8. Dados compartilhados e `sync.Mutex`**
 
> [!IMPORTANT]
> **Regra:** todo dado em memória que várias requisições podem ler ou alterar ao mesmo tempo é protegido por um `sync.Mutex` ou `sync.RWMutex`.
 
O servidor atende cada requisição em uma tarefa própria, e duas tarefas mexendo no mesmo `map` ao mesmo tempo derrubam o programa (`concurrent map writes`). O mutex é uma tranca: só uma tarefa por vez a segura. O `RWMutex` deixa muitas tarefas lerem juntas e uma só escrever.
 
```go
func (m *Members) List() []model.Member {
    m.mu.RLock()
    defer m.mu.RUnlock() // runs when the function ends, so the lock is always released
    // ...
}
```
 
Mantenha o mutex na mesma `struct` do dado que ele protege e só acesse o dado por métodos que pegam a tranca.
 
---
 
## Testes
 
**1. Onde ficam e como rodar**
 
O teste de `blobs.go` fica em `blobs_test.go`, na mesma pasta e com o mesmo `package`. Cada teste é uma função `TestAlgo(t *testing.T)`.
 
```
go test ./...                     # roda todos os testes
go test ./storage                 # roda os de uma pasta
go test -run TestBlobs ./...      # roda só os que têm esse trecho no nome
```
 
> [!NOTE]
> Antes de enviar, rode também `go test -race ./...` se a sua máquina permitir: ele detecta tarefas mexendo na mesma variável ao mesmo tempo. Ele exige `CGO_ENABLED=1` e um compilador C (como o `gcc`); se não tiver, não se preocupe: o workflow do GitHub roda os testes com `-race` no Linux e no macOS a cada Pull Request.
 
**2. Testes em tabela**
 
Quando uma função recebe várias entradas, liste os casos em uma tabela e percorra-a com `t.Run`, que dá um nome a cada caso:
 
```go
func TestValidHash(t *testing.T) {
    tests := []struct {
        name string
        hash string
        want bool
    }{
        {"valid", strings.Repeat("a", 64), true},
        {"too short", "abc", false},
        {"uppercase", strings.Repeat("A", 64), false},
    }
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            if got := ValidHash(tt.hash); got != tt.want {
                t.Errorf("ValidHash(%q) = %v, want %v", tt.hash, got, tt.want)
            }
        })
    }
}
```
 
**3. Disco e HTTP sem efeitos colaterais**
 
* Testes de disco usam `t.TempDir()`, uma pasta temporária exclusiva do teste, apagada no fim.
* Testes de rotas usam `net/http/httptest`, que simula a requisição sem abrir porta de rede.
**4. O que cobrir**
 
Cubra o que importa, sem caçar todos os casos possíveis:
 
| Categoria | Exemplo |
|---|---|
| ✅ Caminho feliz | enviar um blob válido e baixá-lo idêntico |
| ❌ Erros principais | pedir um retrato que não existe e receber `NOT_FOUND` |
| 🚫 Entrada inválida | hash com tamanho errado, JSON quebrado, caminho com `../` |
| 🔒 Isolamento | a Ana pede um blob da Bia e recebe `NOT_FOUND` |
 
Casos de fronteira (tamanho zero, o maior valor permitido) só quando a função tem uma regra de limite. Não é preciso testar a biblioteca padrão nem getters triviais.
 
**5. Nomes de ajudantes e de objetos falsos**
 
Todos os arquivos `_test.go` de uma pasta compartilham os mesmos nomes. Se duas pessoas criarem, em Pull Requests diferentes, uma função `fake` ou `startServer`, o código para de compilar quando os dois forem mesclados. Por isso:
 
* Dê nomes específicos aos ajudantes e aos falsos (`fakeBlobWriter`, e não `fake`). Cada issue já diz os nomes que deve usar.
* Um ajudante usado por **mais de uma** issue é escrito em uma issue **anterior** (por exemplo, `newTestMember`, da S04), e as outras o reaproveitam.
---
 
## Fluxo de trabalho
 
* Uma branch por issue.
* O Pull Request cita a issue (`Closes #N`) e precisa da aprovação de **outro integrante**, que deve responder em até um dia útil.
* O Pull Request só é mesclado com o workflow do GitHub (`gofmt`, `go vet` e testes nos três sistemas) verde.
* Cada issue entrega o código **junto com seus testes**.
* Dependências externas só entram com justificativa escrita no Pull Request.
> [!IMPORTANT]
> **Documentação junto com o código:** o Pull Request que muda o comportamento, o protocolo ou a estrutura de pastas atualiza o documento correspondente em `docs/` **no mesmo Pull Request**. Mudanças em [docs/protocol.md](docs/protocol.md) também precisam ser avisadas à equipe do outro repositório (servidor ou cliente).
 
Para o revisor, o checklist é curto: o código faz o que a issue pede, os testes cobrem o principal, nenhum segredo vai para o log e a documentação está atualizada.
 
---
 
## Usando IA
 
A equipe pode (e deve) usar IA para escrever e entender código. Combinados:
 
* **Você é responsável pelo que envia.** Leia e entenda o código gerado antes de abrir o Pull Request. Se não consegue explicar uma parte, peça à IA que explique, ou pergunte à equipe.
* **Passe o contexto certo:** cole a issue, o trecho relevante deste guia e, se mexer em mensagens HTTP, o [docs/protocol.md](docs/protocol.md). Peça para respeitar o idioma (código em inglês) e as regras de importação de [docs/architecture.md](docs/architecture.md).
* **Rode e confira:** `gofmt`, `go vet` e os testes. Código que a IA escreveu "de cabeça" costuma errar nomes de funções da biblioteca padrão ou ignorar erros.
* **Nunca cole** credenciais, chaves ou dados reais de backup em uma ferramenta de IA.
