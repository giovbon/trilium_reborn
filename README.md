# Notes Core

Uma reconstrução independente, browser-only, inspirada no modelo funcional do TriliumNext. O foco inicial é o núcleo de notas: notas, relações hierárquicas (incluindo múltiplos pais), atributos, pesquisa textual e uma interface web simples.

> Estado: núcleo inicial em desenvolvimento. Ainda não é um substituto completo do Trilium.

## Stack

- **Backend:** Go 1.23+, `net/http` (roteamento padrão), `database/sql`.
- **Banco:** SQLite via `modernc.org/sqlite` (sem CGO), WAL e FTS5.
- **Frontend:** SolidJS 2 + TypeScript + Vite.
- **Editores:** TipTap 3 para notas de texto e CodeMirror 6 para notas de código, ambos integrados diretamente ao SolidJS.
- **Sem:** Electron, Capacitor, mobile, IA, serviços externos ou servidor de busca separado.

## Requisitos

- Go 1.23 ou superior.
- Node.js 22.12 ou superior e npm.

## Desenvolvimento no WSL Ubuntu

Na raiz do projeto, execute:

```bash
chmod +x run.sh   # somente na primeira execução, se necessário
./run.sh
```

O script automatiza a preparação e a inicialização: verifica Go e Node.js, cria uma senha aleatória em `.run/auth.env` (permissão `600`, ignorado pelo Git), executa `go mod tidy`, instala as dependências npm quando necessário, compila o backend com autenticação, inicia o servidor Go e o Vite, aguarda os health checks e tenta abrir o navegador. A senha fica disponível em `.run/auth.env`; consulte com `cat .run/auth.env`. Pressione `Ctrl+C` para encerrar os dois processos.

Endereços padrão:

- Frontend: `http://localhost:5173`
- API: `http://127.0.0.1:8080`
- Banco: `data/notes.db`

Variáveis opcionais:

```bash
NO_BROWSER=1 ./run.sh                         # não abre o navegador
NOTES_DB="$HOME/notes.db" ./run.sh           # define outro arquivo SQLite
# No binário integrado, -blobs define o diretório dos anexos; por padrão fica ao lado do banco.
```

Requisitos: Go 1.23+, Node.js 22.12+ e npm. No WSL, prefira manter o projeto no filesystem Linux (por exemplo, `~/projects/notes-core`) em vez de `/mnt/c/...`, pois operações de arquivos tendem a ser mais rápidas.

Para gerar a versão integrada de produção, compile o frontend e depois o backend:

```bash
cd frontend && npm install && npm run build
cd ../backend && mkdir -p ../dist && go build -o ../dist/notes-core ./cmd/server
../dist/notes-core -db ../data/notes.db
```

A aplicação integrada fica em `http://127.0.0.1:8080`.

## Docker

O projeto pode ser executado como imagem Docker. O build é multi-stage: compila o frontend, incorpora os assets no binário Go e produz uma imagem de runtime sem Node.js nem ferramentas de compilação. São publicadas imagens para `linux/amd64` e `linux/arm64`.

### Build local

Na primeira execução, `./run.sh` gera uma senha aleatória de 256 bits e a guarda em `.run/auth.env`, com permissão `600`. O diretório inteiro `.run/` é ignorado pelo Git e pelo Docker. A senha é reutilizada nas próximas inicializações; consulte-a com `cat .run/auth.env`. Uma variável `NOTES_AUTH_PASSWORD` definida no ambiente tem precedência e também é persistida nesse arquivo local.

Para usar o container, primeiro encerre a execução nativa do `./run.sh` (Ctrl+C), que também utiliza a porta 8080. Em seguida:

```bash
docker compose up --build -d
docker compose logs -f notes-core
```

A aplicação ficará em `http://127.0.0.1:8080`. O Compose publica a porta somente no loopback do host e monta o volume nomeado `notes-core-data` em `/data`; banco SQLite e blobs de anexos permanecem após recriar ou atualizar o container. Para parar: `docker compose down`. **Não use `docker compose down -v`** a menos que queira apagar também os dados persistentes.

O container executa como usuário não-root e falha ao iniciar sem `NOTES_AUTH_PASSWORD`. Para acesso externo, mantenha a porta interna restrita e use proxy reverso/túnel com HTTPS, conforme a seção de autenticação.

### Publicação automática no Docker Hub

O workflow `.github/workflows/docker-publish.yml` constrói a imagem em pull requests (sem publicar) e publica em todo push para `main`. No repositório GitHub, configure em **Settings → Secrets and variables → Actions**:

- `DOCKERHUB_USERNAME`: seu usuário do Docker Hub.
- `DOCKERHUB_TOKEN`: access token do Docker Hub com permissão de escrita.

Crie no Docker Hub o repositório `notes-core` na sua conta e crie um access token para o GitHub Actions. O workflow publica as tags:

- `SEU_USUARIO/notes-core:latest`
- `SEU_USUARIO/notes-core:sha-COMMIT`

Para baixar em outro host, use `docker pull SEU_USUARIO/notes-core:latest`. O nome de usuário é configurado pelos secrets; não precisa ser inserido no código.

## Autenticação e acesso pela web

O servidor continua escutando em `127.0.0.1:8080` por padrão e, nesse modo local, a autenticação é opcional. Para qualquer endereço não local (por exemplo, `0.0.0.0:8080`), o processo **recusa iniciar sem** `NOTES_AUTH_PASSWORD`.

Configure uma senha exclusiva com pelo menos 12 bytes (máximo de 1.024 bytes):

```bash
export NOTES_AUTH_PASSWORD='use-uma-senha-longa-e-exclusiva'
cd frontend && npm ci && npm run build
cd ../backend && go build -o ../dist/notes-core ./cmd/server
cd ..
./dist/notes-core -addr 127.0.0.1:8080 -db ./data/notes.db
```

A autenticação usa uma única senha compartilhada (não há contas ou permissões por usuário). O servidor deriva o verificador com PBKDF2-HMAC-SHA256 e salt aleatório; a senha não é gravada no SQLite nem nos logs. Após entrar, o navegador recebe um cookie de sessão aleatório, `HttpOnly` e `SameSite=Strict`, com validade deslizante de 12 horas. As sessões ficam em memória e são invalidadas ao reiniciar o processo. Há limite de cinco tentativas de senha por IP a cada 15 minutos, e requisições que alteram dados validam a origem.

**Para acesso remoto, use HTTPS.** A configuração recomendada é manter o Notes Core em `127.0.0.1` e publicar somente um proxy reverso (Caddy, Nginx ou túnel privado) com TLS. O proxy deve encaminhar o host original e definir `X-Forwarded-Proto: https`; assim o cookie recebe o atributo `Secure`. Não publique diretamente uma porta HTTP sem TLS e não deixe a porta interna acessível fora do proxy. Se o listener for configurado em endereço não local, a senha será obrigatória, mas isso não substitui HTTPS nem firewall.

O frontend exibe a tela de entrada automaticamente. O endpoint `/api/health` permanece público para health checks; `/api/auth/status` e `/api/auth/login` são públicos por necessidade. Os demais endpoints `/api/*`, inclusive backup, exportação e downloads de anexos, exigem sessão válida.

Defina a variável no ambiente do serviço (por exemplo, em um arquivo de ambiente com permissões restritas); não coloque a senha no repositório, no histórico de comandos compartilhado ou em URLs. O `./run.sh` gera e reutiliza a senha local em `.run/auth.env`; esse arquivo também pode ser usado pelo Docker Compose.

## O que já funciona

- Criar notas na raiz ou como filhas de outra nota.
- Abrir e editar notas com autossalvamento após 800 ms sem digitação; o botão Salvar agora continua disponível para gravação imediata.
- Controle otimista de versão: gravações baseadas em conteúdo desatualizado são rejeitadas e permitem escolher entre manter a versão local ou carregar a versão remota.
- Árvore hierárquica virtualizada: filhos carregados ao expandir, páginas adicionais buscadas perto do fim da lista e somente as linhas visíveis (com pequena margem) renderizadas no DOM. A barra lateral pode ser recolhida pelo botão no topo, é redimensionável e tanto a largura quanto o estado recolhido ficam salvos no navegador.
- Mover ramificações para outro pai por arrastar e soltar; mover para a raiz pelo alvo da seção Notas.
- Ações de hierarquia em um menu discreto por nota (nova subnota, mover para cima/baixo, clonar a nota selecionada e desvincular a localização), com atalho de clonagem também visível na linha de destino quando há outra nota selecionada.
- Vincular a nota aberta em outro local (clone por referência, sem duplicar o conteúdo).
- Desvincular uma localização sem apagar a nota; a API impede remover a última localização e perder o acesso pela árvore.
- Impedir ciclos na hierarquia.
- Criar, listar e remover atributos `label`; aplicar herança dos ancestrais ativos e exibir os herdados como somente leitura, com indicação da nota de origem em um painel de detalhes.
- Anexar, baixar e remover arquivos de até 16 MiB; cada anexo comum aparece na árvore como uma nota de arquivo independente, com visualização própria (imagens e PDFs são exibidos dentro da interface) e pode ser arrastado para qualquer outra nota ou para a raiz; conteúdos idênticos compartilham blobs SHA-256 entre notas. Em PDFs, o cabeçalho com título e metadados pode ser recolhido para ampliar o conteúdo, e o estado escolhido é lembrado no navegador.
- Links internos no editor rico: digite `[[` para abrir a lista de notas e filtrar pelo título enquanto escreve; setas navegam, Enter insere e Esc fecha. Também é possível aplicar o link ao texto selecionado. Ao renomear uma nota, o texto dos links internos que apontam para ela é atualizado nos documentos salvos.
- Baixar backup ZIP consistente com snapshot SQLite e blobs ou exportação portátil JSON com notas, ramificações, atributos, anexos e blobs.
- Excluir notas logicamente (soft delete), listar a lixeira e restaurar notas sem perder conteúdo ou relações hierárquicas. Excluir uma nota não troca o painel lateral para a lixeira; ele continua mostrando as notas.
- Pesquisa textual FTS5 por título e conteúdo; documentos ricos mantêm uma projeção textual para indexação.
- Editor rico para notas de texto com parágrafos, títulos, negrito, itálico, tachado, imagens inline (botão, colagem ou arrastar e soltar), código em linha/bloco, listas, citações e linha horizontal; a barra de formatação é inline e aparece só com texto selecionado; autossalvamento e controle de conflito preservados.
- Editor de código com numeração de linhas, destaque de sintaxe para JavaScript, TypeScript, Python, Go, JSON, HTML, CSS, SQL e YAML, além de seleção manual de linguagem; conteúdo continua em texto simples e ocupa toda a área disponível do editor.
- Schema de documento ProseMirror v1 validado no backend, com armazenamento separado e compatibilidade com notas de texto existentes.
- Paginação com limites explícitos nas listagens, metadados nos cabeçalhos e consumo paginado pelo frontend.
- Limites de tamanho para requisições e conteúdo de notas, erros JSON padronizados com ID de requisição e logs estruturados.
- SQLite em WAL, migrations versionadas e arquivos do frontend embutidos no binário.

## API inicial

| Método | Endpoint | Uso |
|---|---|---|
| GET | `/api/health` | Estado do servidor e banco (público) |
| GET | `/api/auth/status` | Estado da autenticação e sessão atual |
| POST | `/api/auth/login` | Entrar com a senha configurada |
| POST | `/api/auth/logout` | Encerrar a sessão atual |
| GET | `/api/tree` | Nós da raiz |
| GET | `/api/tree?parentId=<id>` | Filhos diretos de uma nota |
| GET | `/api/trash` | Listar notas excluídas logicamente |
| POST | `/api/notes/{id}/restore` | Restaurar uma nota; cria localização na raiz se necessário |
| POST | `/api/notes` | Criar nota; `parentId` opcional |
| GET | `/api/notes/{id}` | Obter nota |
| PATCH | `/api/notes/{id}` | Atualizar título/conteúdo/tipo; `expectedUpdatedAt` protege contra sobrescrita concorrente |
| DELETE | `/api/notes/{id}` | Excluir logicamente |
| POST | `/api/branches` | Associar nota existente a outro pai (clone por referência) |
| PATCH | `/api/branches/{id}` | Mover ou reordenar uma ramificação |
| DELETE | `/api/branches/{id}` | Remover uma localização; a última é protegida com HTTP 409 |
| GET | `/api/notes/{id}/attributes` | Listar atributos locais |
| GET | `/api/notes/{id}/inherited-attributes` | Listar atributos herdados dos ancestrais ativos |
| GET | `/api/notes/{id}/attachments` | Listar anexos posicionados sob a nota |
| POST | `/api/notes/{id}/attachments` | Enviar um anexo multipart no campo `file` (máx. 16 MiB); `usage=inline` armazena imagem PNG/JPEG/GIF/WebP inline |
| GET | `/api/attachments?parentId=<id>` | Listar anexos sob uma nota; sem `parentId`, listar os da raiz |
| PATCH | `/api/attachments/{id}` | Mover o anexo para outra nota ou para a raiz (`parentId: null`) |
| GET | `/api/attachments/{id}/download` | Baixar o conteúdo; `?inline=1` exibe PDFs e imagens inline autorizadas |
| GET | `/api/backup` | Baixar ZIP completo com snapshot SQLite, blobs e manifest |
| GET | `/api/export` | Baixar ZIP portátil com dados JSON e blobs |
| DELETE | `/api/attachments/{id}` | Remover a referência e apagar o blob se não houver outras notas usando-o |
| POST | `/api/notes/{id}/attributes` | Criar atributo |
| DELETE | `/api/attributes/{id}` | Remover atributo |
| GET | `/api/search?q=<termo>` | Pesquisa FTS5 |
| GET | `/api/notes/suggest?q=<termo>` | Sugestões de notas pelo título para links internos |

### Paginação, limites e erros

As listagens de árvore, lixeira, atributos locais e herdados e pesquisa aceitam os parâmetros `limit` e `offset`. As respostas continuam sendo arrays JSON para manter a compatibilidade com o frontend. A paginação é informada nos cabeçalhos:

- `X-Total-Count`: quantidade total de registros que correspondem à consulta.
- `X-Limit` e `X-Offset`: tamanho e posição da página retornada.
- `X-Has-More`: indica se há outra página.

Os padrões são 100 itens por página (50 na pesquisa); o máximo é 500 itens por página e o offset máximo é 1.000.000. Exemplo: `/api/tree?parentId=<id>&limit=100&offset=100`.

Limites de entrada: corpo JSON de até 8 MiB, conteúdo individual de nota de até 4 MiB, upload individual de até 16 MiB (multipart com limite total de 17 MiB), consulta de pesquisa de até 256 bytes, título de até 500 bytes, tipo de nota de até 40 bytes, nome de atributo de até 200 bytes e valor de atributo de até 4.000 bytes. JSON malformado, com campos desconhecidos ou com mais de um valor é rejeitado.

Erros seguem o envelope `{"error":{"code":"...","message":"...","requestId":"..."}}`. O mesmo identificador é enviado no cabeçalho `X-Request-ID`, facilitando relacionar a resposta com os logs. O backend emite logs estruturados em JSON no stdout, com método, caminho (sem query string), status HTTP, bytes, duração e identificador da requisição.

### Exportação e backup

A interface oferece **Exportar** e **Backup** no menu superior. As duas operações geram arquivos ZIP sob demanda:

- **Backup (/api/backup)**: contém manifest.json, um snapshot consistente em database.sqlite e todos os blobs em blobs/<prefixo>/<sha256>. O snapshot é criado com VACUUM INTO; não é uma cópia ingênua do arquivo SQLite ativo nem depende de copiar arquivos WAL.
- **Exportação (/api/export)**: contém manifest.json, export.json e os mesmos blobs. O JSON preserva notas (inclusive as da lixeira), documentos ricos, ramificações, atributos, referências dos anexos e metadados dos blobs. É um formato portátil para leitura e conversão; ainda não existe importador desse formato.

O manifest informa a versão do formato, data, caminhos, tamanhos e SHA-256 de cada arquivo incluído. A geração verifica os hashes dos blobs antes de entregar o arquivo.

#### Restaurar um backup completo

1. Encerre o Notes Core completamente.
2. Guarde uma cópia dos arquivos atuais do banco e do diretório de blobs.
3. Extraia o ZIP do backup em uma pasta temporária.
4. Substitua o arquivo SQLite configurado para a aplicação pelo database.sqlite extraído.
5. Substitua o diretório configurado em -blobs (ou blob_directory no log de inicialização) pela pasta blobs/ extraída, mantendo os subdiretórios e nomes por hash.
6. Inicie a aplicação novamente.

Use os caminhos efetivos exibidos no log de inicialização: database e blob_directory. Ao usar o binário integrado, eles também podem ser definidos com -db e -blobs. Não restaure arquivos SQLite enquanto o servidor estiver aberto. A exportação JSON não substitui o backup restaurável.

### Exemplo: criar nota

```json
{
  "title": "Minha nota",
  "type": "text",
  "content": "Conteúdo inicial",
  "parentId": null
}
```

`parentId: null` cria um item na raiz. Para criar uma filha, informe o ID da nota-pai.

### Exemplo: associar uma nota existente a outro pai

```json
{
  "parentId": "id-da-nota-pai",
  "childId": "id-da-nota-existente"
}
```

## Decisões importantes

1. **`notes` e `branches` são entidades distintas.** Uma nota pode ter múltiplas ramificações/pais sem duplicar seu conteúdo.
2. **A hierarquia precisa ser um DAG, não uma árvore estrita.** O backend bloqueia autorreferência e ciclos.
3. **SQLite é a fonte da verdade.** Não há uma cópia integral da base em memória.
4. **A árvore é carregada sob demanda.** A primeira consulta retorna somente filhos diretos; expandir um item faz outra consulta.
5. **Autenticação de senha única para acesso remoto.** O listener padrão continua local; endereços não locais exigem `NOTES_AUTH_PASSWORD`. Para acesso pela web, use HTTPS por proxy reverso e mantenha o backend fora da exposição direta.
6. **Conteúdo rico usa ProseMirror JSON v1.** Notas antigas permanecem em texto simples; a API armazena o documento e mantém uma projeção textual para pesquisa. A interface usa TipTap em notas de texto e CodeMirror em notas de código. O formato de armazenamento das notas de código continua sendo texto simples. Consulte [docs/DOCUMENT-FORMAT.md](docs/DOCUMENT-FORMAT.md) para a especificação e o contrato HTTP.

## Estrutura

```text
backend/
  cmd/server/                 entrada do servidor
  internal/database/          SQLite, migrations e acesso a dados
  internal/httpapi/            handlers HTTP e contratos JSON
  internal/web/                assets estáticos embutidos
frontend/
  src/                         aplicação SolidJS
  vite.config.ts               proxy API e build para o pacote Go
  package.json
  tsconfig.json
docs/
  ARCHITECTURE.md
  DATA-MODEL.md
  ROADMAP.md
```

## Limitações deliberadas desta primeira fundação

Ainda não há histórico de versões, importador do Trilium, importador da exportação JSON, sincronização, criptografia em repouso, scripts, templates ou colaboração. Essas funcionalidades devem ser adicionadas depois de estabilizar o modelo de dados e os testes.


## Imagens em notas

Em notas de texto, digite `/` para abrir o menu de comandos e escolha **Inserir imagem** (também é possível digitar `/image`). A imagem é armazenada como anexo interno e inserida no conteúdo da nota; ela não aparece como arquivo separado na árvore. Colar ou arrastar uma imagem para o editor também a insere no texto.

O backend executa uma coleta de imagens inline sem referência na inicialização e diariamente. Somente uploads com mais de 24 horas são candidatos, e a rotina verifica os documentos de todas as notas (inclusive as enviadas à lixeira) antes de apagar. O prazo protege imagens recém-enviadas enquanto o editor ainda persiste o documento. Blobs compartilhados por qualquer outro anexo são preservados.
