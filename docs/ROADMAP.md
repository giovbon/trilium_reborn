# Roadmap

## Marco 0 — Fundação (este pacote)

- [x] Projeto Go + SolidJS + Vite.
- [x] SQLite e migrations.
- [x] Notes, branches e attributes básicos.
- [x] FTS5.
- [x] Árvore com carregamento sob demanda.
- [x] Edição simples no navegador.

## Marco 1 — Núcleo consistente

- [ ] Testes de integração HTTP + SQLite.
- [ ] Transações de operações compostas e invariantes explícitas.
- [ ] Reordenação de branches.
- [ ] Desvincular a última branch com política definida para notas órfãs.
- [ ] Lixeira e restauração.
- [ ] Autossalvamento com debounce e controle de concorrência (`updatedAt`/ETag).
- [ ] Paginação e limites explícitos nas APIs.
- [ ] Melhor tratamento de erros e logging estruturado.

## Marco 2 — Conteúdo e edição

- [ ] Definir schema de documento persistido (ProseMirror JSON ou formato próprio).
- [ ] TipTap/ProseMirror integrado sem dependência React.
- [ ] CodeMirror para notas de código.
- [ ] Links internos e backlinks.
- [ ] Renderização segura de conteúdo.

## Marco 3 — Recursos de conhecimento

- [ ] Herança de atributos com regras testadas.
- [ ] Histórico de revisões.
- [ ] Anexos e blobs com armazenamento por hash.
- [ ] Importador do banco Trilium e relatório de incompatibilidades.
- [ ] Exportação e backup.

## Marco 4 — Estabilidade e escala

- [ ] Testes de carga e benchmarks reais.
- [ ] Pool SQLite ajustado após medição.
- [ ] Virtualização da árvore para bibliotecas grandes.
- [ ] Drag and drop e atalhos de teclado.
- [ ] Autenticação antes de qualquer exposição à rede.
- [ ] Sincronização somente se houver necessidade real.
