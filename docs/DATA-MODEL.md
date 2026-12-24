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

Atributos `label` e `relation`, com nome, valor, ordenação e flag `is_inheritable`.

A herança é calculada na leitura, sem criar cópias na tabela:

- A nota recebe os atributos de seus ancestrais cuja própria flag `is_inheritable` é verdadeira.
- A busca percorre todas as relações `branches`, portanto considera todos os caminhos quando uma nota possui múltiplos pais. Um ancestral alcançado por mais de um caminho contribui uma única vez por ID de atributo.
- Um atributo herdado continua pertencendo à nota de origem; o resultado da API informa o título dessa origem e a interface o exibe como somente leitura.
- A flag pertence ao atributo. Uma nota intermediária não precisa repetir ou reexportar o atributo para que ele continue chegando aos descendentes.
- Notas excluídas logicamente não transmitem atributos; a travessia não atravessa um ancestral excluído.
- Atributos locais da própria nota não aparecem na coleção herdada. Atributos homônimos de ancestrais diferentes permanecem distintos.

O endpoint `GET /api/notes/{id}/inherited-attributes` retorna essa coleção e aceita a mesma paginação das demais listagens.

## notes_fts

Índice FTS5 de título e texto de conteúdo. É um dado derivado: triggers atualizam o índice quando uma nota é criada, alterada ou fisicamente removida. Para documentos ricos, `notes.content` contém uma projeção textual derivada de `document_json`, sem marcas ou formatação.

## Próximos campos a considerar

Antes de importar bancos Trilium, precisamos mapear com cuidado: `blobId`, `isProtected`, `deleteId`, datas UTC, IDs nativos, atributos especiais, revisions, blobs, e semântica exata de branch prefix/expanded/hoisted. Não assumir compatibilidade binária com o esquema original.
