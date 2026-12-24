# Arquitetura inicial

## Objetivo

Construir uma aplicação de conhecimento pessoal acessível pelo navegador, com um processo Go que serve a API HTTP, persiste os dados em SQLite e entrega os arquivos estáticos do frontend SolidJS.

## Separação

- `notes`: identidade, metadados e conteúdo lógico da nota.
- `branches`: relações hierárquicas entre notas. A mesma nota pode ter mais de um pai.
- `attributes`: metadados no formato de labels associados a uma nota.
- `note_attachments`: referências de anexos posicionadas na árvore sob notas ou na raiz.
- `blobs`: metadados de conteúdo imutável endereçado por SHA-256; os bytes ficam no diretório de blobs.
- `notes_fts`: índice derivado para pesquisa, mantido por triggers SQLite.
- Exportações e backups são empacotados em ZIP; o backup inclui snapshot SQLite independente e os blobs, e a exportação portátil inclui dados JSON e blobs.

SQLite é a fonte de verdade para notas, relações e referências de anexos. Os bytes dos anexos ficam em arquivos endereçados por SHA-256, fora do banco; o diretório de blobs deve acompanhar o arquivo SQLite em backups. A árvore não é carregada inteira em RAM nem renderizada integralmente no DOM: cada conjunto de irmãos é buscado em páginas de 200 itens, filhos são consultados somente ao expandir um ramo e a interface achata apenas os ramos expandidos. A lista usa janela de altura fixa (32 px por linha) com dez linhas de margem antes/depois da área visível; páginas adicionais são solicitadas quando o fim de um conjunto de irmãos se aproxima da janela de rolagem.

## Pool de conexões SQLite

A aplicação usa até duas conexões SQLite. A decisão foi tomada após benchmarks de leituras da árvore e pesquisa FTS5 em um conjunto sintético de 12 mil notas: no primeiro baseline de CI, duas conexões tiveram menor tempo na carga mista concorrente que uma, quatro ou oito. O valor é conservador; SQLite continua serializando escritores.

As configurações que pertencem a cada conexão (foreign_keys, synchronous, busy_timeout e temp_store) são aplicadas por um connection hook do driver, inclusive quando o pool abre uma conexão posteriormente. WAL é habilitado uma vez para o arquivo do banco. Testes verificam os pragmas nas conexões do pool e executam inserts concorrentes.

Os números do baseline são dependentes da máquina e não devem ser tratados como garantia de latência. Consulte [PERFORMANCE.md](PERFORMANCE.md) para reproduzir e interpretar as medições.

## Conteúdo de notas

Notas simples mantêm o texto original em `notes.content`. Notas ricas armazenam o JSON ProseMirror em `notes.document_json`, identificado por `notes.document_version`. A coluna `content` recebe somente uma projeção textual para manter a pesquisa FTS5 e compatibilidade com clientes antigos.

A versão 1 é um subconjunto de nós e marcas compatível com o StarterKit do TipTap. A validação acontece na API antes da persistência. A especificação está em [DOCUMENT-FORMAT.md](DOCUMENT-FORMAT.md).

## Processo de desenvolvimento

No WSL, Vite funciona como servidor de desenvolvimento e encaminha `/api` ao Go. Na build, Vite escreve diretamente em `backend/internal/web/dist`; `go:embed` inclui esses assets no executável.

## Autenticação

O processo recebe a senha por `NOTES_AUTH_PASSWORD`, deriva um verificador PBKDF2-HMAC-SHA256 com salt aleatório e mantém apenas o hash em memória. O navegador recebe cookie de sessão `HttpOnly` e `SameSite=Strict`; sessões têm validade deslizante de 12 horas e são revogadas ao encerrar a sessão ou reiniciar o processo. O middleware protege todos os endpoints de dados, incluindo anexos, exportação e backup; apenas health check, status/login e assets estáticos ficam públicos. Tentativas de login são limitadas por IP e mutações validam a origem da requisição.

A autenticação não substitui TLS: para acesso remoto, mantenha o backend local e use proxy reverso/túnel com HTTPS, encaminhando `X-Forwarded-Proto: https` e o host original.

## Limites da primeira versão

- Single-user; o listener padrão é `127.0.0.1`.
- Autenticação por senha única opcional no modo local e obrigatória em listeners não locais; sessões opacas ficam em memória e protegem todas as rotas de dados. A publicação web deve ocorrer por HTTPS.
- A interface usa um painel de detalhes à direita para atributos, atributos herdados e backlinks; a barra lateral de notas é redimensionável.
- Sem sincronização ou colaboração.
- Sem execução de scripts de notas.
- Sem importação automática da base Trilium.
