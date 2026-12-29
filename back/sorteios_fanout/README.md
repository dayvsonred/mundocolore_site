# Worker de sorteios

Lambda independente no padrão atual do projeto: main.go/go.mod, bootstrap, ZIP, infra Terraform e version_local/version_update. Reutiliza `mundocolore/sorteios/pkg/worker` por replace local no go.mod. Não importe diretamente o pacote internal do outro módulo.

Processa INSERTs filtrados da outbox DynamoDB, coloca jobs no SQS e consome a fila para revelar rodadas/distribuir notificações. Stream e SQS possuem resposta parcial de lote. Eventos duplicados não criam novos ganhadores; callbacks podem repetir, e o cliente deduplica IDs. Falhas são repetidas com limite e encaminhadas à DLQ. A DLQ não é consumida automaticamente: revisar tipo/origem e causa antes de reprocessar, pois contém falhas de Stream e da fila.

Publicar depois de back/dynamoDB e back/sorteios. O script passa websocket_api_id, websocket_management_endpoint e websocket_stage via outputs. Não recria tabela, filas ou gateways. Mudar código compartilhado no módulo sorteios força rebuild deste worker. Publicado em 28/12/2026, versão 1.0.0; os testes funcionais de chat, moderação e revelação passaram na AWS. O mapping SQS limita o consumo a duas execuções paralelas.

Consulte [documentação principal](../sorteios/README.md) para contratos, testes, ordem de publicação e operação.
