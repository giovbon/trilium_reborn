# Arquitetura inicial

## Objetivo

Construir uma aplicação de conhecimento pessoal acessível pelo navegador, com um processo Go que serve a API HTTP, persiste os dados em SQLite e entrega os arquivos estáticos do frontend SolidJS.

## Separação

- `notes`: identidade e conteúdo lógico da nota.
- `branches`: relações hierárquicas entre notas. A mesma nota pode ter mais de um pai.
- `attributes`: metadados tipados associados a uma nota.
- `notes_fts`: índice derivado para pesquisa, mantido por triggers SQLite.

SQLite é a fonte de verdade. Não há árvore inteira duplicada em RAM. O frontend pede os filhos de um nó somente quando o usuário o expande.

## Processo de desenvolvimento

No WSL, Vite funciona como servidor de desenvolvimento e encaminha `/api` ao Go. Na build, Vite escreve diretamente em `backend/internal/web/dist`; `go:embed` inclui esses assets no executável.

## Limites da primeira versão

- Single-user e local-only.
- Sem autenticação; o listener padrão é `127.0.0.1`.
- Sem conteúdo rico ainda. O editor atual usa texto simples.
- Sem sincronização ou colaboração.
- Sem execução de scripts de notas.
- Sem importação automática da base Trilium.
