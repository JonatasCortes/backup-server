# 🔌 Protocolo cliente-servidor
 
Este documento é o **contrato** entre o `backup-client` e o `backup-server`, escrito do ponto de vista de quem constrói o **cliente**: o que enviar em cada rota, o que esperar de volta e o que fazer quando algo dá errado. Os dois projetos o seguem à risca. Para entender o que cada mensagem significa para o usuário, veja [functioning.md](functioning.md). Para saber onde cada parte fica no código do cliente, veja [architecture.md](architecture.md).
 
> [!IMPORTANT]
> Este documento tem uma versão correspondente no repositório do servidor: é o **mesmo contrato**, com o foco no servidor. Qualquer mudança aqui afeta os dois projetos. Altere-o no mesmo Pull Request que muda o código, faça a mesma mudança nos dois repositórios e avise a equipe do outro.
 
## Índice
 
* [Regras gerais](#regras-gerais)
* [Como o cliente usa as rotas](#como-o-cliente-usa-as-rotas)
* [Regras que o cliente deve seguir](#regras-que-o-cliente-deve-seguir)
* [Erros](#erros)
* [Visão geral das rotas](#visão-geral-das-rotas)
* [Rotas](#rotas)
  - [Descobrir o que falta enviar](#descobrir-o-que-falta-enviar)
  - [Enviar um blob](#enviar-um-blob)
  - [Criar um retrato](#criar-um-retrato)
  - [Listar retratos](#listar-retratos)
  - [Ver o conteúdo de um retrato](#ver-o-conteúdo-de-um-retrato)
  - [Baixar um blob](#baixar-um-blob)
  - [Apagar um retrato](#apagar-um-retrato)
---
 
## Regras gerais
 
* O endereço de cada requisição é o **endereço do servidor** guardado na configuração (sem a barra final) seguido da rota. Todas as rotas começam com `/v1`. Metadados trafegam em JSON (UTF-8). O conteúdo dos arquivos (os **blobs**) trafega como bytes puros (`application/octet-stream`).
* Todo hash é um SHA-256 em hexadecimal **minúsculo**, com 64 caracteres. O cliente deve sempre escrevê-lo em minúsculas.
* Tamanhos são sempre em **bytes**. Datas seguem o formato RFC 3339, em UTC (`2026-10-15T10:30:00Z`). O cliente deve sempre enviá-las em UTC.
* **Toda** requisição leva o cabeçalho de autenticação. A credencial guardada pelo `login` já tem o formato `ID:chave`, então o cabeçalho é `Member ` seguido dela:
```
Authorization: Member m_3f9a1c7e5b2d4a60:b3f1c2d4e5f60718293a4b5c6d7e8f90
```
 
| Parte | Formato |
|---|---|
| ID do membro | `m_` seguido de 16 caracteres hexadecimais minúsculos |
| Chave | 32 caracteres hexadecimais minúsculos |
 
O esquema `Member` não diferencia maiúsculas de minúsculas. O ID e a chave são separados por `:`.
 
* O corpo JSON das requisições (`propose` e `snapshots`) pode ter no máximo **32 MiB**. Passar disso devolve `400 INVALID_REQUEST`.
* **Não há limite de tamanho para um blob**: ele é enviado e gravado em fluxo, sem ser carregado inteiro na memória. O cliente deve **enviar e baixar blobs em fluxo**, lendo e escrevendo aos poucos.
* Campos desconhecidos em um JSON são ignorados (para um cliente novo não quebrar um servidor antigo). O cliente também deve ignorar campos desconhecidos nas respostas, que é o comportamento padrão do `encoding/json`.
* Qualquer endereço que não seja uma rota deste documento responde `404` com `NOT_FOUND`, em JSON.
* Todas as listas vazias saem como `[]`, nunca como `null`. O cliente deve enviar o mesmo: **em Go, uma lista `nil` vira `null` no JSON**, então use uma lista vazia (`[]string{}`) quando não houver itens.
> [!NOTE]
> Os hashes dos exemplos deste documento são reais: `9f86d081...` é o SHA-256 do texto `test`, `2cf24dba...` é o de `hello` e `e3b0c442...` é o do conteúdo vazio. Eles aparecem abreviados só para caber na tela. Em uso real, sempre vão completos.
 
---
 
## Como o cliente usa as rotas
 
| Comando do cliente | Rotas chamadas, na ordem |
|---|---|
| `login` | nenhuma: só grava o endereço e a credencial na configuração |
| `backup` | `propose`, depois um `PUT` de blob para **cada** hash que falta (um de cada vez), depois a criação do retrato |
| `list` | listar retratos |
| `restore` | ver o conteúdo do retrato, depois um `GET` de blob para **cada** arquivo |
| `delete` | apagar o retrato |
 
Cada rota é descrita na seção [Rotas](#rotas).
 
| Rotas | Pode repetir? |
|---|---|
| Descobrir o que falta enviar, listar, ver e baixar | ✅ Sim: só consultam |
| Enviar um blob | ✅ Sim: enviar de novo o mesmo blob dá o mesmo resultado |
| Apagar um retrato | ⚠️ A segunda vez responde `404`, porque o retrato já foi apagado |
| Criar um retrato | ❌ Não: repetir cria **outro** retrato igual |
 
---
 
## Regras que o cliente deve seguir
 
O servidor não confia no cliente, e o cliente também não deve confiar cegamente no servidor.
 
| Tema | Regra |
|---|---|
| **Hash do arquivo** | calcular o SHA-256 lendo o arquivo em fluxo, sem carregá-lo inteiro na memória |
| **Tamanho (`size`)** | usar o número de bytes **lidos ao calcular o hash**, para o hash e o tamanho nunca discordarem (o servidor não confere o `size`) |
| **Listas vazias** | enviar `[]`, nunca `null` (em Go, uma lista `nil` vira `null`) |
| **Caminhos antes de enviar** | conferir cada caminho com as regras de `files[].path` (veja [Criar um retrato](#criar-um-retrato)). Se algum não for aceito (barra invertida, caractere de controle ou mais de 4096 caracteres), **não enviar nada** e mostrar qual arquivo é o problema: o servidor só responderia `INVALID_REQUEST`, sem dizer qual arquivo foi |
| **Arquivo que muda durante o backup** | se o arquivo mudar entre o cálculo do hash e o envio, o servidor responde `INVALID_HASH`. O cliente deve avisar o usuário e interromper, sem criar o retrato. Rodar o backup de novo resolve |
| **Conferir ao baixar** | depois de baixar um blob, conferir o SHA-256 e o tamanho (`Content-Length`) **antes** de gravar o arquivo no lugar final |
| **Caminhos ao restaurar** | recusar qualquer `path` absoluto ou com `..`, mesmo que o servidor tenha aceitado, e conferir **todos** os caminhos antes de baixar o primeiro arquivo. Gravar sempre dentro da pasta de destino escolhida |
| **Separadores** | guardar e enviar sempre `/` nos caminhos, e converter para o separador do sistema ao gravar (`filepath.FromSlash`) |
| **O que entra no retrato** | só arquivos comuns. Pastas vazias, links simbólicos, permissões e outros tipos de arquivo ficam de fora, e o cliente deve avisar quando pular algo |
| **Nomes que colidem** | `Ana.txt` e `ana.txt` são arquivos diferentes no retrato. Ao restaurar em Windows ou macOS (que não diferenciam maiúsculas), um sobrescreve o outro. O MVP não trata esse caso |
| **Falha no meio do backup** | nenhum retrato é criado. Os blobs já enviados continuam no servidor e não precisam ser reenviados na próxima tentativa |
| **Falha de rede** | o MVP não repete requisições sozinho: mostra o erro e para. O usuário roda o comando de novo |
| **Segredos** | nunca mostrar a chave, a credencial nem o cabeçalho `Authorization` em lugar nenhum (tela, mensagens de erro ou arquivos de teste) |
 
A escrita segura dos arquivos restaurados está detalhada em [Escrita segura ao restaurar](architecture.md#escrita-segura-ao-restaurar).
 
---
 
## Erros
 
Quando algo dá errado, o servidor responde com um status HTTP e este corpo:
 
```json
{
  "error": "NOT_FOUND",
  "message": "resource not found"
}
```
 
O cliente deve decidir o que fazer pelo código em `error`, **nunca** pelo texto de `message`. A `message` é sempre um texto em inglês pensado para quem programa o cliente, e o servidor nunca coloca nela caminhos ou detalhes internos.
 
| Código | HTTP | Quando acontece | O que o cliente faz |
|---|---|---|---|
| 🔑 `UNAUTHORIZED` | 401 | Cabeçalho ausente, mal formado, ou ID/chave que não conferem. É a **mesma** resposta para todos esses casos | Manda o usuário rodar `login` de novo |
| ❓ `INVALID_REQUEST` | 400 | JSON inválido ou grande demais, campo obrigatório ausente ou fora das regras, hash ou ID malformado na URL | Mostra o erro e para. Ao criar o retrato, pede para conferir `--name`, `--label` e os nomes dos arquivos |
| 🧬 `INVALID_HASH` | 400 | O SHA-256 do blob enviado não é o hash informado na URL | Avisa que o arquivo mudou durante o backup e para, sem criar o retrato |
| 🔍 `NOT_FOUND` | 404 | Retrato ou blob inexistente (ou pertencente a outro membro), ou rota que não existe | Informa que o retrato (ou arquivo) não foi encontrado |
| 🧩 `MISSING_BLOBS` | 409 | O retrato cita blobs que o servidor não tem | Manda o usuário rodar o backup de novo |
| 💥 `INTERNAL_ERROR` | 500 | Erro inesperado no servidor | Mostra o erro e manda olhar o terminal do servidor |
 
As mensagens exatas que o usuário vê estão em [Mensagens e códigos de saída](architecture.md#mensagens-e-códigos-de-saída).
 
> [!NOTE]
> O cliente também deve tratar respostas de erro **fora do protocolo** (por exemplo, um corpo que não é JSON, vindo de um proxy no caminho): nesse caso, mostra apenas o status HTTP.
 
---
 
## Visão geral das rotas
 
| Método | Rota | Função |
|---|---|---|
| 🟢 `POST` | `/v1/backup/propose` | Descobrir o que falta enviar |
| 🟠 `PUT` | `/v1/blobs/{hash}` | Enviar um blob |
| 🟢 `POST` | `/v1/snapshots` | Criar um retrato |
| 🔵 `GET` | `/v1/snapshots` | Listar retratos |
| 🔵 `GET` | `/v1/snapshots/{snapshot_id}` | Ver o conteúdo de um retrato |
| 🔵 `GET` | `/v1/blobs/{hash}` | Baixar um blob |
| 🔴 `DELETE` | `/v1/snapshots/{snapshot_id}` | Apagar um retrato |
 
Não há rotas de administração: cadastrar e remover membros só é possível no terminal do servidor, e o cliente nunca faz isso.
 
---
 
## Rotas
 
### Descobrir o que falta enviar
 
🟢 **`POST /v1/backup/propose`**
 
O cliente informa os hashes dos arquivos que quer guardar, e o servidor responde quais ainda não tem. A rota **só consulta**: não reserva nada.
 
**📤 O que o cliente envia**
 
```json
{
  "hashes": [
    "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
    "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824",
    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
  ]
}
```
 
**📥 O que o cliente recebe, `200 OK`**
 
```json
{
  "missing": [
    "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
  ]
}
```
 
* `hashes` é obrigatório (ausente ou `null` é erro). Uma lista vazia é válida.
* `missing` vem na ordem em que os hashes foram enviados e **sem repetições** (dois arquivos iguais geram um só item). Se nada falta, vem `[]`. O cliente envia exatamente os blobs listados em `missing`, nem mais, nem menos.
**⚠️ Erros:** `UNAUTHORIZED`, `INVALID_REQUEST`
 
---
 
### Enviar um blob
 
🟠 **`PUT /v1/blobs/{hash}`**
 
O corpo é o conteúdo completo de **um arquivo**, em bytes puros, enviado em fluxo. O servidor calcula o SHA-256 do que recebeu e compara com o `{hash}` da URL. Um arquivo vazio é enviado com corpo vazio. O `Content-Type` não é exigido.
 
Enviar de novo um blob que o servidor já tem não causa dano e também responde `201`.
 
**📥 O que o cliente recebe, `201 Created`**, sem corpo.
 
**⚠️ Erros:** `UNAUTHORIZED`, `INVALID_REQUEST` (hash malformado na URL), `INVALID_HASH`
 
---
 
### Criar um retrato
 
🟢 **`POST /v1/snapshots`**
 
Depois de enviar os blobs que faltavam, o cliente manda a lista de arquivos da pasta. O servidor só cria o retrato se **todos** os blobs citados existirem.
 
**📤 O que o cliente envia**
 
```json
{
  "folder_name": "Projetos_Faculdade",
  "label": "Entrega parcial",
  "files": [
    {
      "path": "docs/trabalho.txt",
      "size": 4,
      "mod_time": "2026-10-15T10:30:00Z",
      "hash": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
    },
    {
      "path": "notas.txt",
      "size": 5,
      "mod_time": "2026-10-14T09:00:00Z",
      "hash": "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
    },
    {
      "path": "vazio.txt",
      "size": 0,
      "mod_time": "2026-10-13T08:00:00Z",
      "hash": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
    }
  ]
}
```
 
**📥 O que o cliente recebe, `201 Created`**
 
```json
{
  "snapshot_id": "snap_3",
  "created_at": "2026-10-15T11:35:00Z"
}
```
 
**Regras dos campos** que o cliente deve respeitar (os limites de texto contam **caracteres**, não bytes):
 
| Campo | Regra |
|---|---|
| `folder_name` | obrigatório; de 1 a 64 caracteres; sem caracteres de controle (como quebra de linha); sem espaço no começo ou no fim |
| `label` | opcional; até 100 caracteres; sem caracteres de controle |
| `files` | obrigatório (uma lista vazia é válida); sem caminhos repetidos |
| `files[].path` | de 1 a 4096 caracteres; separador `/`; relativo à pasta protegida (não começa com `/`); nenhum trecho vazio, `.` ou `..`; sem `\`; sem caracteres de controle |
| `files[].size` | número inteiro maior ou igual a zero |
| `files[].mod_time` | data RFC 3339, obrigatória |
| `files[].hash` | SHA-256 do arquivo inteiro (é o nome do blob) |
 
> [!NOTE]
> O servidor **não** confere se `size` bate com o tamanho real do blob. Quem garante isso é o cliente, que usa o número de bytes lidos ao calcular o hash e, ao restaurar, confere o hash e o tamanho.
 
> [!NOTE]
> Esta rota **não é idempotente**: se a resposta se perder e o cliente repetir a requisição, serão criados dois retratos iguais. Isso é aceito no projeto, pois o dano é só um retrato repetido, que o membro pode apagar. Por isso, o cliente do MVP não repete esta requisição sozinho.
 
**⚠️ Erros:** `UNAUTHORIZED`, `INVALID_REQUEST`, `MISSING_BLOBS`
 
---
 
### Listar retratos
 
🔵 **`GET /v1/snapshots`**
 
Aceita o parâmetro opcional `?folder=Projetos_Faculdade`, que filtra pelo nome exato da pasta (maiúsculas e minúsculas contam). Os mais recentes vêm primeiro.
 
**📥 O que o cliente recebe, `200 OK`**
 
```json
{
  "snapshots": [
    {
      "snapshot_id": "snap_3",
      "folder_name": "Projetos_Faculdade",
      "label": "Entrega parcial",
      "created_at": "2026-10-15T11:35:00Z",
      "file_count": 3,
      "total_size": 9
    }
  ]
}
```
 
`file_count` é o número de arquivos e `total_size` é a soma dos `size` deles.
 
**⚠️ Erros:** `UNAUTHORIZED`
 
---
 
### Ver o conteúdo de um retrato
 
🔵 **`GET /v1/snapshots/{snapshot_id}`**
 
O `snapshot_id` tem a forma `snap_` seguida de um número inteiro positivo, sem zeros à esquerda (`snap_1`, `snap_12`). O cliente entrega ao servidor o ID exatamente como o usuário o digitou: quem decide se está malformado é o servidor. A resposta **não é paginada**: traz todos os arquivos de uma vez.
 
**📥 O que o cliente recebe, `200 OK`**
 
```json
{
  "snapshot_id": "snap_3",
  "folder_name": "Projetos_Faculdade",
  "label": "Entrega parcial",
  "created_at": "2026-10-15T11:35:00Z",
  "files": [
    {
      "path": "docs/trabalho.txt",
      "size": 4,
      "mod_time": "2026-10-15T10:30:00Z",
      "hash": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
    }
  ]
}
```
 
**⚠️ Erros:** `UNAUTHORIZED`, `INVALID_REQUEST` (ID malformado), `NOT_FOUND`
 
---
 
### Baixar um blob
 
🔵 **`GET /v1/blobs/{hash}`**
 
**📥 O que o cliente recebe, `200 OK`**, com `Content-Type: application/octet-stream`, o cabeçalho `Content-Length` e o conteúdo do arquivo no corpo. O cliente lê o corpo em fluxo e confere o SHA-256 e o tamanho (`Content-Length`) **antes** de gravar o arquivo no lugar final.
 
**⚠️ Erros:** `UNAUTHORIZED`, `INVALID_REQUEST` (hash malformado), `NOT_FOUND`
 
---
 
### Apagar um retrato
 
🔴 **`DELETE /v1/snapshots/{snapshot_id}`**
 
Apaga **apenas o registro do retrato**. Os blobs continuam guardados no servidor, ainda que nenhum outro retrato os use (veja [Limitações](functioning.md#limitações-do-mvp)).
 
**📥 O que o cliente recebe, `204 No Content`**, sem corpo.
 
**⚠️ Erros:** `UNAUTHORIZED`, `INVALID_REQUEST` (ID malformado), `NOT_FOUND`
