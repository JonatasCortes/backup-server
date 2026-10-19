# 📦 backup-server
 
![Go](https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white)
![CGO](https://img.shields.io/badge/CGO-desativado-red)
![Plataformas](https://img.shields.io/badge/plataformas-Windows_%7C_Linux_%7C_macOS-success)
![Dependências](https://img.shields.io/badge/depend%C3%AAncias_externas-nenhuma-brightgreen)
 
Servidor de backup com histórico de versões, escrito em Go para a disciplina de Linguagens de Programação. Ele guarda cópias das pastas dos membros da equipe e permite recuperar qualquer versão delas.
 
O programa que envia os backups é o `backup-client`, que faz parte do mesmo projeto e fica em outro repositório (só por organização).
 
## O que ele faz
 
* 📁 Cada membro faz backup de **quantas pastas quiser**, e cada backup vira um **retrato** (uma versão da pasta naquele momento).
* ♻️ Arquivos que não mudaram não são enviados nem guardados de novo.
* ⏪ Qualquer retrato pode ser restaurado depois.
* 👥 Vários membros usam o mesmo servidor ao mesmo tempo, e cada um só enxerga os próprios dados.
Veja os detalhes em [docs/functioning.md](docs/functioning.md).
 
## Como rodar
 
```
go run . --data-dir ./data --addr :8080
```
 
| Parâmetro | Padrão | Significado |
|---|---|---|
| `--data-dir` | `./data` | pasta onde o servidor guarda os dados |
| `--addr` | `:8080` | endereço e porta em que o servidor escuta |
 
Para encerrar, use <kbd>Ctrl</kbd>+<kbd>C</kbd>.
 
Para gerar um executável: `go build -o backup-server .` (no Windows, `backup-server.exe`).
 
## Primeiros passos
 
Com o servidor rodando, digite no terminal dele:
 
```
add-member Ana
```
 
O servidor mostra a **credencial** da Ana (`ID:chave`), uma única vez. Envie-a à Ana, que a informa ao cliente:
 
```
backup-client login --server http://<endereço-do-servidor>:8080 --credential <ID:chave>
backup-client backup --path ~/MinhaPasta
```
 
Digite `help` no terminal do servidor para ver todos os comandos.
 
## Estado do projeto
 
Esta é a versão **MVP**, a mais simples que permite vários clientes protegerem várias pastas. **Ainda não há** cota de espaço, limpeza de dados sem uso, convites de uso único, agendamento de backups nem HTTPS. A lista completa está em [Limitações do MVP](docs/functioning.md#limitações-do-mvp).
 
> [!WARNING]
> O servidor usa HTTP puro, sem criptografia: a chave de cada membro trafega sem proteção. Use-o apenas em rede confiável, por uma VPN ou por um túnel que ofereça HTTPS.
 
## Documentação
 
| Documento | Responde |
|---|---|
| 🗄️ [docs/functioning.md](docs/functioning.md) | O que o sistema faz e para quê? |
| 🔌 [docs/protocol.md](docs/protocol.md) | Como o cliente e o servidor conversam? |
| 🏗️ [docs/architecture.md](docs/architecture.md) | Com o que é feito e onde fica cada coisa? |
| 🤝 [CONTRIBUTING.md](CONTRIBUTING.md) | Como escrevo, testo e envio código neste projeto? |
