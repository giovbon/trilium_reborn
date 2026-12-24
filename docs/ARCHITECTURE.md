# Arquitetura inicial

## Objetivo

Construir uma aplicação de conhecimento pessoal acessível pelo navegador, com um processo Go que serve a API HTTP, persiste os dados em SQLite e entrega os arquivos estáticos do frontend SolidJS.

## Separação

- `notes`: identidade, metadados e conteúdo lógico da nota.
- `branches`: relações hierárquicas entre notas. A mesma nota pode ter mais de um pai.
- `attributes`: metadados tipados associados a uma nota.
- `note_attachments`: referências de anexos associadas às notas.
- `blobs`: metadados de conteúdo imutável endereçado por SHA-256; os bytes ficam no diretório de blobs.
- `notes_fts`: índice derivado para pesquisa, mantido por triggers SQLite.
- Exportações e backups são empacotados em ZIP; o backup inclui snapshot SQLite independente e os blobs, e a exportação portátil inclui dados JSON e blobs.

SQLite é a fonte de verdade para notas, relações e referências de anexos. Os bytes dos anexos ficam em arquivos endereçados por SHA-256, fora do banco; o diretório de blobs deve acompanhar o arquivo SQLite em backups. Não há árvore inteira duplicada em RAM. O frontend pede os filhos de um nó somente quando o usuário o expande.

## Conteúdo de notas

Notas simples mantêm o texto original em `notes.content`. Notas ricas armazenam o JSON ProseMirror em `notes.document_json`, identificado por `notes.document_version`. A coluna `content` recebe somente uma projeção textual para manter a pesquisa FTS5 e compatibilidade com clientes antigos.

A versão 1 é um subconjunto de nós e marcas compatível com o StarterKit do TipTap. A validação acontece na API antes da persistência. A especificação está em [DOCUMENT-FORMAT.md](DOCUMENT-FORMAT.md).

## Processo de desenvolvimento

No WSL, Vite funciona como servidor de desenvolvimento e encaminha `/api` ao Go. Na build, Vite escreve diretamente em `backend/internal/web/dist`; `go:embed` inclui esses assets no executável.

## Limites da primeira versão

- Single-user e local-only.
- Sem autenticação; o listener padrão é `127.0.0.1`.
- A interface ainda usa texto simples; a integração visual do TipTap será uma etapa posterior.
- Sem sincronização ou colaboração.
- Sem execução de scripts de notas.
- Sem importação automática da base Trilium.
