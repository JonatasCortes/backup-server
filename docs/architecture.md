# 🏗️ Arquitetura
 
Este documento mostra com o que o sistema é feito e onde fica cada coisa no código. Para saber o que o sistema faz, veja [functioning.md](functioning.md). Para o formato das mensagens, veja [protocol.md](protocol.md). Para as regras de código, veja [CONTRIBUTING.md](../CONTRIBUTING.md).
 
## Índice
 
* [Tecnologias](#tecnologias)
* [Estrutura de pastas do servidor](#estrutura-de-pastas-do-servidor)
* [Quem pode importar quem](#quem-pode-importar-quem)
* [Quem valida o quê](#quem-valida-o-quê)
* [Dados em disco](#dados-em-disco)
* [Simultaneidade](#simultaneidade)
* [O cliente](#o-cliente)
---
 
## Tecnologias
 
Servidor e cliente são escritos em **Go 1.22 ou mais novo**, sem CGO, para compilar em Windows, Linux e macOS com um único `go build`.
 
> [!TIP]
> **Por que Go 1.22?** O roteador de HTTP dessa versão já aceita método e parâmetros na rota (como em `PUT /v1/blobs/{hash}`), o que dispensa bibliotecas externas.
 
Usamos **somente a biblioteca padrão**:
 
| Pacote | Para quê |
|---|---|
| 🌐 `net/http` | servidor e cliente HTTP |
| 🧾 `encoding/json` | ler e escrever JSON |
| 🔐 `crypto/sha256` | calcular o hash de cada arquivo |
| 🎲 `crypto/rand` | gerar IDs e chaves aleatórios |
| 🛡️ `crypto/subtle` | comparar chaves sem que o tempo da comparação revele informação |
| 💾 `os`, `io`, `bufio`, `path/filepath` | arquivos, pastas e leitura do terminal |
| 🔄 `context`, `sync` | cancelamento e acesso simultâneo seguro |
| 📝 `log/slog` | registrar o que acontece |
| 🚩 `flag` | parâmetros e subcomandos |
| 🧪 `testing`, `net/http/httptest` | testes |
 
> [!NOTE]
> Não usar frameworks web nem bibliotecas externas. Uma dependência externa só entra com justificativa escrita no Pull Request (o que ela resolve e por que a biblioteca padrão não basta).
 
**Verificação automática:** um workflow do GitHub Actions (`.github/workflows/ci.yml`) roda `gofmt`, `go vet`, `go build` e `go test ./...` em Linux, Windows e macOS a cada Pull Request. Isso garante que o código funciona nos três sistemas sem depender da máquina de cada pessoa. No Linux e no macOS, o teste roda também com `-race`, o detector de acessos simultâneos à mesma variável (os testes de simultaneidade só têm valor com ele).
 
> [!NOTE]
> O programa **não usa CGO**: o `go build` roda com `CGO_ENABLED=0`. Só o passo de teste liga o CGO (`CGO_ENABLED=1`), porque o `-race` do Go exige. O Windows fica de fora do `-race` por depender de um compilador C; como o código é o mesmo nos três sistemas, rodar nos outros dois basta.
 
---
 
## Estrutura de pastas do servidor
 
```
backup-server/
├── README.md
├── CONTRIBUTING.md
├── docs/
│   ├── architecture.md
│   ├── functioning.md
│   └── protocol.md
├── .github/workflows/ci.yml
│
├── go.mod
├── main.go                ← parâmetros, liga tudo e encerra com Ctrl+C
├── main_test.go
├── e2e_test.go            ← teste ponta a ponta (servidor real, HTTP real)
│
├── model/                 ← tipos e regras de validação (sem disco, sem HTTP)
│   ├── errors.go
│   ├── member.go
│   ├── blob.go
│   ├── snapshot.go        ← tipos do retrato e formato do ID
│   ├── validate.go        ← regras dos campos de um retrato
│   └── *_test.go
│
├── storage/               ← tudo que lê e grava em disco
│   ├── files.go           ← gravação atômica de arquivo e criação de pastas
│   ├── paths.go           ← caminhos seguros das pastas dos membros
│   ├── members.go         ← cadastro, autenticação e remoção de membros
│   ├── blobs.go           ← guarda e lê os blobs
│   ├── snapshots.go       ← guarda e lê os retratos
│   └── *_test.go
│
├── console/               ← comandos digitados pelo anfitrião
│   ├── console.go
│   └── console_test.go
│
└── api/                   ← rotas HTTP
    ├── router.go          ← registra as rotas e as dependências
    ├── respond.go         ← respostas JSON, leitura de JSON e tradução de erros
    ├── auth.go            ← confere o cabeçalho Authorization
    ├── backup.go          ← propose, PUT blob e POST snapshots
    ├── restore.go         ← GET snapshots, GET snapshot, GET blob e DELETE snapshot
    └── *_test.go
```
 
> [!NOTE]
> Cada arquivo de teste (`_test.go`) fica na mesma pasta do arquivo que ele testa. Veja a seção **Testes** do [CONTRIBUTING.md](../CONTRIBUTING.md).
 
| Pacote | Responsabilidade |
|---|---|
| `model` | Os dados do sistema (`Member`, `FileEntry`, `Snapshot`...), os erros de negócio e as funções que dizem se um nome, hash, caminho ou ID é válido |
| `storage` | Ler e gravar tudo em disco: membros, blobs e retratos |
| `api` | Receber as requisições HTTP, conferir quem é o membro, chamar o `storage` e montar a resposta |
| `console` | Ler os comandos do anfitrião no terminal e chamar o `storage` |
 
---
 
## Quem pode importar quem
 
Esta regra evita dependências circulares e permite que várias pessoas trabalhem em paralelo. Cada seta significa "importa":
 
```mermaid
flowchart TD
    main["main.go"] --> api["api/"]
    main --> console["console/"]
    main --> storage["storage/"]
    api --> storage
    console --> storage
    api --> model["model/"]
    console --> model
    storage --> model
 
    classDef entry fill:#fde68a,stroke:#b45309,color:#000
    classDef layer fill:#bfdbfe,stroke:#1d4ed8,color:#000
    classDef disk fill:#bbf7d0,stroke:#15803d,color:#000
    classDef types fill:#e9d5ff,stroke:#7e22ce,color:#000
    class main entry
    class api,console layer
    class storage disk
    class model types
```
 
* `model` não importa nenhum outro pacote do projeto.
* `storage` importa apenas `model`.
* `api` e `console` importam `model` e `storage`, mas **nunca um ao outro**.
* `main.go` importa todos e é quem os conecta.
> [!TIP]
> Para o `api` e o `console` serem testados sem disco, cada um declara no próprio arquivo uma **interface** com só os métodos que usa do `storage` (por exemplo, `api.SnapshotStore`). O `main.go` entrega o objeto real do `storage`, e os testes entregam uma versão falsa.
 
---
 
## Quem valida o quê
 
Cada regra de formato mora em **um** lugar só, para mudar uma regra nunca exigir mexer em duas camadas:
 
| Camada | Papel na validação |
|---|---|
| `model` | **Define** as regras: `ValidName`, `ValidMemberID`, `ValidMemberKey`, `ValidHash`, `ValidSnapshotID`, `ValidFolderName`, `ValidLabel`, `ValidFilePath` e `ValidateFiles` |
| `storage` | **Aplica** as regras antes de gravar ou ler qualquer coisa e devolve `model.ErrInvalidInput` (ou `ErrInvalidHash`) quando algo está errado |
| `api` | Confere só o que o `storage` não enxerga: o cabeçalho `Authorization` e a forma do JSON (um campo **ausente** não é o mesmo que uma lista vazia). Todo `ErrInvalidInput` vira `400 INVALID_REQUEST` |
| `console` | Não valida: repassa o que foi digitado ao `storage` e traduz o erro |
 
> [!NOTE]
> A única repetição proposital é a forma da credencial na autenticação (`model.ValidMemberID` e `model.ValidMemberKey` dentro do `api`): ela garante que qualquer credencial malformada receba exatamente a mesma resposta `401`.
 
---
 
## Dados em disco
 
Tudo fica dentro da pasta `--data-dir` (padrão `./data`), com uma pasta por membro:
 
```
<data-dir>/
└── members/
    └── m_3f9a1c7e5b2d4a60/
        ├── member.json          ← cadastro do membro
        ├── blobs/
        │   └── 9f/
        │       └── 9f86d081...  ← o nome é o hash completo (64 caracteres)
        ├── snapshots/
        │   ├── snap_1.json      ← um arquivo por retrato
        │   └── snap_2.json
        └── tmp/                 ← envios em andamento (apagada ao iniciar)
```
 
`member.json`:
 
```json
{
  "id": "m_3f9a1c7e5b2d4a60",
  "name": "Ana",
  "created_at": "2026-10-16T14:00:00Z",
  "key_hash": "9b71d224bd62f3785d96d46ad3ea3d73319bfbc2890caadae2dff72519673ca7"
}
```
 
| Regra | Por quê |
|---|---|
| O servidor guarda só o **hash** da chave (`key_hash`), nunca a chave | Quem ler o disco não consegue se passar pelo membro |
| O blob fica em `blobs/<2 primeiros caracteres do hash>/<hash>` | Evita uma pasta com milhares de arquivos |
| Todo arquivo pequeno (`member.json`, retrato) é gravado em um arquivo temporário e depois renomeado | Se o computador desligar no meio, o arquivo nunca fica pela metade |
| Um blob só é movido para `blobs/` depois de o hash ser conferido | Nunca existe um blob corrompido ou incompleto |
| O caminho da pasta de um membro é montado por uma única função (`MemberDir`), que recusa IDs malformados | Impede que um ID como `../../etc` faça o servidor mexer fora da pasta de dados |
| Pastas com permissão `0700` e arquivos com `0600` | O Windows ignora esses valores |
 
---
 
## Simultaneidade
 
O servidor atende cada requisição em uma tarefa própria (*goroutine*), então vários clientes são atendidos ao mesmo tempo. Para não complicar:
 
| Dado | Como é protegido |
|---|---|
| Lista de membros em memória | um `sync.RWMutex` no registro de membros |
| Criação de retrato (escolher o próximo `snap_N` e gravar) | um `sync.Mutex` no armazenamento de retratos, só durante a criação |
| Gravação de blob | **sem trava**: cada envio usa um arquivo temporário próprio, e a renomeação final é atômica. Dois envios do mesmo blob ao mesmo tempo dão o mesmo resultado |
| Leituras de retratos e blobs | sem trava |
 
---
 
## O cliente
 
O `backup-client` fica em **outro repositório**, por organização, mas faz parte do mesmo projeto: também é Go, sem CGO e só com a biblioteca padrão, e roda nos mesmos três sistemas.
 
* O cliente **não importa código do servidor**. A única ligação entre os dois é o [protocol.md](protocol.md), que é o contrato. Os exemplos de JSON dele são válidos de verdade e podem ser copiados para os testes do cliente.
* Estrutura sugerida (a definição final fica nas issues do cliente):
```
backup-client/
├── main.go           ← escolhe o subcomando (login, backup, list, restore, delete)
├── config/           ← lê e grava o arquivo de configuração
├── scan/             ← percorre a pasta e calcula os hashes
├── httpclient/       ← fala com as rotas do protocolo
└── commands/         ← a lógica de cada subcomando
```
 
* A configuração (endereço do servidor e credencial) fica no diretório de configuração do usuário (`os.UserConfigDir()`), em um arquivo com permissão `0600`.
* As regras de [CONTRIBUTING.md](../CONTRIBUTING.md) valem também para o cliente.
