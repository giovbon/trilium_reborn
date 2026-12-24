# Desempenho e benchmarks

Os benchmarks usam um SQLite temporário criado em testing.B.TempDir(); nunca abrem o banco configurado pela aplicação nem leem os dados do usuário.

## Executar

Na raiz do repositório:

~~~bash
make bench
~~~

Ou diretamente:

~~~bash
cd backend
go test -run '^$' -bench '^BenchmarkSQLiteReadPaths$' -benchmem -benchtime=2s ./internal/database
~~~

Para reduzir a influência de uma execução isolada:

~~~bash
cd backend
go test -run '^$' -bench '^BenchmarkSQLiteReadPaths$' -benchmem -benchtime=2s -count=3 ./internal/database
~~~

## Carga usada

O fixture cria um caderno raiz com 12.000 notas filhas. Dez por cento dos conteúdos contêm o termo needle, produzindo resultados suficientes para medir a pesquisa FTS5 e sua paginação. Os inserts são feitos em uma transação e o tempo de preparação não entra na medição.

O benchmark executa:

- **TreePage:** contagem e primeira página de 100 filhos, incluindo a verificação de existência de filhos usada pela API.
- **SearchPage:** contagem FTS5 e primeira página de 50 resultados com snippet.
- **ConcurrentMixedReads:** carga paralela com 75% de leituras da árvore e 25% de pesquisa. Compara pools de 1, 2, 4 e 8 conexões e informa também pool-waits/op e pool-wait-ns/op, derivados de database/sql.DBStats.

As consultas reproduzem as operações SQL usadas pelos handlers. A preparação do banco e a carga inicial ficam fora do cronômetro.

## Como interpretar

Os resultados dependem do processador, armazenamento, versão do Go, versão do driver SQLite e carga do sistema. Compare execuções no mesmo equipamento e com a mesma versão do código; não use um número de CI como meta rígida de desempenho.

O benchmark concorrente é somente de leitura. Ele ajuda a avaliar contenção do pool em acessos simultâneos, mas não representa uma carga mista de escrita, sincronização ou múltiplos usuários. Por isso, não altera automaticamente o número de conexões de produção. Qualquer mudança no pool deve preservar as pragmas SQLite por conexão, manter a integridade sob escrita e ser validada com testes de concorrência antes de ser adotada.

A árvore já carrega filhos sob demanda e a API tem paginação. O benchmark mede o custo no banco, não o tempo de renderização do DOM; a decisão sobre virtualização da interface deve ser feita separadamente com uma biblioteca grande e medição no navegador.
