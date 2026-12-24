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

## blobs e note_attachments

`blobs` armazena uma única entrada por SHA-256 do conteúdo, com tamanho, MIME detectado e data de criação. Os bytes ficam fora do SQLite, em arquivos endereçados pelo hash e distribuídos em diretórios pelo prefixo do hash: `<blob-dir>/<primeiros-dois-caracteres>/<sha256>`.

`note_attachments` representa a referência de um arquivo em uma nota. O nome do arquivo pertence à referência, não ao blob: o mesmo conteúdo pode aparecer com nomes diferentes em notas distintas sem duplicar bytes.

- O upload é limitado a 16 MiB por arquivo; nome, MIME e tamanho são validados no servidor.
- O nome recebido é reduzido a um nome de arquivo simples; o download usa `Content-Disposition: attachment` e `X-Content-Type-Options: nosniff`.
- Ao remover uma referência, o blob só é apagado quando não restar nenhuma outra referência.
- A exclusão lógica da nota preserva anexos e blobs. A lixeira impede listar/baixar anexos enquanto a nota estiver excluída; restaurá-la reabre o acesso.
- O diretório de blobs é independente do banco e precisa ser copiado junto com o SQLite para um backup completo.

A migration `003_attachment_blobs.sql` só acrescenta as tabelas e índices; não altera notas ou atributos existentes.

## Exportação e backup

O backup completo inclui um snapshot SQLite independente, criado por VACUUM INTO, e todos os blobs referenciados, com manifesto de SHA-256 e tamanho. O endpoint mantém o bloqueio usado por uploads e remoções de anexos durante a captura e cópia dos blobs, evitando misturar referências de uma operação com arquivos de outra.

A exportação portátil inclui todas as notas (inclusive excluídas logicamente), documentos, branches, atributos, anexos e metadados de blobs em export.json, além dos arquivos binários em blobs/. O formato é versionado e não inclui índices derivados como FTS5. Ainda não existe importador de notes-core-export.

## notes_fts

Índice FTS5 de título e texto de conteúdo. É um dado derivado: triggers atualizam o índice quando uma nota é criada, alterada ou fisicamente removida. Para documentos ricos, `notes.content` contém uma projeção textual derivada de `document_json`, sem marcas ou formatação.

## Próximos campos a considerar

Antes de importar bancos Trilium, precisamos mapear com cuidado: `blobId`, `isProtected`, `deleteId`, datas UTC, IDs nativos, atributos especiais, revisions, blobs, e semântica exata de branch prefix/expanded/hoisted. Não assumir compatibilidade binária com o esquema original.
