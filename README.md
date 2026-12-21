# Notes Core

Uma reconstrução independente, browser-only, inspirada no modelo funcional do TriliumNext. O foco inicial é o núcleo de notas: notas, relações hierárquicas (incluindo múltiplos pais), atributos, pesquisa textual e uma interface web simples.

> Estado: núcleo inicial em desenvolvimento. Ainda não é um substituto completo do Trilium.

## Stack

- **Backend:** Go 1.23+, `net/http` (roteamento padrão), `database/sql`.
- **Banco:** SQLite via `modernc.org/sqlite` (sem CGO), WAL e FTS5.
- **Frontend:** SolidJS 2 + TypeScript + Vite.
- **Editor inicial:** textarea simples. TipTap/ProseMirror entra numa etapa posterior, depois de fechar o formato de documento.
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

O script automatiza a preparação e a inicialização: verifica Go e Node.js, executa `go mod tidy` (incluindo a criação de `go.sum`), instala as dependências npm quando necessário, compila o backend, inicia o servidor Go e o Vite, aguarda os health checks e tenta abrir o navegador. Pressione `Ctrl+C` para encerrar os dois processos.

Endereços padrão:

- Frontend: `http://localhost:5173`
- API: `http://127.0.0.1:8080`
- Banco: `data/notes.db`

Variáveis opcionais:

```bash
NO_BROWSER=1 ./run.sh                         # não abre o navegador
NOTES_DB="$HOME/notes.db" ./run.sh           # define outro arquivo SQLite
```

Requisitos: Go 1.23+, Node.js 22.12+ e npm. No WSL, prefira manter o projeto no filesystem Linux (por exemplo, `~/projects/notes-core`) em vez de `/mnt/c/...`, pois operações de arquivos tendem a ser mais rápidas.

Para gerar a versão integrada de produção, compile o frontend e depois o backend:

```bash
cd frontend && npm install && npm run build
cd ../backend && go build -o ../dist/notes-core ./cmd/server
../dist/notes-core -db ../data/notes.db
```

A aplicação integrada fica em `http://127.0.0.1:8080`.

## O que já funciona

- Criar notas na raiz ou como filhas de outra nota.
- Abrir e editar notas com autossalvamento após 800 ms sem digitação; o botão Salvar agora continua disponível para gravação imediata.
- Controle otimista de versão: gravações baseadas em conteúdo desatualizado são rejeitadas e permitem escolher entre manter a versão local ou carregar a versão remota.
- Listar a árvore sob demanda, carregando filhos somente ao expandir um nó.
- Mover ramificações para outro pai por arrastar e soltar; mover para a raiz pelo alvo da seção NOTAS.
- Reordenar irmãos pelos controles de subir/descer.
- Vincular a nota aberta em outro local (clone por referência, sem duplicar o conteúdo).
- Desvincular uma localização sem apagar a nota; a API impede remover a última localização e perder o acesso pela árvore.
- Impedir ciclos na hierarquia.
- Criar, listar e remover atributos `label` e `relation` pela interface e API; armazenar a flag de herança.
- Excluir notas logicamente (soft delete), listar a lixeira e restaurar notas sem perder conteúdo ou relações hierárquicas.
- Pesquisa textual FTS5 por título e conteúdo.
- SQLite em WAL, migrations versionadas e arquivos do frontend embutidos no binário.

## API inicial

| Método | Endpoint | Uso |
|---|---|---|
| GET | `/api/health` | Estado do servidor e banco |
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
| GET | `/api/notes/{id}/attributes` | Listar atributos |
| POST | `/api/notes/{id}/attributes` | Criar atributo |
| DELETE | `/api/attributes/{id}` | Remover atributo |
| GET | `/api/search?q=<termo>` | Pesquisa FTS5 |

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
5. **Sem autenticação na primeira versão.** O servidor escuta apenas em `127.0.0.1`. Não o exponha à rede antes de implementar autenticação e proteção de acesso.
6. **Conteúdo inicial é texto simples.** O formato rico de documento será definido antes de integrar o editor definitivo.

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

Ainda não há editor rico, histórico de versões, importador do Trilium, anexos, autenticação, sincronização, criptografia, scripts, templates, aplicação efetiva da herança de atributos ou colaboração. Essas funcionalidades devem ser adicionadas depois de estabilizar o modelo de dados e os testes.
