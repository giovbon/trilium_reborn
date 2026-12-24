# Roadmap

## Marco 0 — Fundação (este pacote)

- [x] Projeto Go + SolidJS + Vite.
- [x] SQLite e migrations.
- [x] Notes, branches e attributes básicos.
- [x] FTS5.
- [x] Árvore com carregamento sob demanda.
- [x] Edição simples no navegador.

## Marco 1 — Núcleo consistente

- [x] Testes de integração HTTP + SQLite para notas, branches e proteção contra ciclos.
- [x] Transação para mover e reordenar branches, com verificação de ciclos.
- [x] Política de órfãos: impedir a remoção da última localização de uma nota.
- [x] Reordenação de branches e movimentação entre pais pela API e interface.
- [x] Desvincular uma localização sem apagar a nota; a última localização é protegida pela API.
- [x] Lixeira com listagem e restauração de notas excluídas logicamente.
- [x] Autossalvamento com debounce (800 ms), gravação antes de trocar/excluir nota e controle otimista de concorrência (updatedAt).
- [x] Paginação e limites explícitos nas APIs, com limit/offset e metadados de página.
- [x] Erros JSON padronizados com ID de requisição, limites de entrada, recuperação de panic e logging HTTP estruturado em JSON.

## Marco 2 — Conteúdo e edição

- [x] Definir schema de documento persistido v1 compatível com ProseMirror, com validação e projeção textual para pesquisa.
- [x] TipTap/ProseMirror integrado sem dependência React, com toolbar e autosave de documentos v1.
- [x] CodeMirror 6 para notas de código, com seleção/detecção de linguagem e texto simples no armazenamento.
- [x] Links internos e backlinks.
- [x] Renderização de conteúdo pelo schema, com colagem em texto simples e sem importação de HTML por arraste.

## Marco 3 — Recursos de conhecimento

- [x] Herança de atributos calculada pelos ancestrais ativos, deduplicada em DAGs e coberta por testes.
- [x] Anexos com blobs SHA-256, deduplicação entre notas e remoção após a última referência.
- [x] Exportação portátil versionada (JSON + blobs) e backup ZIP restaurável (snapshot SQLite + blobs), com verificação SHA-256.

## Fora do escopo (decisão explícita)

Os recursos abaixo não devem ser implementados neste projeto, salvo se o usuário mudar essa decisão explicitamente:

- Histórico de revisões.
- Importador do banco Trilium e relatório de incompatibilidades.

## Marco 4 — Estabilidade e escala

- [x] Benchmarks reproduzíveis dos caminhos SQL da árvore e da pesquisa FTS5, incluindo leituras concorrentes com pools de 1, 2, 4 e 8 conexões.
- [x] Pool SQLite ajustado para duas conexões após medição, com pragmas por conexão e testes de escritas concorrentes.
- [x] Virtualização da árvore em uma lista única de linhas visíveis, com paginação incremental por conjunto de irmãos.
- [x] Drag and drop para mover ramificações e controles para reordenar irmãos.
- [ ] Atalhos de teclado.
- [x] Autenticação por senha única, cookie de sessão, proteção CSRF, rate limit e bloqueio de listener não local sem senha.
- [ ] Sincronização somente se houver necessidade real.

O procedimento e as limitações dos benchmarks estão em PERFORMANCE.md.
