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

## Resultado de referência inicial

Uma execução de CI em 24/12/2026, em um runner AMD EPYC 9V45, apresentou estes resultados para a carga mista:

| Pool | Tempo por operação | Espera no pool por operação |
|---:|---:|---:|
| 1 conexão | 7,82 ms | 23,38 ms |
| 2 conexões | 5,39 ms | 10,62 ms |
| 4 conexões | 7,76 ms | 0 ms |
| 8 conexões | 8,07 ms | 0 ms |

Duas conexões foram escolhidas como padrão inicial por apresentarem o melhor tempo nessa execução, sem manter conexões adicionais sem ganho. É uma referência observacional, não um limite de desempenho nem prova de que o mesmo resultado ocorrerá em outro equipamento.

## Como interpretar

Os resultados dependem do processador, armazenamento, versão do Go, versão do driver SQLite e carga do sistema. Compare execuções no mesmo equipamento e com a mesma versão do código; não use um número de CI como meta rígida.

O benchmark concorrente é somente de leitura. Ele ajuda a avaliar contenção do pool em acessos simultâneos, mas não representa uma carga mista de escrita, sincronização ou múltiplos usuários. A configuração de produção deve ser reavaliada caso esse perfil mude. Os testes de conexão também validam as pragmas por conexão e a integridade de escritas concorrentes.

A árvore já carrega filhos sob demanda e a API tem paginação. O benchmark mede o custo no banco, não o tempo de renderização do DOM; a decisão sobre virtualização da interface deve ser feita separadamente com uma biblioteca grande e medição no navegador.
