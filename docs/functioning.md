# 🗄️ Funcionamento do sistema
 
Este documento explica, sem entrar em código, o que o sistema faz e para quê: o servidor (`backup-server`) e o cliente (`backup-client`). Os formatos exatos das mensagens estão em [protocol.md](protocol.md), e a organização do código está em [architecture.md](architecture.md).
 
## Índice
 
* [Para que serve](#para-que-serve)
* [Quem usa](#quem-usa)
* [Membros e credenciais](#membros-e-credenciais)
* [Como o conteúdo é guardado](#como-o-conteúdo-é-guardado)
* [Retratos](#retratos)
* [Como um backup acontece](#como-um-backup-acontece)
* [Restauração](#restauração)
* [Apagar retratos](#apagar-retratos)
* [Isolamento e simultaneidade](#isolamento-e-simultaneidade)
* [Comandos do anfitrião (servidor)](#comandos-do-anfitrião-servidor)
* [Comandos do cliente](#comandos-do-cliente)
* [Exemplo do começo ao fim](#exemplo-do-começo-ao-fim)
* [Limitações do MVP](#limitações-do-mvp)
---
 
## Para que serve
 
O sistema é um **cofre de backups com histórico**. O servidor roda no computador de um integrante da equipe (o **anfitrião**), e os colegas (os **membros**) usam o cliente para enviar cópias das suas pastas para ele. Com isso, cada membro consegue:
 
* 🔁 recuperar um arquivo apagado ou modificado, mesmo semanas depois;
* ⏪ voltar uma pasta inteira ao estado em que estava em uma data anterior;
* ☁️ ter uma cópia fora do próprio computador, útil se ele quebrar ou for formatado.
> [!TIP]
> **Exemplo:** Ana protege a pasta `Projetos_Faculdade` toda sexta-feira e dá o nome "Entrega parcial" ao backup de hoje. Na terça seguinte ela apaga `trabalho.txt` sem querer. Ela lista seus backups, escolhe o de sexta e o restaura.
 
---
 
## Quem usa
 
| Quem | O que faz | Onde |
|---|---|---|
| 🧑‍💻 **Anfitrião** | liga o servidor, cadastra e remove membros | terminal onde o servidor roda |
| 🙋 **Membro** | faz backup, lista, restaura e apaga seus retratos | `backup-client`, no próprio computador |
 
Vários membros usam o mesmo servidor ao mesmo tempo, e cada membro pode proteger **várias pastas** (cada backup informa o nome da pasta a que pertence). Servidor e cliente rodam em Windows, Linux e macOS.
 
---
 
## Membros e credenciais
 
Só usa o servidor quem for cadastrado pelo anfitrião. No terminal do servidor, o anfitrião digita `add-member Ana`, e o servidor responde com a **credencial** de Ana, que tem o formato `ID:chave`:
 
```
m_3f9a1c7e5b2d4a60:b3f1c2d4e5f60718293a4b5c6d7e8f90
```
 
O anfitrião envia essa credencial ao colega por fora (por mensagem, por exemplo). O colega a informa **uma vez** ao cliente (`backup-client login`), que a guarda em um arquivo de configuração no computador dele. A partir daí, toda requisição ao servidor leva o ID e a chave.
 
> [!IMPORTANT]
> A chave é mostrada **só uma vez**, no momento do cadastro. O servidor guarda apenas um código derivado dela, que permite conferi-la mas não recuperá-la. Se o colega perder a credencial, o anfitrião precisa remover o membro e cadastrá-lo de novo, o que apaga os dados dele.
 
**Regras do nome:** de 1 a 32 caracteres, só letras (com acento, se houver), números, `_` e `-`. Sem espaços, porque o nome é digitado em comandos. Dois nomes que diferem só em maiúsculas e minúsculas (`Ana` e `ana`) contam como o mesmo.
 
---
 
## Como o conteúdo é guardado
 
Cada arquivo é guardado como um **blob**: o conteúdo completo do arquivo, identificado pelo seu **hash** (SHA-256, uma sequência de 64 caracteres que só é igual quando o conteúdo é idêntico).
 
Isso evita guardar o mesmo conteúdo duas vezes (**deduplicação**):
 
* Se um arquivo não mudou desde o último backup, o cliente não o envia de novo.
* Renomear ou copiar um arquivo não ocupa espaço novo.
* Dois arquivos com o mesmo conteúdo, em pastas diferentes do mesmo membro, viram um só blob.
> [!IMPORTANT]
> A deduplicação vale **dentro dos dados de cada membro**. Membros diferentes não compartilham blobs, então ninguém consegue descobrir o que os outros guardam.
 
---
 
## Retratos
 
Cada backup gera um **retrato** (*snapshot*): o registro de como a pasta estava naquele instante, com a lista de todos os arquivos (caminho, tamanho, data de modificação e hash). Um retrato nunca é alterado depois de criado. Ele tem:
 
| Campo | O que é |
|---|---|
| 🆔 **ID** | identificador do retrato, como `snap_3` |
| 🕒 **Data de criação** | pelo relógio do servidor |
| 📁 **Nome da pasta** | ex.: `Projetos_Faculdade`; permite listar só os retratos de uma pasta |
| 🏷️ **Rótulo** (opcional) | ex.: "Antes de formatar o PC", para reconhecer cada versão |
 
O servidor só cria um retrato se **todos os blobs dele já estiverem guardados**. Assim, todo retrato que aparece na lista pode ser restaurado por inteiro. Se a conexão cair no meio de um backup, nenhum retrato novo aparece e os anteriores continuam intactos.
 
---
 
## Como um backup acontece
 
```mermaid
flowchart TD
    START(["💻 Iniciar backup"])
 
    subgraph P1["① PROPOSTA DO BACKUP"]
        direction TB
        A1["💻 Cliente<br/>Percorrer a pasta e calcular<br/>o hash de cada arquivo"]
        A2["🌐 Enviar proposta<br/>POST /v1/backup/propose"]
        A3["🗄️ Servidor<br/>Identificar os hashes ausentes"]
        A4(["📋 Retornar hashes ausentes"])
 
        A1 --> A2 --> A3 --> A4
    end
 
    subgraph P2["② ENVIO DOS BLOBS"]
        direction TB
        B1["💻 Cliente<br/>Enviar conteúdo do blob<br/>PUT /v1/blobs/{hash}"]
        B2["🗄️ Servidor<br/>Calcular o hash e verificar<br/>a integridade do conteúdo"]
        B3{"O hash corresponde<br/>ao esperado?"}
 
        B4(["✓ SUCESSO<br/>201 Created"])
        B5(["✗ ERRO<br/>400 INVALID_HASH"])
 
        B6{"Existem outros blobs<br/>para enviar?"}
        B7(["SIM<br/>Enviar próximo blob"])
        B8(["NÃO<br/>Finalizar envio"])
 
        B1 --> B2 --> B3
        B3 --> B9(["SIM<br/>Hash válido"])
        B3 --> B10(["NÃO<br/>Hash inválido"])
        B9 --> B4 --> B6
        B10 --> B5
        B6 --> B7
        B6 --> B8
        B7 --> B1
    end
 
    subgraph P3["③ CRIAÇÃO DO RETRATO"]
        direction TB
        C1["💻 Cliente<br/>Enviar lista de arquivos<br/>POST /v1/snapshots"]
        C2["🗄️ Servidor<br/>Verificar se todos os blobs<br/>necessários existem"]
        C3{"Todos os blobs<br/>estão disponíveis?"}
 
        C4(["SIM<br/>Retrato criado<br/>201 Created<br/>Retornar ID do retrato"])
        C5(["NÃO<br/>409 Conflict<br/>MISSING_BLOBS"])
 
        C1 --> C2 --> C3
        C3 --> C6(["SIM"])
        C3 --> C7(["NÃO"])
        C6 --> C4
        C7 --> C5
    end
 
    START --> A1
    A4 --> B11{"Há blobs ausentes?"}
    B11 --> B12(["SIM"])
    B11 --> B13(["NÃO"])
    B12 --> B1
    B8 --> C1
    B13 --> C1
 
    classDef client fill:#DBEAFE,stroke:#2563EB,color:#172554,stroke-width:2px
    classDef server fill:#EDE9FE,stroke:#7C3AED,color:#2E1065,stroke-width:2px
    classDef storage fill:#CCFBF1,stroke:#0F766E,color:#134E4A,stroke-width:2px
    classDef decision fill:#FEF3C7,stroke:#D97706,color:#78350F,stroke-width:2px
    classDef success fill:#DCFCE7,stroke:#15803D,color:#14532D,stroke-width:2px
    classDef error fill:#FEE2E2,stroke:#DC2626,color:#7F1D1D,stroke-width:2px
    classDef yes fill:#BBF7D0,stroke:#16A34A,color:#14532D,stroke-width:2px
    classDef no fill:#FECACA,stroke:#DC2626,color:#7F1D1D,stroke-width:2px
    classDef info fill:#E0F2FE,stroke:#0284C7,color:#0C4A6E,stroke-width:2px
 
    class START,A1,A2,B1,C1 client
    class A3,B2,C2 server
    class B3,B6,C3,B11 decision
    class A4 info
    class B4,C4 success
    class B5,C5 error
    class B7,B9,C6,B12 yes
    class B8,B10,C7,B13 no
 
    style P1 fill:#EFF6FF,stroke:#60A5FA,stroke-width:2px,color:#1E3A8A
    style P2 fill:#F5F3FF,stroke:#A78BFA,stroke-width:2px,color:#4C1D95
    style P3 fill:#F0FDF4,stroke:#4ADE80,stroke-width:2px,color:#14532D
 
    linkStyle default stroke:#64748B,stroke-width:2px
```
 
1. O cliente percorre a pasta, calcula o hash de cada arquivo e pergunta ao servidor: "destes hashes, quais você não tem?".
2. O cliente envia só os blobs que faltam, um de cada vez. Para cada um, o servidor calcula o hash de novo e recusa se não bater com o informado, o que protege contra dados corrompidos no caminho.
3. O cliente envia a lista de arquivos da pasta. O servidor confere se todos os blobs existem e cria o retrato.
---
 
## Restauração
 
O cliente lista os retratos, o membro escolhe um, e o cliente pede a lista de arquivos e baixa o conteúdo de cada um para uma pasta de destino. Antes de gravar cada arquivo, o cliente confere o hash e o tamanho do que baixou. Quem escreve os arquivos no computador do membro é o cliente: o servidor só entrega os dados.
 
> [!WARNING]
> A restauração **sobrescreve** os arquivos de mesmo nome que já existirem na pasta de destino e não apaga os que existem hoje e não estavam no retrato. Para poder voltar ao estado atual depois de restaurar uma versão antiga, faça um backup antes, ou restaure em uma pasta nova.
 
---
 
## Apagar retratos
 
Não existe exclusão automática: só o membro decide, manualmente, quando apagar um retrato. No MVP, apagar remove **só o registro** do retrato. Os blobs continuam guardados no disco do servidor (veja [Limitações](#limitações-do-mvp)).
 
---
 
## Isolamento e simultaneidade
 
* 🙈 Cada membro só enxerga os próprios dados. Pedir um retrato ou blob de outro membro tem a mesma resposta de pedir algo que não existe ("não encontrado"), para não revelar o que há no servidor.
* 👥 Vários membros podem usar o servidor ao mesmo tempo, inclusive fazendo backups em paralelo, sem que um interfira no outro.
* 💻 O mesmo membro pode usar a mesma credencial em mais de um computador.
---
 
## Comandos do anfitrião (servidor)
 
São digitados no terminal onde o servidor está rodando.
 
> [!IMPORTANT]
> **A API HTTP não tem rotas de administração**, então ninguém de fora consegue cadastrar ou remover membros.
 
| Comando | O que faz |
|---|---|
| ➕ `add-member <nome>` | Cadastra o membro e imprime a credencial (`ID:chave`), que aparece só desta vez |
| 📋 `list-members` | Mostra, para cada membro, o nome, o ID e a data de cadastro |
| ➖ `remove-member <nome> --yes` | Remove o membro e apaga **todos** os dados dele. Sem `--yes`, nada é apagado |
| ❔ `help` | Lista os comandos |
 
* Se o terminal fechar, o servidor **continua** atendendo os clientes (só não há como digitar comandos).
* Ao apertar <kbd>Ctrl</kbd>+<kbd>C</kbd>, o servidor deixa terminar as requisições em andamento (por até 10 segundos) e encerra.
* Remover um membro enquanto ele faz um backup faz o backup dele falhar. É aceitável: o anfitrião sabe o que está fazendo.
---
 
## Comandos do cliente
 
O `backup-client` é um programa de linha de comando. Ele guarda a configuração (endereço do servidor e credencial) em um arquivo de configuração do usuário, com permissão restrita ao próprio usuário.
 
| Comando | O que faz |
|---|---|
| `backup-client login --server http://host:8080 --credential <ID:chave>` | Guarda o endereço do servidor e a credencial. É feito uma vez |
| `backup-client backup --path <pasta> [--name <nome>] [--label <texto>]` | Faz o backup da pasta e imprime o ID do retrato criado |
| `backup-client list [--name <nome>]` | Lista os retratos (mais recentes primeiro), com filtro opcional pelo nome da pasta do retrato |
| `backup-client restore --snapshot <snapshot_id> --to <pasta>` | Restaura o retrato dentro da pasta de destino |
| `backup-client delete --snapshot <snapshot_id>` | Apaga o retrato |
 
* Todos os parâmetros têm nome (`--opção valor`), podem vir em qualquer ordem, e nenhum comando aceita argumentos soltos. `backup-client <comando> --help` mostra os parâmetros do comando.
* Sem `--name`, o nome da pasta do retrato é o nome da pasta indicada em `--path` (`~/Projetos_Faculdade` vira `Projetos_Faculdade`). Use `--name` quando esse nome não for válido ou quando duas pastas tiverem o mesmo nome. No `list`, `--name` filtra pelo nome da pasta do retrato.
* Para proteger várias pastas, basta rodar `backup` uma vez para cada uma.
* Em caso de erro, o cliente imprime uma mensagem clara e termina com status diferente de zero.
* O cliente avisa quando pula algo que não faz parte do retrato (links simbólicos e outros arquivos que não são comuns).
---
 
## Exemplo do começo ao fim
 
```
# Terminal do anfitrião (servidor rodando)
> add-member Ana
Member "Ana" registered.
Credential (shown only once): m_3f9a1c7e5b2d4a60:b3f1c2d4e5f60718293a4b5c6d7e8f90
Send it to the member.
 
# Computador da Ana
$ backup-client login --server http://192.168.0.10:8080 --credential m_3f9a1c7e5b2d4a60:b3f1c2d4e5f60718293a4b5c6d7e8f90
$ backup-client backup --path ~/Projetos_Faculdade --label "Entrega parcial"
snapshot snap_1 created
$ backup-client backup --path ~/Fotos
snapshot snap_2 created
$ backup-client list
snap_2  Fotos               2026-10-15 11:40  120 files
snap_1  Projetos_Faculdade  2026-10-15 11:35  3 files   Entrega parcial
$ backup-client restore --snapshot snap_1 --to ~/restaurado
```
 
---
 
## Limitações do MVP
 
O MVP é a versão mais simples que permite vários clientes protegerem várias pastas cada um. Estas coisas ficam **de fora**, de propósito:
 
| O que falta | Consequência |
|---|---|
| **Cota de espaço** | O servidor não limita quanto cada membro guarda. O anfitrião confia nos membros e acompanha o disco |
| **Coleta de lixo** | Apagar um retrato não libera espaço: os blobs ficam no disco. Para liberar, é preciso apagar a pasta de dados do membro (remover e recadastrar) |
| **Convite de uso único** | A credencial é entregue direto pelo anfitrião. Se for perdida, o membro precisa ser recadastrado |
| **TLS (HTTPS)** | O servidor fala HTTP puro: a chave trafega sem criptografia. Use em rede confiável, por VPN ou por um túnel que ofereça HTTPS |
| **Criptografia dos dados no disco** | Quem tiver acesso ao disco do servidor consegue ler os blobs |
| **Agendamento** | O backup só acontece quando o membro manda o cliente fazê-lo |
| **Retomada e envio paralelo** | O cliente envia um blob por vez, e um backup interrompido recomeça do zero (mas os blobs já enviados não são reenviados) |
| **Pastas vazias, permissões e links simbólicos** | Não fazem parte do retrato |
| **Retrato duplicado** | Repetir um backup cuja resposta se perdeu pode criar dois retratos iguais |
 
Estes itens podem entrar depois do MVP, e o mais provável é começar pelo comando de coleta de lixo e pela cota.
