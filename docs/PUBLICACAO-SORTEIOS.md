# Publicação de sorteios — 28/12/2026

Publicação concluída usando `back/Publicar atualizacoes.bat`, que chama `deploy_lambdas.py`, no perfil `mundocolore`, conta `261955339827`. O processo terminou com código zero. Foram publicadas somente as quatro etapas pendentes; os demais módulos foram ignorados por já estarem atualizados.

## Versões publicadas

| Etapa | Versão local e publicada |
|---|---|
| DynamoDB | 1.0.3 |
| sorteios | 1.0.0 |
| sorteios_fanout | 1.0.0 |
| Frontend | 1.2.19 |

Ordem efetiva: DynamoDB → sorteios → sorteios_fanout → frontend. O script executou build Linux/ZIP, Terraform init/plan/apply, publicação das rotas REST e build/upload Angular, seguindo o fluxo existente.

Foi acrescentada uma conferência do plano salvo antes de aplicar: o JSON é analisado sem imprimir valores sensíveis, e remoções/substituições de recursos de negócio são bloqueadas. A rotação normal de arquivos do frontend e deployments WS permanece permitida. Os dois testes adicionais do mecanismo passaram, totalizando 13 testes Python.

## Recursos e endereços

- Administração: https://mundocolorestore.com/minha-conta/sorteios — requer administrador autenticado.
- Página pública: gerada pelo painel ao criar e abrir um evento; formato `/sorteio/:publicId`.
- REST reaproveitado: `https://b8i4etrh23.execute-api.sa-east-1.amazonaws.com/prod`.
- WebSocket exclusivo: `wss://w0bu3cg1q6.execute-api.sa-east-1.amazonaws.com/prod`.
- Tabela: `mundocolore-sorteios`, em `sa-east-1`.
- Lambdas: `lb_mundocolore-sorteios` e `lb_mundocolore-sorteios-fanout`.
- Filas: `mundocolore-sorteios-jobs` e `mundocolore-sorteios-dlq`.
- Distribuição CloudFront: `EKGPKM7XTSKEH`, domínio `dsea6qltqtd1y.cloudfront.net`.
- Invalidação: `IDZJGZ295FD7CLQWMC2QL8H0SS`, estado **Completed**.

As origens permitidas incluem domínio principal, www, endereço CloudFront atual e localhost de desenvolvimento. Os endereços principal e CloudFront retornaram o novo runtime do Angular.

O plano DynamoDB criou uma tabela, sem modificar/remover tabelas existentes. O módulo sorteios criou 51 recursos e o worker criou seis, sem destruir recursos existentes. No frontend houve a rotação esperada de seis arquivos novos, atualização de index.html e remoção de quatro arquivos antigos do build. Nenhum cadastro, pedido ou pagamento real foi alterado pelo teste.

## Verificações na AWS

O teste `back/sorteios/scripts/smoke-published.cjs` foi executado com opt-in explícito, um evento técnico temporário e dois visitantes sintéticos. O teste usa a função administrativa fictícia já existente no projeto, sem registrar novo usuário administrativo e sem imprimir credenciais.

Resultados:

- Administração autenticada acessível; chamada administrativa sem token retorna 401.
- Entrada anônima, conexão WS e confirmação de presença funcionando.
- Chat público entregue aos dois visitantes pelo worker.
- Moderação silenciosa preserva a mensagem para o autor/admin, sem entrega ao outro visitante; histórico público também é filtrado.
- Resultado reservado não aparece antes da revelação.
- Worker revela o primeiro ganhador pré-definido e sorteia outra pessoa na segunda posição.
- Bloqueios por credencial e por IP retornam 403 conforme o escopo do evento.
- Evento técnico e seus registros foram removidos ao final. Consulta consistente ao catálogo confirmou zero eventos remanescentes.
- Fila de jobs e DLQ com zero mensagens visíveis, em processamento ou atrasadas após a limpeza.
- Mapeamentos de Stream/SQS habilitados; Stream reportou processamento OK.
- Endpoints de saúde existentes de usuários, pedidos e produtos continuaram com HTTP 200.

Não foi criado sorteio real nem compartilhado link com participantes. O painel está disponível para o administrador criar o primeiro evento.

## Limites e pendências operacionais

**A conta tem cota regional de apenas 10 execuções Lambda simultâneas, compartilhadas.** Isso não limita o WebSocket a dez visitantes, mas limita o processamento simultâneo dos eventos. O consumidor SQS foi configurado com no máximo duas execuções paralelas para reduzir disputa. Não foi solicitado aumento de cota nem reservado o pool da loja.

O teste funcional com dois visitantes passou. **Carga de 200 usuários não foi executada em produção**; validar capacidade/latência e avaliar aumento da cota antes do evento cheio. Não considerar a publicação como certificação de carga.

`npm ci` informou 104 alertas de dependências do lock atual, incluindo nove críticos. Não foram executados `npm audit fix` ou atualizações automáticas de bibliotecas durante a publicação. O build Angular concluiu com avisos de CommonJS e orçamento inicial de bundle. Esses pontos precisam de revisão própria, preservando compatibilidade do projeto.

Arquivos de versão publicada foram atualizados somente após sucesso das respectivas etapas. Segredos e estados Terraform permanecem fora do versionamento conforme o padrão existente.
