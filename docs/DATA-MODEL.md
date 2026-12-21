# Modelo de dados v0

## notes

Representa a nota propriamente dita: identidade, título, tipo, MIME, conteúdo e timestamps. `is_deleted` é uma exclusão lógica inicial; a interface de lixeira/restauração ainda não foi implementada.

## branches

Representa a colocação de uma nota na hierarquia. `parent_id IS NULL` indica o nó virtual raiz. A combinação `(parent_id, child_id)` é única. Separar nota e ramificação suporta múltiplos pais e evita duplicar conteúdo.

O conjunto de relações deve permanecer acíclico. A API verifica ciclos ao anexar uma nota existente sob outro pai.

## attributes

Atributos `label` e `relation`, com nome, valor, ordenação e flag de herança. A interpretação de herança e as regras completas de compatibilidade com Trilium ainda precisam ser especificadas.

## notes_fts

Índice FTS5 de título e conteúdo. É um dado derivado: triggers atualizam o índice quando uma nota é criada, alterada ou fisicamente removida. Notas excluídas logicamente são filtradas pelo join com `notes`.

## Próximos campos a considerar

Antes de importar bancos Trilium, precisamos mapear com cuidado: `blobId`, `isProtected`, `deleteId`, datas UTC, IDs nativos, formatos de conteúdo, atributos especiais, revisions, blobs, e semântica exata de branch prefix/expanded/hoisted. Não assumir compatibilidade binária com o esquema original.
