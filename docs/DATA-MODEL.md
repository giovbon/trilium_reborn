# Modelo de dados v1

## notes

Representa a nota propriamente dita: identidade, título, tipo, MIME, conteúdo, documento opcional e timestamps. `is_deleted` implementa a exclusão lógica.

- `content`: texto simples de notas legadas ou projeção textual do documento rico para pesquisa.
- `document_json`: JSON ProseMirror v1 para notas ricas; permanece `NULL` em notas de texto simples.
- `document_version`: versão do schema do documento, atualmente 1.

A migration de documentos é aditiva. Notas já existentes permanecem com seu texto original e `document_json = NULL`; nenhuma conversão automática é executada.

## branches

Representa a colocação de uma nota na hierarquia. `parent_id IS NULL` indica o nó virtual raiz. A combinação `(parent_id, child_id)` é única. Separar nota e ramificação suporta múltiplos pais e evita duplicar conteúdo.

O conjunto de relações deve permanecer acíclico. A API verifica ciclos ao anexar uma nota existente sob outro pai.

## attributes

Atributos `label` e `relation`, com nome, valor, ordenação e flag de herança. A interpretação de herança e as regras completas de compatibilidade com Trilium ainda precisam ser especificadas.

## notes_fts

Índice FTS5 de título e texto de conteúdo. É um dado derivado: triggers atualizam o índice quando uma nota é criada, alterada ou fisicamente removida. Para documentos ricos, `notes.content` contém uma projeção textual derivada de `document_json`, sem marcas ou formatação.

## Próximos campos a considerar

Antes de importar bancos Trilium, precisamos mapear com cuidado: `blobId`, `isProtected`, `deleteId`, datas UTC, IDs nativos, atributos especiais, revisions, blobs, e semântica exata de branch prefix/expanded/hoisted. Não assumir compatibilidade binária com o esquema original.
