# Plano técnico — Sorteio, gerenciamento, chat e presença

Data da análise: 27/12/2026. Implementação e publicação autorizadas e concluídas em 28/12/2026. Região: `sa-east-1` (São Paulo). Decisão de arquitetura: **opção B híbrida**, com WebSocket exclusivo do sorteio e REST existente para cadastro, administração e recuperação. O corpo abaixo preserva o planejamento original; o estado implementado está em [back/sorteios/README.md](../back/sorteios/README.md), e a publicação/verificação na AWS está em [PUBLICACAO-SORTEIOS.md](PUBLICACAO-SORTEIOS.md). O teste funcional com dois visitantes passou; carga de 200 ainda não foi executada, e a conta apresentou cota compartilhada de 10 execuções Lambda simultâneas. Os custos continuam sendo estimativas prévias.

## 1. Resumo executivo e escopo

Adotar a **Opção B: novo API Gateway WebSocket exclusivo do sorteio**, Lambdas Go e uma tabela DynamoDB própria, mantendo o gateway REST existente para cadastro, administração, entrada/tickets e recuperação do estado. Presença, chat e notificações de rodada usam WebSocket; a animação roda localmente e o servidor decide e persiste todos os resultados. Não enviar uma mensagem por nome animado.

Para 200 pessoas durante uma hora, uma vez ao mês, o modelo financeiro estima aproximadamente **US$ 0,36 para presença isolada B** e **US$ 0,63 para o evento completo B**, antes de franquias, tributos e margem operacional. A alternativa A permanece comparada: US$ 0,42 e US$ 2,39, respectivamente. A opção escolhida exige maior esforço de desenvolvimento, compensado pela entrega dirigida de eventos e pelo uso exclusivo do WebSocket nas páginas de sorteio, conforme a preferência do usuário.

O transporte será híbrido: REST para operações persistentes e recuperação; WebSocket para comunicação durante o evento. Não há polling HTTP de 3 s em operação normal de B. Continuarão necessários heartbeat de aplicação de 15 s, expiração lógica de 45 s, reconexão e sincronização por cursor, pois conexão aberta não garante presença nem entrega. A comparação A conserva a hipótese de polling de 3 s apenas como referência financeira/técnica. B oferece entrega imediata quando saudável, sem promessa de latência máxima absoluta.

Entregas futuras:

- Página pública **Sorteio**, em `/sorteio/:publicId`, sem login e sem menu de navegação do site.
- Página administrativa **Sorteio gerenciar**, em `/minha-conta/sorteios`, com lista e detalhe em `/minha-conta/sorteios/:eventId`, acessíveis pelo menu somente aos administradores.
- Cadastro de eventos, cards, link compartilhável, participantes das bases do site e manual e participantes exclusivos do evento.
- Visitante pode aceitar nome de uma ou duas letras previamente sugerido, gerar nome aleatório ou digitar outro nome. Nomes curtos são válidos; o identificador interno nunca é o nome.
- Indicadores separados de conexão do próprio visitante, total online, visibilidade e estado do sorteio.
- Rodadas com vários ganhadores, remoção dos vencedores da elegibilidade e configuração opcional de ganhadores pré-definidos.
- Chat de sala, moderação silenciosa por visitante e bloqueio de acesso por credencial e/ou IP.

O pedido atual inclui chat e comunicação do resultado para todos, prevalecendo sobre o trecho do prompt-base que diz não haver chat nem comunicação entre usuários. A comparação obrigatória permanece restrita a A e B; Function URL é uma variante de transporte da opção A.

**Limites desta investigação:** análise estática dos arquivos locais e consulta a fontes públicas oficiais. Terraform confirma recursos declarados; não confirma seu estado atual na conta. Não foram consultados AWS Billing, cotas efetivas, consumo compartilhado do Free Tier, credenciais, tráfego real ou configuração em produção. Estados Terraform e arquivos locais de segredos não foram usados como fonte de credenciais. Já havia alterações locais em módulos de pedidos e conta; devem ser preservadas na implementação.

## 2. Diagnóstico da arquitetura atual

### 2.1 Frontend

| Aspecto | Evidência no caminho real | Constatação |
|---|---|---|
| Framework | `site/package.json`, `site/package-lock.json` | Angular declarado `^14.2.1`; core travado em `14.2.1`; CLI/build 14.2; TypeScript `~4.8.3`; RxJS declarado `~7.5.0`, travado `7.5.7`; Zone.js 0.11 |
| Componentes | `site/src/app/features/`, `site/src/app/shared/`, `site/src/app/core/` | Arquitetura com NgModules, módulos funcionais e serviços injetáveis; usar esse padrão, sem migrar para standalone/signals |
| Rotas públicas | `site/src/app/app-routing.module.ts` | Lazy loading; existem `cadastro-cliente-externo` e `pedido-publico`; wildcard precisa continuar por último |
| Rotas admin | `site/src/app/features/account/account-routing.module.ts` | Conta protegida por `AuthGuard` na raiz; ações administrativas usam `AdminGuard` |
| Menu | `site/src/app/shared/components/user-sidebar/user-sidebar.component.ts` | Itens administrativos separados; consulta `refreshAdminStatus()` |
| Layout público | `site/src/app/app.component.ts` | Navbar global sempre renderizada atualmente; apenas criar uma rota sem sidebar não a remove |
| HTTP | `site/src/app/core/core.module.ts` | `HttpClientModule` disponível; `SpinnerInterceptor` ativo; registro do `AuthInterceptor` comentado |
| Interceptors | `site/src/app/core/interceptors/auth.interceptor.ts`, `spinner.interceptor.ts` | AuthInterceptor é pass-through; serviços montam Bearer explicitamente. Spinner aparece para toda requisição, inadequado ao polling |
| Login e sessão | `site/src/app/core/services/auth.service.ts` | Login próprio e Google; JWT em `localStorage`, `currentUser`, `getToken()`, `getCurrentUser()`, `logout()`; sem fluxo de refresh token identificado nesse serviço |
| Identidade | mesmo serviço | `id`/`id_user`, nome e `isAdmin` locais; são conveniência de UI, não autorização confiável |
| Admin | `site/src/app/core/guards/admin.guard.ts` | Consulta `/users/admin/check`, redireciona quando não autorizado; backend também deve validar cada operação |
| Estado | serviços de core, inclusive `cart.service.ts` | Estado por serviços/Observables e armazenamento local; não identificado NgRx no package.json |
| RxJS e ciclo de vida | `features/public-order/public-order.module.ts`, `features/account/external-registrations/external-registrations.component.ts` | Há `timer(0,15000)`, HttpClient, unsubscribe em OnDestroy e padrão `Subject` + `takeUntil` reutilizáveis |
| Analytics | `core/services/analytics.service.ts`, `app-routing.module.ts` | Registra page views, não presença contínua. Dados enviados pelo cliente não devem autenticar visitantes |
| Clientes manuais | `core/services/manual-orders.service.ts` | Serviço de requests autenticados e paginação, reutilizável para busca administrativa |
| Usuários do site | `core/services/credit-colore.service.ts`, `features/account/admin-users/admin-users.component.ts` | Listagem existente via `/credit-colore/admin/users`; tem filtros/paginação de UI, mas backend usa varreduras |
| Bibliotecas | `site/package.json` | Angular Material/CDK, JWT helpers, ngx-logger, forms, QRCode, entre outras; nenhuma dependência WebSocket/chat/confete dedicada |
| Ambientes | `site/src/environments/environment.ts`, `environment.prod.ts` | `apiUrl` aponta ao estágio REST `/prod` em `sa-east-1`; produção também possui assets via CloudFront |
| Proxy/build | `site/proxy.conf.json`, `site/angular.json` | `/api` é reescrito para `/prod`; produção substitui environment; orçamento de bundle inicial 500 kB de aviso/2 MB de erro |

Não foram encontrados clientes WebSocket, RxJS `webSocket`, Function URLs ou recursos com `protocol_type = "WEBSOCKET"` nos fontes e Terraform inspecionados. Há uma API **HTTP v2** específica de contato; ela não é WebSocket e não é o gateway principal usado pelo frontend.

### 2.2 Backend, dados e infraestrutura

| Recurso | Evidência | Constatação/reuso |
|---|---|---|
| API principal | `back/lambdas_gateway_externo/infra/main.tf` | `aws_api_gateway_rest_api.mundocolore_gateway`, nome `mundocolore-gateway`, região São Paulo; distinguir REST API de produto HTTP API |
| Backend | `back/*/main.go`, `back/*/go.mod` | Lambdas em Go, handlers por módulo; exemplo login declara Go 1.21, aws-lambda-go, SDK AWS Go v1 e jwt/v5 |
| Runtime | `back/*/infra/main.tf` | Maioria `provided.al2023`, handlers bootstrap; memórias 128–512 MB e timeouts curtos. Contato declara `provided.al2` |
| Lambdas existentes | diretórios `back/` e seus Terraform | `login`, `users`, `addresses`, `products`, `orders`, `payments`, `credit_colore`, `analytics_control`, `orders_danfe`, `contact`, `send_email`, `email_inbound`, `email_mailbox` |
| APIs e integrações | `back/analytics_control/infra/main.tf`, `back/orders_danfe/infra/main.tf` | REST `AWS_PROXY`, métodos frequentemente `authorization = NONE`, JWT validado dentro da Lambda |
| API de contato | `back/contact/infra/main.tf` | `aws_apigatewayv2_api` com protocolo HTTP e estágio `$default`; infraestrutura separada |
| Auth | `back/login/internal/login/handlers.go`, `back/users/internal/users/handlers.go` | JWT HS256 próprio com `user_id`, `sub`, `iat`, `exp`; login declara validade de 86.400 segundos. Não identificado Cognito |
| Admin confiável | `back/orders_danfe/internal/danfe/routes.go`, `back/analytics_control/internal/analyticscontrol/handlers.go` | Validação de JWT e GetItem na tabela `mundocolore-role`, verificando `active` e `deactivated_at` |
| Modelo robusto de JWT | `back/orders_danfe/internal/danfe/routes.go` | Falha fechada sem segredo configurado, algoritmo HS256 permitido explicitamente e expiração obrigatória; usar esse padrão no novo módulo |
| DynamoDB principal | `back/dynamoDB/main.tf`, `variables.tf` | PAY_PER_REQUEST nas definições padrão; users, role, credit, products, orders, addresses, payments, emails e analytics; índices por entidade |
| DynamoDB manual | `back/dynamoDB/manual.tf` | Tabelas log, DANFE, orders-manual e customers-manual com `pk`/`sk`, GSIs e PAY_PER_REQUEST |
| Presença atual | `back/analytics_control/README.md`, handlers e esquema analytics | Analytics usa `server_day` + `server_at_event_id`; health/online é saúde da Lambda, não pessoas online. Não há tabela/contratos de presença identificados |
| Clientes manuais | `back/orders_danfe/internal/danfe/customer_list.go`, `routes.go` | Consulta paginada pelo índice g1/CUSTOMERS, filtros e exclusão de clientes mesclados; importar referência e snapshot do nome |
| Usuários do site | `back/credit_colore/internal/creditcolore/handlers.go` | `HandleListUsers` utiliza rotinas de Scan; reutilizar apenas em busca explícita do administrador, nunca a cada heartbeat/sync |
| Transações | `back/orders_danfe/internal/danfe/store.go` | Padrão local de condições e TransactWriteItems, útil como referência para concorrência das rodadas |
| IAM | Terraform por Lambda | Há políticas específicas, mas contato usa AmazonDynamoDBFullAccess; não copiar permissões amplas para sorteio |
| CORS | handlers de analytics e DANFE | Allow-Origin `*` e Bearer permitido; novo módulo deve explicitar origens, métodos e headers necessários |
| Logs | Terraform das Lambdas | AWSLambdaBasicExecutionRole presente; não identificados grupos com retenção explícita/alarmes/tracing uniformes nos módulos inspecionados |
| Hospedagem | `infra/terraform/main.tf` | S3 privado + CloudFront, fallback SPA 403/404 para index.html e HTTPS; `/webhook/*` encaminha à API; sem comportamento genérico `/sorteio` para backend |
| Deploy | `back/deploy_lambdas.py`, `back/DEPLOY_LAMBDAS.md`, `infra/README.md` | Script local Python, build Linux AMD64, ZIP e Terraform; versões `version_local`/`version_update`; frontend publicado por último |

Não foi identificada pasta `.github` nem pipeline CI central nos caminhos pesquisados. Não presumir que os recursos declarados ou permissões locais equivalem ao ambiente remoto. O script de deploy descobre módulos com go.mod + main.go + infra/main.tf, mas cria novo deployment REST explicitamente apenas para `payments` e `orders_danfe`: incluir sorteios nesse comportamento durante a implementação é necessário.

## 3. Recursos existentes reutilizáveis

Reusar Angular Router, Forms/ReactiveForms e Material; HttpClient; RxJS timer, exhaustMap, retry, Subject e takeUntil; AuthenticationService/AdminGuard; sidebar administrativa; gateway REST, região e padrão de integração Lambda; tabela role; consultas existentes de clientes e usuários, sob autorização; organização Go por domínio; Terraform e script de deploy; hospedagem e fallback SPA.

Não reutilizar page views como heartbeat, nem misturar presença efêmera com pedidos, clientes, crédito ou a tabela analytics. O esquema analytics não permite consultar um evento/usuário sem indexação adicional e gravaria histórico desnecessário se um heartbeat virasse um novo evento analítico.

Para a opção B escolhida são necessários **duas Lambdas adicionais e uma tabela adicional**, reunindo domínio de sorteio e presença. Seguir o padrão de um diretório Go com `infra/` por Lambda: `back/sorteios/` para HTTP/WS e `back/sorteios_fanout/` para o worker. A tabela continua centralizada em `back/dynamoDB/`. Uma segunda tabela exclusiva para presença não é necessária neste porte; adaptar tabelas de clientes/pedidos aumentaria acoplamento, permissões, retenção e risco de regressão.

## 4. Duas arquiteturas propostas

### 4.1 Opção A — HTTP + Lambda + DynamoDB

1. Público abre o link e consulta somente metadados públicos. Backend emite identidade anônima e credencial opaca ao entrar; login do site é opcional e verificado quando usado.
2. `RafflePresenceService`, fornecido no escopo da página, inicia uma lease por aba e heartbeat nominal de 15 s. Primeira confirmação ocorre no join; próximos envios têm fase inicial aleatória de 0–15 s e pequena variação limitada, sem acumular atraso crescente.
3. Lambda atualiza `lastSeen`, visibilidade, sequência e lease de modo condicional. Horários do servidor são a fonte oficial.
4. Online significa existir ao menos uma lease não encerrada com `lastSeen > serverNow - 45 s`. Ausência de confirmação vira “sem confirmação”; não prova que a pessoa fechou o navegador.
5. Admin consulta presença a cada 15 s, com Query por evento e deduplicação; nenhum Scan na presença.
6. Durante evento aberto, `RaffleSyncService` consulta snapshot/version e novas mensagens a cada 3 s enquanto visível. Em segundo plano, reduzir sync a 15 s; heartbeat continua tentando a cada 15 s, sujeito à suspensão do navegador.
7. Componente cancela timers/listeners/requests ao sair da rota, ao trocar eventId ou ao encerrar evento. Atualizar nome não cria nova identidade.
8. `pagehide` tenta saída com `fetch(..., {keepalive:true})`; não depender desse envio. Retorno do bfcache por `pageshow` deve revalidar/reativar a lease.

Nenhuma Lambda fica em loop. Cada request termina em milissegundos/segundos; animação e espera acontecem no navegador. Propor timeout de 10 s e 256 MB inicialmente, sem provisioned concurrency, ajustando após medição. Todas as invocações ficam muito abaixo do teto de 15 minutos estabelecido neste pedido; nenhuma conexão mantém uma invocação viva durante o evento.

**Function URL:** não foi encontrada no projeto. Como variante A, elimina tarifa de gateway, mas exigiria nova URL/configuração, adaptação para payload v2, segurança/rate limit próprios e autenticação implementada pela aplicação com auth NONE, ou assinatura AWS com IAM. JWT próprio não é validado automaticamente por Function URL. Não vale substituir a API existente para economizar centavos na presença ou cerca de US$ 1,2 no exemplo completo. Ver [comparação oficial de Function URL e API Gateway](https://docs.aws.amazon.com/en_en/lambda/latest/dg/furls-http-invoke-decision.html).

### 4.2 Intervalos de heartbeat

Valores para 200 usuários em 60 minutos; somente heartbeats, sem join, leave, painel ou chat. Cada heartbeat custa uma invocação, uma escrita de até 1 KiB e três leituras fortes de até 4 KiB no orçamento conservador.

| Intervalo | Heartbeats | Média req/s | Expiração sugerida: 3 intervalos | Custo REST apenas | Aproximação do subtotal variável* |
|---|---:|---:|---:|---:|---:|
| 5 s | 144.000 | 40,00 | 15 s | US$ 0,612 | US$ 1,182 |
| 10 s | 72.000 | 20,00 | 30 s | US$ 0,306 | US$ 0,591 |
| **15 s** | **48.000** | **13,33** | **45 s** | **US$ 0,204** | **US$ 0,394** |
| 30 s | 24.000 | 6,67 | 90 s | US$ 0,102 | US$ 0,197 |
| 60 s | 12.000 | 3,33 | 180 s | US$ 0,051 | US$ 0,099 |

\* Inclui Lambda a 100 ms/256 MB, DDB e ingestão de logs a 2 KiB/invocação; exclui OPTIONS, transferência e armazenamento, detalhados adiante. Preços consultados para São Paulo.

15 s equilibra duas confirmações perdidas sem falso offline imediato, detecção lógica em até aproximadamente 45 s desde a última confirmação e baixo volume. Heartbeat de 5 s não melhora a fluidez da animação e ainda sofre suspensão mobile. Com polling administrativo de 15 s, a mudança pode ser vista em até aproximadamente **60 s + latência**. Não há limite absoluto durante indisponibilidade do backend/rede.

### 4.3 Opção B — API Gateway WebSocket + Lambda + DynamoDB

- Manter REST para cadastro/admin/join e emitir ticket de conexão curto, de uso único, válido por aproximadamente 60 s e vinculado a evento, visitante e sessão.
- Novo gateway v2 WEBSOCKET com `$connect`, `$disconnect`, `$default`, `hello`, `presence`, `chat.send` e `sync`.
- Navegador usa WebSocket nativo, encapsulado em serviço; RxJS `webSocket` é possível e já faz parte da dependência RxJS. Não instalar socket.io: seu protocolo não é o protocolo simples desta API.
- `$connect` consome ticket condicionalmente e grava connectionId, identidade, sessão, prazo de autorização e evento. Verificar Origin e bloqueios no servidor. Não colocar JWT duradouro na URL. Se ticket estiver em query string, omitir query/segredos dos logs e manter sua curta validade/uso único.
- `$connect` retorna imediatamente; enviar snapshot apenas após `hello`, já com conexão estabelecida. Cada mensagem revalida associação, bloqueio e validade: o Gateway só faz autenticação de conexão no connect.
- Enviar mensagem de aplicação `presence` a cada 15 s para comparação de precisão igual à A. Intervalo de 30 s reduz consumo, mas levaria a expiração de 90 s. Pings de aplicação/acks são tarifados; quadros de controle WebSocket ping/pong não, e o JavaScript do navegador não oferece controle direto de ping de protocolo.
- Reconectar com jitter e backoff entre 1 e 30 s, novo ticket e recuperação por cursor/version. Idle de 10 min e duração máxima de 2 h exigem reconexão; não dependem de Lambda contínua.
- `$disconnect` é best effort. Online continua exigindo lease recente; TTL só limpa depois. Remover órfãos encontrados na Query de presença/fanout; `GoneException/410` invalida conexão. Não há necessidade de Lambda varrendo toda a tabela continuamente.
- Para evento completo, usar worker de fanout e fila SQS com DLQ. Outbox persistida junto ao estado evita perder broadcast após commit. DynamoDB Streams aciona o worker, que entrega jobs imediatos e jobs de revelação com atraso SQS; o worker também consome a fila. Revalidar `revealAt` antes de publicar e reprogramar se necessário. Sem dormir dentro da Lambda.
- Limitar concorrência de envio ao conjunto de até 200 conexões, dividir em lotes pequenos, repetir falhas transitórias e deduplicar por event/message ID no cliente. Destinatários de chat são definidos pelo servidor.

Presença isolada em B pode usar **uma Lambda** para integração HTTP e WS com dispatcher compatível com os dois eventos. Evento completo em B usa **duas Lambdas**: handlers HTTP/WS e worker de outbox/fila; dois entrypoints Go separados, compartilhando o domínio. Não é necessária Lambda authorizer adicional se o connect integrado validar o ticket; não é necessário scheduler para presença. A fila atende revelação e retry do evento, não mantém sockets.

Limites oficiais: conexão ociosa 10 min, duração 2 h, integração até 29 s, frame 32 KiB e mensagem até 128 KiB. Propor payloads abaixo de 4 KiB, snapshot de participantes paginado e nenhum fanout de heartbeat para todos. Ver [cotas WebSocket](https://docs.aws.amazon.com/apigateway/latest/developerguide/apigateway-execution-service-websocket-limits-table.html) e [connect/disconnect](https://docs.aws.amazon.com/apigateway/latest/developerguide/apigateway-websocket-api-route-keys-connect-disconnect.html).

## 5. Diagramas de arquitetura

### A — alternativa de comparação

```mermaid
flowchart LR
  P[Pagina publica Angular] -->|join heartbeat sync chat HTTPS| G[REST API existente]
  A[Admin Angular e JWT] -->|cadastro comandos presenca| G
  G --> L[Uma nova Lambda Go sorteios]
  L --> D[(Uma nova tabela sorteios)]
  L -->|validacao admin| R[(role existente)]
  L -->|validar importacao por ID| U[(users e customers-manual)]
  C[S3 e CloudFront existentes] --> P
  C --> A
  L --> O[Logs com retencao]
```

### B — arquitetura híbrida escolhida

```mermaid
flowchart LR
  P[Angular publico e admin] -->|join ticket e comandos| H[REST existente]
  P <-->|WSS mensagens e presenca| W[Novo API Gateway WebSocket]
  H --> L[Lambda handlers HTTP e WS]
  W --> L
  L --> D[(Tabela sorteios e outbox)]
  D -->|Streams da outbox| F[Lambda worker]
  F -->|jobs imediatos ou atrasados| Q[SQS com DLQ]
  Q --> F
  F -->|PostToConnection| W
  L --> R[(role e bases existentes)]
```

## 6. Diagramas de sequência

### A — entrada, presença, rodada e saída

```mermaid
sequenceDiagram
  participant V as Visitante Angular
  participant API as REST e Lambda
  participant DB as DynamoDB
  participant A as Admin
  V->>API: POST join nome e credencial de retomada opcional
  API->>DB: emitir identidade e lease
  API-->>V: bearer visitante sessionId serverNow
  loop a cada 15 s com jitter
    V->>API: POST presence seq e visibilidade
    API->>DB: Update condicional lastSeen
    API-->>V: confirmado onlineUntil
  end
  A->>API: POST round requestId expectedVersion
  API->>DB: transacao reserva vencedor e agenda timestamps
  API-->>A: roundId startAt revealAt
  loop sync incremental a cada 3 s
    V->>API: GET sync cursors
    API-->>V: estado publico sem vencedor antes de revealAt
  end
  Note over V: animacao local de varios nomes
  V->>API: GET sync depois de revealAt
  API->>DB: finalizar rodada uma unica vez
  API-->>V: vencedor oficial e proxima rodada
  Note over V: destaque e fogos locais
  V->>API: POST leave best effort
  API->>DB: encerrar somente esta lease
  Note over DB: sem leave, presenca expira logicamente
```

### B — conexão, mensagem e recuperação

```mermaid
sequenceDiagram
  participant V as Angular
  participant H as REST e handlers
  participant G as Gateway WebSocket
  participant D as DynamoDB
  participant F as Worker e fila
  V->>H: POST join ou ticket
  H-->>V: ticket curto
  V->>G: WSS connect com ticket
  G->>H: $connect connectionId
  H->>D: consumir ticket e vincular conexao
  H-->>G: 200 e finalizar invocacao
  V->>G: hello com cursor
  G->>H: hello
  H-->>V: snapshot via PostToConnection
  V->>G: chat.send com messageId
  G->>H: mensagem e connectionId
  H->>D: persistir mensagem e outbox
  D->>F: stream da outbox
  F->>F: enfileirar e consumir job
  F->>G: mensagens para destinatarios permitidos
  G-->>V: chat.message
  Note over H,G: Gateway mantem conexao; Lambda nao aguarda
  G->>H: $disconnect se entregue
  H->>D: invalidar apenas connectionId correspondente
  V->>H: recuperar ticket apos falha
  Note over V,D: reconexao e sincronizacao por cursor
```

## 7. Comparativo técnico

| Aspecto | A: HTTP | B: WebSocket |
|---|---|---|
| Presença sem interação | Heartbeats; nenhuma ação humana necessária | Mensagens de keepalive de aplicação; conexão aberta sozinha não prova aba ativa |
| Alterações Angular | Serviços HttpClient/RxJS similares a página pública existente | Novo ciclo socket, ticket, ack, reconexão e recuperação além do REST |
| Reuso | REST, módulos Go e deploy atuais | REST e dados reutilizados; gateway WSS e worker novos |
| Precisão da presença | Janela lógica configurável, 45 s proposta | Disconnect pode antecipar; lease de 45 s cobre falhas do disconnect |
| Chat | Polling incremental de 3 s, servidor filtra por destinatário | Entrega dirigida via fanout, normalmente mais rápida; sem garantia absoluta de entrega |
| Sorteio sincronizado | Timestamps futuros e recuperação de estado | Push de comandos/eventos, timestamps e recuperação ainda necessários |
| Navegador suspenso | Heartbeat pode parar | Socket e keepalive também podem parar |
| Recuperação | Próximo request e snapshot/version | Reconnect, novo ticket, cursor e snapshot/version |
| Operação sem eventos | Sem chamadas periódicas globais; somente armazenamento | Igual, desde que filas vazias e sem conexões/retries órfãos |
| Complexidade | Menor no projeto atual | Maior número de componentes e falhas de entrega |
| Melhor cenário | Baixo volume e latência de poucos segundos aceitável | Exigência de entrega interativa abaixo de um segundo, maior frequência ou volume |

## 8. Comparativo financeiro AWS

### 8.1 Fontes, tarifas e limites da estimativa

Valores em USD, sem impostos/câmbio, para um evento mensal na região `sa-east-1`. Tarifas por consumo inicial, sem descontos de compromisso. Consulta em 27/12/2026 a páginas oficiais e aos arquivos públicos da AWS Price List; não foi usada a tarifa de Virgínia para substituir a de São Paulo.

| Item | Tarifa usada |
|---|---:|
| API Gateway **REST** existente | US$ 4,25 / milhão de chamadas |
| HTTP API v2, apenas referência | US$ 1,59 / milhão; não usada nos totais de A |
| WebSocket mensagens de até 32 KiB | US$ 1,55 / milhão |
| WebSocket minutos conectados | US$ 0,388 / milhão |
| Lambda x86 solicitações | US$ 0,20 / milhão |
| Lambda x86 execução | US$ 0,0000166667 / GB-s |
| DynamoDB Standard sob demanda | US$ 0,9375 / milhão WRUs e US$ 0,1875 / milhão RRUs |
| DynamoDB provisionado | US$ 0,000975 / WCU-h e US$ 0,000195 / RCU-h |
| DynamoDB armazenamento | US$ 0,375 / GB-mês |
| DynamoDB PITR, se ativado | US$ 0,30 / GB-mês; não obrigatório para leases |
| CloudWatch Logs Standard ingestão | US$ 0,90 / GB |
| CloudWatch Logs armazenamento | US$ 0,0408 / GB-mês |
| Transferência São Paulo para internet | US$ 0,15 / GB na faixa inicial paga |

Fontes regionais oficiais consultadas: [API Gateway Price List](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AmazonApiGateway/current/sa-east-1/index.json), [Lambda Price List](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AWSLambda/current/sa-east-1/index.json), [DynamoDB Price List](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AmazonDynamoDB/current/sa-east-1/index.json), [CloudWatch Price List](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AmazonCloudWatch/current/sa-east-1/index.json), [Data Transfer Price List](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AWSDataTransfer/current/sa-east-1/index.json). Publicações indicadas nesses arquivos: 10/12/2026 para os três primeiros, 17/12 para CloudWatch e 16/12 para transferência. As URLs `current` são mutáveis; revalidar antes da implantação.

Hipóteses financeiras, que deverão ser medidas: 256 MB, duração faturada média de 100 ms por invocação simples; uma sessão/aba por pessoa; itens de presença de até 512 B e escritas até 1 KiB; três GetItem fortes por operação de cliente para identidade/evento/bloqueio; um administrador; painel de presença a cada 15 s, entradas projetadas de 128 B; logs totais de 2 KiB/invocação e 1 KiB por OPTIONS; retenção de logs de 14 dias; 1 MB de armazenamento médio incremental, conservador para presença isolada; respostas básicas de 1 KiB. Logs armazenados foram calculados sem desconto de compressão. Cold starts e retries são margem, não medições reais.

OPTIONS usa integração MOCK e CORS Max-Age de 600 s na proposta. É chamada tarifável do REST, mas não invoca Lambda. Pré-flight real varia por navegador/path/header/cache; a estimativa não o zera. Se OPTIONS for encaminhado à Lambda, acrescentar suas invocações/duração/logs.

### 8.2 Fórmulas reproduzíveis: presença isolada

`N` = pessoas, `T` = segundos, `H = N × ceil(T/15)`, `Q = ceil(T/15)` consultas admin, `C = ceil(T/600)` janelas CORS. Join confirma presença imediatamente; H representa confirmações periódicas adicionais para orçamento, incluindo conservadoramente a fronteira final do evento.

Para A:

```text
I_A = H + 2N + Q                         # Lambda: heartbeats, join, leave, painel
HTTP_A = I_A
OPTIONS_A = N*C + 2N + C
WRU_A = H + 2N
RRU_A = 3*(H + 2N) + Q*(ceil(N/8) + 3) # Query forte: 512 B por lease
GBs_A = I_A * 0,25 * 0,1
```

Para B, orçamento inclui REST join/ticket, connect, hello, disconnect, heartbeats com ack e mesmo painel REST; uma escrita no join, no connect e no disconnect; hello recupera estado e é contabilizado nas leituras. Não se cobra minuto de Lambda durante o tempo em que socket fica aberto.

```text
I_B = H + 4N + Q
HTTP_B = N + Q
OPTIONS_B = N + C
WS_B = 2H + 2N                         # heartbeat/ack e hello/snapshot
Minutos_B = N*T/60
WRU_B = H + 3N
RRU_B = 3*(H + 4N) + Q*(ceil(N/8) + 3)
GBs_B = I_B * 0,25 * 0,1
```

Nos dois casos, não fazer broadcast de cada heartbeat. Um painel ativo já está incluído; mais painéis multiplicam Q e suas leituras. Leituras transacionais e escritas transacionais custam o dobro de suas equivalentes simples e serão usadas nos comandos críticos, não em todos os heartbeats. Atualizações com condição não devem ser confundidas com uma transação de múltiplos itens. Para custo REST, multiplicar **HTTP + OPTIONS** pela tarifa, inclusive na opção B para suas chamadas HTTP auxiliares.

### 8.3 Consumo para os seis cenários

| Pessoas / minutos | A invocações e HTTP | A OPTIONS | A GB-s | A WRU | A RRU | Q admin |
|---|---:|---:|---:|---:|---:|---:|
| 50 / 30 | 6.220 | 253 | 155,5 | 6.100 | 19.500 | 120 |
| 50 / 60 | 12.340 | 406 | 308,5 | 12.100 | 38.700 | 240 |
| 100 / 30 | 12.320 | 503 | 308,0 | 12.200 | 38.520 | 120 |
| 100 / 60 | 24.440 | 806 | 611,0 | 24.200 | 76.440 | 240 |
| 200 / 30 | 24.520 | 1.003 | 613,0 | 24.400 | 76.560 | 120 |
| 200 / 60 | 48.640 | 1.606 | 1.216,0 | 48.400 | 151.920 | 240 |

| Pessoas / minutos | B invocações | B HTTP + OPTIONS | B GB-s | B WRU | B RRU | B mensagens WS | B minutos conexão |
|---|---:|---:|---:|---:|---:|---:|---:|
| 50 / 30 | 6.320 | 170 + 53 | 158,0 | 6.150 | 19.800 | 12.100 | 1.500 |
| 50 / 60 | 12.440 | 290 + 56 | 311,0 | 12.150 | 39.000 | 24.100 | 3.000 |
| 100 / 30 | 12.520 | 220 + 103 | 313,0 | 12.300 | 39.120 | 24.200 | 3.000 |
| 100 / 60 | 24.640 | 340 + 106 | 616,0 | 24.300 | 77.040 | 48.200 | 6.000 |
| 200 / 30 | 24.920 | 320 + 203 | 623,0 | 24.600 | 77.760 | 48.400 | 6.000 |
| 200 / 60 | 49.040 | 440 + 206 | 1.226,0 | 48.600 | 153.120 | 96.400 | 12.000 |

Estimativa auxiliar de logs e saída básica, em GB decimais; transferência não inclui download do bundle/imagens do site, que permanece no CloudFront existente:

| Pessoas / minutos | A logs / saída GB | B logs / saída GB |
|---|---:|---:|
| 50 / 30 | 0,0130 / 0,0074 | 0,0130 / 0,0073 |
| 50 / 60 | 0,0257 / 0,0146 | 0,0255 / 0,0143 |
| 100 / 30 | 0,0257 / 0,0147 | 0,0257 / 0,0145 |
| 100 / 60 | 0,0509 / 0,0289 | 0,0506 / 0,0284 |
| 200 / 30 | 0,0512 / 0,0292 | 0,0512 / 0,0288 |
| 200 / 60 | 0,1013 / 0,0576 | 0,1006 / 0,0566 |

Logs: `(2I + OPTIONS)*1024/10^9`; saída A: `((I+OPTIONS)*1024 + Q*N*128)/10^9`. Para B usa-se o mesmo orçamento conservador de 1 KiB por invocação para envelopes/acks HTTP/WS. Armazenamento de log: `GB_ingestão * 14/30 * tarifa`; DynamoDB: `0,001 GB * tarifa` no orçamento de presença.

### 8.4 Custos mensais de presença e franquias

| Pessoas / minutos | A sem franquia | B sem franquia | A com franquias recorrentes disponíveis* | B com franquias recorrentes disponíveis* | A com recorrentes + API temporária* | B com recorrentes + API temporária* |
|---|---:|---:|---:|---:|---:|---:|
| 50 / 30 | US$ 0,0542 | US$ 0,0471 | US$ 0,0369 | US$ 0,0298 | US$ 0,0094 | US$ 0,0095 |
| 50 / 60 | US$ 0,1066 | US$ 0,0924 | US$ 0,0728 | US$ 0,0587 | US$ 0,0186 | US$ 0,0187 |
| 100 / 30 | US$ 0,1070 | US$ 0,0928 | US$ 0,0732 | US$ 0,0589 | US$ 0,0187 | US$ 0,0189 |
| 100 / 60 | US$ 0,2109 | US$ 0,1825 | US$ 0,1443 | US$ 0,1162 | US$ 0,0370 | US$ 0,0372 |
| 200 / 30 | US$ 0,2127 | US$ 0,1844 | US$ 0,1457 | US$ 0,1172 | US$ 0,0372 | US$ 0,0376 |
| 200 / 60 | US$ 0,4195 | US$ 0,3627 | US$ 0,2874 | US$ 0,2311 | US$ 0,0739 | US$ 0,0743 |

\* Cenários condicionais, não benefício confirmado da conta. DynamoDB On-Demand mantém cobrança de WRU/RRU mesmo nesses cenários. A franquia de 25 RCUs/WCUs é de capacidade **provisionada**, não desconto de 25 unidades em sob demanda.

- Lambda: página de preços informa 1 milhão de solicitações e 400 mil GB-s mensais; CloudWatch informa franquia de logs de 5 GB; transferência para internet tem benefício agregado de 100 GB mensais, sujeito ao serviço e saldo da conta. Ver [Lambda](https://aws.amazon.com/lambda/pricing/), [CloudWatch](https://aws.amazon.com/cloudwatch/pricing/) e [transferência](https://aws.amazon.com/ec2/pricing/on-demand/).
- DynamoDB: 25 RCUs/WCUs provisionados e 25 GB Standard no programa descrito oficialmente; saldo por região/payer account. Ver [DynamoDB Free Tier e cobrança](https://aws.amazon.com/dynamodb/pricing/).
- API Gateway: página informa oferta para novos clientes de 1 milhão de chamadas REST/HTTP e 1 milhão de mensagens/750 mil minutos WS por mês por até 12 meses; não é franquia permanente universal. Ver [preços e elegibilidade API Gateway](https://aws.amazon.com/api-gateway/pricing/).
- Contas novas desde 15/07/2025 também têm regras de plano gratuito por até 6 meses e créditos de até US$ 200, com condições e validade; não somar automaticamente créditos e ofertas antigas. Créditos podem cobrir o saldo elegível e levar o desembolso a zero temporariamente. Ver [AWS Free Tier](https://aws.amazon.com/free/).
- Não é possível confirmar gratuidade pelo repositório. Consultar Billing/Free Tier antes do evento e considerar o uso normal de loja, e-mail e analytics. Sem essa confirmação, usar a coluna sem franquia como orçamento.

### 8.5 Evento completo: chat e animação têm orçamento separado

Hipótese explícita: um evento aberto durante todo T; todos N visíveis; sync de 3 s na A; uma mensagem aceita na sala a cada 5 s, **no total da sala**, com até 500 caracteres; até cinco rodadas. Não presumir uma mensagem por usuário a cada 5 s. O rate limit deve suportar picos, mas volume real altera o custo.

```text
S = T/5                  # mensagens aceitas na sala
SYNC = N*T/3             # consultas públicas A
delta I_A = SYNC + S + 5
delta OPTIONS_A = N*ceil(T/600)
delta WRU_A = 6*S + 100   # 3 itens transacionais por mensagem + margem das rodadas
delta RRU_A = 5*SYNC + 5*S + 50
delta saída_A = SYNC*2048 bytes, além do envelope básico

delta mensagens_B = (S+5)*(N+1) + S
delta WRU_B = 8*S + 100   # inclui outbox transacional por mensagem
delta RRU_B = 5*S + 50 + S*ceil(N*512/4096)
```

Na A, até cinco leituras por sync orçam autenticação/bloqueio/metadados e Query de chat com cursor; se houver vários itens/páginas, recalcular pelos bytes lidos. Não baixar a lista inteira de participantes a cada sync. As seis WRUs por mensagem A representam contador, mensagem e recibo em transação, todos até 1 KiB; B acrescenta outbox. Cópias SELF de mensagens retidas, contadores de rate limit, auditoria e consultas extraordinárias entram na margem operacional, pois dependem da moderação e dos picos reais. Em B, fanout já inclui um administrador destinatário; consultas extras de autorização/conexões não devem acontecer por mensagem entregue a cada destinatário se um snapshot autorizado de destinatários puder ser calculado por job.

| Pessoas / minutos | A consultas sync extras | Mensagens da sala | A completo sem franquia | B completo sem franquia, aproximadamente |
|---|---:|---:|---:|---:|
| 50 / 30 | 30.000 | 360 | US$ 0,30 | US$ 0,09 |
| 50 / 60 | 60.000 | 720 | US$ 0,61 | US$ 0,18 |
| 100 / 30 | 60.000 | 360 | US$ 0,60 | US$ 0,17 |
| 100 / 60 | 120.000 | 720 | US$ 1,20 | US$ 0,33 |
| 200 / 30 | 120.000 | 360 | US$ 1,20 | US$ 0,33 |
| 200 / 60 | 240.000 | 720 | US$ 2,39 | US$ 0,63 |

B inclui acréscimo arredondado de US$ 0,01 por cenário como reserva para worker a até 1 s/256 MB por job, invocações/logs adicionais e operações da fila nesse volume. A outbox principal já está nas WRUs acima. É aproximação de planejamento; latência real do fanout, falhas/retries e SQS precisam de medição. Em 200/60, há cerca de 146.445 mensagens adicionais de chat/rodadas em B; o total fica próximo de 243 mil mensagens, além dos 12 mil minutos.

Em A 200/60, total estimado: 289.365 invocações, 7.234 GB-s, 720 KiB de registros de chat se cada item tiver 1 KiB, cerca de 0,60 GB de logs e até aproximadamente 0,80 GB de saída nesse modelo. Com recorrentes disponíveis, mas sem API temporária, cerca de US$ 1,55; com API temporária disponível, cerca de US$ 0,30 permanece principalmente em DDB sob demanda. Em B completo, mesmas franquias condicionais reduzem o valor a aproximadamente US$ 0,08 de DDB mais pequenos adicionais quando a API temporária também estiver disponível. Esses valores não provam custo zero.

Adotar margem operacional inicial de **US$ 5 para A** ou **US$ 2 para B**, por evento deste perfil, e rever após carga controlada. Não são teto nem orçamento para abuso ilimitado. Vinte mensagens por segundo durante a hora, múltiplos dispositivos ou scans de grandes bases alteram bastante o cenário. Custo de importação das bases depende do tamanho real delas e não foi inventado como zero.

### 8.6 Sob demanda versus provisionado e dias sem evento

Sob demanda é recomendado: cobra uso, absorve o pequeno pico esperado sem agendamento de capacidade e é o padrão atual. Não cria cobrança de capacidade ociosa; dados, logs e backups remanescentes continuam cobrados.

Provisionado não pode ser reduzido a zero para manter uma tabela normal disponível. A 1 RCU + 1 WCU por 730 h, custo sem franquia é **US$ 0,8541/mês**; a 25 de cada, **US$ 21,3525/mês**, antes do saldo gratuito. 25 de cada deixados o mês todo podem ser gratuitos se a oferta e o saldo compartilhado cobrirem tudo, mas não garantem o pico de 200 joins instantâneos ou a carga completa de sync.

Presença 200/60: média aproximada de 13,4 WRU/s e 42,2 RRU/s na A. Um exemplo provisionado de 25 WCU/60 RCU por 2 horas e 1/1 no restante de 730 h custa aproximadamente **US$ 0,924/mês**, sem franquia, e ainda requer tratar o pico inicial. Evento completo A: carga média de leitura supera 375 RRU/s no modelo, antes dos picos; 25 RCU grátis são insuficientes. Não contar capacidade de rajada ou auto scaling como garantia imediata. Ver [estratégias de throughput](https://aws.amazon.com/blogs/database/choose-the-right-throughput-strategy-for-amazon-dynamodb-applications/) e [cotas de capacidade](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/ServiceQuotas.html).

Sem evento: API/Lambda não têm custo fixo de instância quando não chamadas; WebSocket sem conexões não gera minutos. Não ativar cache dedicado do API Gateway, provisioned concurrency, VPC/NAT, EC2/ECS/EKS ou Redis. Fila vazia não deve gerar loop de retries. Não há necessidade de job periódico de varredura. TTL apaga leases/mensagens após retenção, e metadados/resultados persistem. 1 MB persistente custa cerca de US$ 0,000375/mês de DDB; 1 MB em PITR acrescentaria aproximadamente US$ 0,0003. Logs, alarmes pagos/custom metrics, snapshots ou WAF opcional podem criar cobrança adicional; escolher retenção e ativação explicitamente. A hospedagem/domínio existentes continuam com seus custos atuais, fora do incremento calculado.

## 9. Matriz de decisão ponderada

Notas de 1 (pior) a 5 (melhor). A matriz mantém os pesos solicitados e a comparação com chat a até 3 s como premissa de A. Ela evidencia o menor esforço de A; a decisão de produto desta revisão é B, pela preferência explícita por comunicação WebSocket isolada do restante da loja. Não alterar notas para apresentar B como se exigisse menos mudanças. Menor custo de execução não equivale a menor esforço de construção.

| Critério | Peso | A | A ponderada | B | B ponderada | Justificativa baseada no projeto |
|---|---:|---:|---:|---:|---:|---|
| Menor impacto no frontend | 25% | 5 | 1,25 | 3 | 0,75 | HttpClient/timer já existem em public-order; B acrescenta lifecycle de socket/ticket/replay |
| Simplicidade de implementação | 20% | 4 | 0,80 | 2 | 0,40 | A precisa de cursores e sincronização por tempo; B também precisa disso, além de fanout, fila e outbox |
| Reutilização da arquitetura | 15% | 5 | 0,75 | 3 | 0,45 | A usa gateway REST e deploy atuais; B conserva REST mas provisiona protocolo e delivery novos |
| Confiabilidade | 15% | 4 | 0,60 | 4 | 0,60 | A recupera no próximo polling; B requer ack/replay para equivalência. Ambos precisam de lease e transações |
| Custo operacional | 10% | 4 | 0,40 | 5 | 0,50 | B tem menor consumo no perfil modelado; A permanece abaixo de poucos dólares por evento |
| Precisão da presença | 10% | 4 | 0,40 | 5 | 0,50 | Mesmo timeout lógico, mas B pode detectar socket fechado antes; nenhum garante presença física |
| Manutenibilidade | 5% | 5 | 0,25 | 3 | 0,15 | A mantém ferramentas atuais; B introduz tratamento adicional de órfãos, fila e falhas parciais |
| **Resultado** | **100%** | | **4,45/5** | | **3,35/5** | Soma de nota × peso |

Para presença isolada, a vantagem de simplicidade/reuso de A continua válida. A escolha B atende à prioridade estabelecida para o evento completo: WebSocket próprio para chat/presença/notificações, com administração no REST atual. Essa prioridade de produto é documentada separadamente da pontuação de esforço; B não dispensa as medidas de isolamento e recuperação descritas neste plano.

## 10. Recomendação fundamentada e experiência das páginas

### 10.1 Decisão

Implementar B em etapas, com gateway WebSocket exclusivo do sorteio e contratos REST no gateway já existente. Usar duas Lambdas em diretórios/estados Terraform próprios, uma tabela criada pelo módulo central de DynamoDB, fila/DLQ e outbox para entrega confiável. Não alterar o protocolo ou substituir o gateway REST da loja. Instalar zero bibliotecas de runtime novas no Angular. Presença nominal de aplicação em 15 s/expiração em 45 s; painel pode consultar/receber resumo em 15 s, e mensagens/rodadas são notificadas via WS. REST sync é usado na entrada, reconexão, identificação de lacunas e recuperação; não como polling contínuo de 3 s. A seção 16 detalha ownership Terraform e dependências de publicação.

### 10.2 Página pública Sorteio

- Layout exclusivo, responsivo, com marca do evento, prêmio, horário/regras, nome atual editável e botões “Gerar nome”/“Entrar”. Se configurado, sugerir uma ou duas letras, sem impedir o uso desse nome. Gerar apelidos a partir de lista local simples, sem expor nomes da base de clientes.
- Entrada sem conta. Mostrar “Conectando”, “Conectado — confirmado às HH:mm:ss”, “Reconectando”, “Sem confirmação recente” ou “Acesso bloqueado”. O indicador verde depende de resposta confirmada do servidor, não só de `navigator.onLine`.
- Total online acompanhado da indicação de atualização aproximada. Distinguir “você está conectado” de “você está inscrito para concorrer”. O visitante do link não entra automaticamente na lista de participantes elegíveis.
- Card central grande com estado explícito “Aguardando início”, “Sorteando”, “Ganhador”, “Próxima rodada” e “Evento encerrado”. Durante sorteio, vários nomes alternam em cadência crescente/decrescente e ícone circular/seta gira. Ao revelar, fixar nome, posição/prêmio e fogos/confete em canvas/CSS, com texto acessível.
- Lista de ganhadores das rodadas anteriores; mostrar apenas nome de exibição autorizado. Nunca publicar telefone, CPF, e-mail, IP, token ou dados da origem do cadastro.
- Chat com lista limitada, carregamento incremental, horário, nome e indicação de envio/falha. Escapar conteúdo por interpolação Angular; não aceitar HTML arbitrário. Acesso de espectador não dá poder para iniciar ou escolher resultado.
- Animação sem música por padrão. Limitar partículas, executar animação fora do Angular quando apropriado e respeitar `prefers-reduced-motion`; modo reduzido mantém texto/resultado e dispensa flashes.

### 10.3 Página Sorteio gerenciar

- Cards com título, estado, data, prêmio, número de participantes, online, ganhadores/rodadas e URL pública. Ações editar, abrir página pública, copiar link e compartilhar.
- Criar/editar evento: título, descrição, prêmio, janela do evento, total de ganhadores, regra de elegibilidade, apelido inicial opcional, duração da animação e configurações de chat. `publicId` não sequencial, emitido pelo servidor, diferente do ID administrativo se conveniente.
- Compartilhar via `navigator.share` quando disponível e fallback de copiar link/abrir WhatsApp com texto e URL codificados. O sistema não envia mensagem automaticamente. Não incluir credencial de visitante ou token admin no link.
- Buscar e selecionar usuários do site usando `CreditColoreService.getUsers()` e clientes manuais usando `ManualOrdersService.request()` com paginação, debounce e acionamento explícito. Não carregar automaticamente todas as páginas das bases nem fazer essa busca em sync público.
- Inclusão manual de pessoa somente no evento, sem criar conta na loja nem alterar cliente manual. Guardar `sourceType`, `sourceId` quando houver, ID próprio de participante e nome de exibição aprovado. Importações são snapshots: mudança posterior no cadastro original não altera silenciosamente o sorteio.
- Identificar possíveis duplicidades entre bases e permitir associação explícita a uma pessoa canônica. Nomes iguais não são prova de duplicidade, e registros manual/site não devem ser fundidos automaticamente.
- Configurar ganhador pré-definido por posição/rodada, sem repetir participante. Antes do início, mostrar alerta administrativo e registrar autor, hora e revisão. A animação mantém a mesma duração e efeitos; o resultado selecionado fica somente no backend até a revelação. Não anunciar aleatoriedade auditável quando o evento estiver em modo pré-definido.
- O pedido de “marcar campeão” é coberto por pré-definição antes da rodada. Se for necessário corrigir resultado já publicado, criar ato administrativo de anulação/correção com motivo e novo registro; não sobrescrever o histórico como se fosse o sorteio original.
- Comandos abrir, iniciar rodada, continuar próxima rodada, pausar e encerrar. Iniciar desabilitado se faltarem participantes ou houver ganhador pré-definido inválido; botão não substitui verificação no backend.
- Painel de presença: total único, visitantes, número de abas/conexões, primeiro ingresso, última confirmação, visibilidade, duração estimada e código administrativo do visitante. Filtro por online/sem confirmação/encerrado/bloqueado.
- Moderação: ocultar mensagens desse visitante para o público, restabelecer exibição, bloquear credencial, bloquear IP e desbloquear. Mensagens retidas continuam visíveis aos administradores e ao próprio remetente, sem aviso específico de moderação silenciosa.

### 10.4 Máquina de estados, sorteio e vários vencedores

```mermaid
stateDiagram-v2
  [*] --> DRAFT
  DRAFT --> OPEN: abrir evento
  OPEN --> SCHEDULED: iniciar rodada
  SCHEDULED --> DRAWING: startAt
  DRAWING --> WINNER: revealAt e finalizacao
  WINNER --> SCHEDULED: proxima rodada
  WINNER --> COMPLETED: quantidade atingida
  OPEN --> PAUSED: pausar
  WINNER --> PAUSED: pausar
  PAUSED --> OPEN: retomar
  DRAFT --> CANCELLED: cancelar
  OPEN --> CANCELLED: encerrar antecipadamente
  SCHEDULED --> CANCELLED: cancelar antes do inicio
  DRAWING --> CANCELLED: cancelamento excepcional auditado
  COMPLETED --> [*]
  CANCELLED --> [*]
```

Pausa normal ocorre entre rodadas. Cancelamento excepcional durante DRAWING exige comando específico, motivo e revisão; nunca trocar o vencedor no meio da animação. Estado de conexão é independente desse diagrama: reconexão não reinicia rodada.

Algoritmo de domínio:

1. Congelar o conjunto elegível e sua revisão antes da rodada. Padrão proposto: todos os inscritos elegíveis, mesmo offline, porque inscritos são distintos de espectadores. Regra “somente presentes” é opção explícita e usa snapshot da presença no início, sem mudar durante animação.
2. Validar quantidade de posições contra participantes únicos elegíveis. Se todos os vencedores forem sorteados em sequência automática, manter o mesmo snapshot de elegíveis inicial, retirando os vencedores; alterações só entre ciclos administrados.
3. Resolver a escolha no servidor: usar participante configurado para a posição, ou seleção uniforme com gerador seguro padrão do Go (`crypto/rand.Int`) sobre a lista restante. Nenhuma escolha por Math.random no cliente.
4. Reservar vencedor e rodada em TransactWriteItems com `expectedVersion`, condição de estado elegível e `requestId` idempotente; dois admins não podem iniciar rodadas concorrentes nem reservar a mesma pessoa.
5. Gravar `startAt = now + 6 s`, duração inicial proposta de 12 s e `revealAt = startAt + duration`. Enviar apenas estado público, timestamps e revisão da lista de nomes. O cliente obtém nomes da revisão separadamente uma vez, sem resultado privado.
6. Nomes se alternam localmente; a sequência visual não determina a escolha nem deve permitir inferir o resultado reservado.
7. Em A, ao alcançar revealAt, qualquer sync autorizado ou consulta admin executa finalização idempotente condicional. Outros requests reutilizam o mesmo resultado; se ninguém estiver conectado, o estado pode permanecer fisicamente pendente e ser materializado no próximo acesso, com horário efetivo lógico revealAt. Não executar Lambda esperando o relógio.
8. Uma resposta antes de revealAt nunca contém winnerId, configuração de pré-definição ou campo oculto no DOM. Ao chegar revealAt sem resposta, mostrar “Confirmando resultado”; não adivinhar nem anunciar o último nome animado como vencedor.
9. Após finalização, publicar resultado, remover vencedor da elegibilidade e persistir ordem. Se automático estiver habilitado, a finalização agenda a próxima rodada com novo startAt futuro, salvo pausa/encerramento; nunca recursão ilimitada numa invocação.
10. Em B, worker/fila publica a mesma transição ao atingir o prazo, protegido pela mesma transação e validação de relógio. Push perdido é recuperado por sync.

Uma aba que voltou do segundo plano ou sofreu F5 entra na fase calculada por serverNow/startAt/revealAt. Não reproduz todas as rodadas passadas nem roda confetes novamente para cada polling; deduplicar efeitos por `roundId` e estado já anunciado. Diferença entre relógios é estimada pelo RTT do request; timestamps do cliente nunca autorizam revelar antes.

## 11. Bibliotecas e compatibilidade

**Angular: nenhuma instalação necessária** para A ou B. Reutilizar Angular 14.2, RxJS 7.5, Material/CDK, HttpClient, formas reativas e componentes locais. Usar `Subject<void>` + `takeUntil`/`OnDestroy`; `takeUntilDestroyed`, `DestroyRef`, signals e APIs de versões mais novas não estão disponíveis nesse Angular. HttpContext/HttpContextToken já permitem marcar requests de background no interceptor. WebSocket, Page Visibility API, Web Share/Clipboard e canvas são APIs do navegador com fallbacks.

Conferir compatibilidade na [matriz oficial Angular](https://angular.dev/reference/versions). A versão 14 é histórica e fora do suporte atual; não incluir atualização geral do framework neste projeto de sorteio. Implementação deve compilar com o TypeScript atual e ter escopo isolado. Não copiar snippets dependentes de Angular moderno.

Go: novo módulo terá as dependências que os handlers já usam conceitualmente: `aws-lambda-go`, cliente DynamoDB e jwt/v5; versões a serem fixadas na implementação. Há SDK Go v1 nos módulos existentes; a AWS anunciou seu fim de suporte em 31/07/2025. Recomenda-se **SDK Go v2 apenas no módulo novo**, mantendo o padrão de handlers e sem migrar o restante. Ver [comunicado oficial do SDK Go](https://aws.amazon.com/blogs/developer/announcing-end-of-support-for-aws-sdk-for-go-v1-on-july-31-2025/). Conferir versão mínima de Go exigida pelo SDK escolhido e adaptar o build somente se necessário. Essa decisão não exige biblioteca Angular e seu pequeno custo de adaptação está na estimativa. `crypto/rand`, `time`, `net/netip` e `encoding/json` são padrão. Para B, incluir clientes de API Gateway Management e SQS no novo módulo. Não instalar nada nesta análise.

Ferramenta de carga poderá ser k6 executada externamente, sem alterar dependências da aplicação. Confete/fogos inicialmente em componente local canvas/CSS; biblioteca de animação só se a implementação demonstrar necessidade e compatibilidade com bundle/licença, não como dependência obrigatória do plano.

## 12. Modelagem de dados e consistência

### 12.1 Identidades distintas

| Identificador | Escopo/finalidade |
|---|---|
| eventId / publicId | Evento administrativo e endereço público compartilhável; publicId não concede administração |
| participantId | Pessoa elegível cadastrada pelo admin; não equivale ao espectador conectado |
| userId | ID do JWT validado do site, quando houver login; derivado no servidor |
| visitorId | Identidade emitida pelo backend para o evento; visitante anônimo tem ID estável enquanto retiver credencial |
| deviceId | Identificador aleatório do navegador para diagnóstico, sem fingerprint; não prova pessoa nem autentica |
| sessionId | Lease de uma aba/montagem; emitida/vinculada no servidor |
| connectionId | Transporte WS em B; muda na reconexão e não substitui visitorId |
| pageId | Constante como `raffle-public`, validada contra a rota/evento |

Para usuário logado, contar por userId verificado através dos dispositivos/abas; para anônimo, contar por visitorId. Não somar sessão e visitante como pessoas diferentes. Múltiplos navegadores anônimos, limpeza do armazenamento, modo privado e VPN impedem garantir “uma pessoa física = um ID”; nem IP nem apelido resolvem isso. Sem login ou convite individual confiável, garantir apenas unicidade de credencial, não identidade civil.

Para não permitir que alguém ganhe usando o nome de participante existente, não associar visitante a participantId por nome. Se presença for exigida para concorrer, usar login do site ou convite individual de participante/resgate controlado pelo admin. Convite é distinto do link público geral, expira/revoga e admite o risco de repasse. Não exigir isso apenas para assistir ou conversar.

### 12.2 Tabela única nova

Propor `mundocolore-sorteios`, DynamoDB Standard, `pk` string + `sk` string, sob demanda, criptografia padrão AWS, TTL no atributo numérico `expiresAt`. Sem GSI inicialmente. Não anexar GSIs a tabelas de clientes/pedidos para presença.

| Entidade | PK | SK | Principais atributos |
|---|---|---|---|
| Metadados públicos/admin | `EVENT#e` | `META` | title, publicId, state, version, opensAt, closesAt, winnerCount, currentRound, createdBy |
| Resumo de presença público | `EVENT#e` | `PRESENCE#SUMMARY` | onlineCount, asOf, validUntil e lease curta de materialização; sem nomes/dados privados |
| Configuração privada | `EVENT#e` | `PRIVATE#CONFIG` | predefinedWinners por posição, políticas, revisões, modifiedBy |
| Lookup público | `PUBLIC#publicId` | `EVENT` | eventId, enabled; consulta por GetItem |
| Catálogo admin | `CATALOG#RAFFLES` | `CREATED#timestamp#e` | resumo/card, eventId, estado; pequena cópia atualizada transacionalmente |
| Participante | `EVENT#e#PARTICIPANTS` | `P#participantId` | displayName, sourceType, sourceId, canonicalPersonId, eligible, wonRound, revision |
| Unicidade de importação | `EVENT#e#DEDUP` | `SOURCE#type#sourceId` ou `PERSON#canonicalId` | participantId; Put condicional |
| Visitante | `EVENT#e#VISITORS` | `V#visitorId` | displayName, verifiedUserId opcional, credentialHash, credentialVersion, muted, accessBlocked, connectedAt, expiresAt |
| Retomada por credencial | `CREDENTIAL#digest` | `EVENT#e` | visitorId, validade; lookup sem confiar em ID enviado |
| Lease de presença | `EVENT#e#PRESENCE` | `V#visitorId#S#sessionId` | identityKey, deviceId, pageId, connectedAt, lastSeen, lastSeq, disconnectedAt, visibilityState, accumulatedSeconds, generation, expiresAt |
| Rodada privada | `EVENT#e#ROUNDS` | `R#000001#PRIVATE` | reservedWinner, eligibleRevision, mode, requestId, startAt, revealAt, finalized |
| Resultado publicado | `EVENT#e#ROUNDS` | `R#000001#PUBLIC` | winnerDisplayName/participantId público, posição, status, publishedAt, version |
| Bloqueio IP | `EVENT#e#BANS` | `IP#normalizedIpDigest` | reason, createdBy, expiresAt; IP bruto só se necessário e protegido |
| Chat público | `EVENT#e#CHAT#PUBLIC` | `M#channelSequence` com padding | messageId, visitorId interno, displayName, text, createdAt, expiresAt |
| Chat retido admin | `EVENT#e#CHAT#MODERATED` | `M#channelSequence` | mesmos campos, motivo privado |
| Cópia retida do remetente | `EVENT#e#CHAT#SELF#visitorId` | `M#channelSequence` | versão que o próprio remetente pode recuperar |
| Contadores chat | `EVENT#e#CHAT` | `CHANNEL#public` ou `CHANNEL#moderated` | nextSequence; avanço transacional para não saltar mensagem ainda não persistida |
| Idempotência | `EVENT#e#REQUESTS` | `ACTOR#actorId#REQ#requestId` | fingerprint, resposta, status, expiresAt |
| Auditoria administrativa | `EVENT#e#AUDIT` | `AT#timestamp#requestId` | actor, action, before/after mínimos, reason; sem token |
| WS, somente B | `CONNECTION#connectionId` | `META` | eventId, visitorId, sessionId, authExpiresAt, generation, expiresAt |
| Ticket, somente B | `TICKET#digest` | `META` | eventId, visitorId, sessionId, consumedAt, expiresAt |
| Outbox, somente B | `EVENT#e#OUTBOX` | `MSG#messageId` | tipo, payload público/privado separado, notBefore, entrega, expiresAt |

Prefixos são desenho novo, não estruturas já existentes. Leases de B também guardam connectionId; buscar conexões do evento com Query de presença e GetItem por connectionId ao receber mensagens, sem GSI inverso obrigatório. Remoção de conexão antiga exige comparar generation e ID para não apagar a conexão substituta.

### 12.3 Consultas, atualização e contagem

- Metadados por GetItem/lookup público; catálogo admin por Query com limite e cursor. Ler partição privada somente em operações autorizadas; respostas públicas usam DTO com whitelist.
- Participantes por Query na partição de participantes; paginação até 1 MB por resposta do DynamoDB, limites menores no endpoint. Revisão de lista permite cachear nomes no cliente até mudar.
- Heartbeat atualiza **a mesma lease**, com lastSeq crescente e geração correspondente, sem criar um item por confirmação. `connectedAt` usa if_not_exists; `disconnectedAt` só é limpo por reabertura explícita de sessão válida.
- Obter presenças com Query na partição do evento e ler todas as páginas necessárias, filtrar expiração lógica no backend e agregar identityKey distinto. Com 200 pessoas é desnecessário contador global atualizado a cada ping; ele geraria contenção e erros de contagem.
- Publicar o total agregado em PRESENCE#SUMMARY com validade de 15 s e asOf. O painel reaproveita sua Query para atualizar esse resumo; sem painel aberto, o primeiro sync após expiração adquire lease condicional curta e faz a mesma agregação, com recuperação se a Lambda falhar. Os demais syncs recebem o último total/asOf e não fazem Query de todas as presenças. Assim, o custo da lista não é multiplicado por 200 espectadores a cada 3 s. Pequenas escritas de materialização/lock entram na margem; o orçamento de Q já inclui uma agregação por intervalo.
- Não usar `Select=COUNT` como contagem de pessoas: contaria leases e cobraria leitura dos itens do mesmo modo. FilterExpression não reduz custo dos bytes lidos; filtrar não substitui PK adequada.
- Visibilidade do usuário: “visível” se ao menos uma lease ativa informar visible; “segundo plano” se todas as ativas estiverem hidden; “sem confirmação” se nenhuma lease recente. Guardar estado informado pelo navegador como aproximação.
- Tempo: `connectedAt` preserva primeiro ingresso da lease; calcular duração confirmada acumulando `min(delta desde último heartbeat, 45 s)`, excluindo grandes lacunas. Se lastSeen estiver vencido há 45 s, não renovar a mesma lease: exigir rejoin e criar novo segmento/sessão, encerrando logicamente o anterior, para não preencher uma lacuna offline como permanência. Duração única de pessoa usa união dos intervalos desses segmentos, não soma de abas. Mostrar tempo confirmado estimado e tempo desde entrada separadamente.
- Chat usa sequência por canal, incrementada com leitura/version + transação de contador, mensagem e recibo idempotente. Concorrência refaz com novo contador após conflito. Cursor público não contém contador da moderação; manter canais separados para não denunciar retenções por lacunas globais.
- Sync pode devolver três cursores independentes: público, próprias mensagens e admin, conforme autorização. Não avançar cursor além da última mensagem retornada; buscar páginas adicionais quando hasMore. Duplicatas são eliminadas por messageId. Conteúdo de outro visitante nunca entra no canal SELF.
- Filtros de lista de eventos/participantes operam na partição limitada do evento/catálogo; nenhum Scan novo para presença. GSI só será justificado se consultas futuras ultrapassarem esse desenho.

### 12.4 TTL, retenção e histórico

`onlineUntil = lastSeen + 45 s` é lógico e não é o TTL. `expiresAt` em Unix segundos limpa leases após 7 dias, credenciais anônimas no fim do evento + 7 dias e chat após 7 dias por padrão proposto. Bloqueios têm validade explícita, ao menos até fim do evento; não expirar um bloqueio antes da credencial que ele deve bloquear. Tokens de retomada expiram/revogam no servidor mesmo que o item ainda exista.

Metadados, ganhadores e auditoria administrativa não expiram automaticamente nesta proposta; retenção configurável do evento pode removê-los em fluxo administrativo posterior. Não registrar cada heartbeat no histórico/log de negócio. Para relatório durável de permanência, consolidar resumo por identidade ao encerrar evento antes da limpeza das leases; sem essa etapa, histórico detalhado de abas desaparece após TTL. A primeira versão precisa da visão atual e resumo, não replay de todos os pings.

TTL não é pontual: a AWS informa limpeza normalmente dentro de alguns dias. Queries e autorização devem ignorar itens logicamente expirados. Ver [TTL DynamoDB](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/TTL.html). Se Streams forem usados em B, filtrar eventos de outbox para não transformar exclusões TTL em fanout.

## 13. Contratos de endpoints e mensagens

Rotas propostas novas sob `/raffles` e `/admin/raffles`, relativas a `environment.apiUrl`. Nomes de UI são Sorteio/Sorteio gerenciar, independentemente do idioma interno da API. Gateway com `authorization = NONE` não dispensa validação própria nos handlers.

Na B escolhida, mensagens e heartbeat seguem pelas actions WS; REST é obrigatório para metadados, join/tickets, administração e recuperação de snapshot/histórico. As rotas HTTP de envio/presença da comparação A são alternativas de contrato e não exigem polling HTTP paralelo em B. Se mantidas como fallback explícito, devem compartilhar identidade, sequência e idempotência com WS, sem duplicar presença ou mensagem.

### 13.1 Público e visitante autenticado pela credencial anônima

| Método e caminho | Autorização | Função |
|---|---|---|
| `GET /raffles/:publicId` | Público, limitado | DTO mínimo do evento e condições de entrada |
| `POST /raffles/:publicId/join` | Público, limitado; Bearer site opcional | Criar/retomar visitante e nova lease; não aceitar userId confiável do body |
| `PATCH /raffles/:publicId/me` | Bearer visitante | Alterar somente o próprio displayName |
| `POST /raffles/:publicId/presence` | Bearer visitante | Renovar lease vinculada e retornar confirmação |
| `POST /raffles/:publicId/leave` | Bearer visitante | Encerrar somente sessionId/generation atuais, idempotente |
| `GET /raffles/:publicId/sync` | Bearer visitante; admin pode usar JWT | Estado, resumo online, cursores chat e resultados liberados |
| `GET /raffles/:publicId/participants` | Bearer visitante | Nomes públicos de participantes da revisão da rodada, paginação; sem origem/PII |
| `POST /raffles/:publicId/messages` | Bearer visitante | Mensagem própria, idempotente, distribuição determinada pelo backend |
| `POST /raffles/:publicId/tickets` | Bearer visitante ou JWT admin | Somente B: ticket de connect/reconnect |

Exemplo de join:

```json
{
  "displayName": "AB",
  "resumeCredential": "<opcional; segredo do proprio visitante>",
  "clientRequestId": "<uuid>",
  "deviceId": "<aleatorio local>",
  "pageId": "raffle-public"
}
```

Resposta de join não cacheável:

```json
{
  "visitorId": "v_opaque",
  "sessionId": "s_opaque",
  "generation": 1,
  "visitorToken": "<credencial opaca; nunca compartilhar>",
  "resumeCredential": "<credencial opaca de retomada>",
  "displayName": "AB",
  "serverNow": "2026-12-27T18:00:00Z",
  "heartbeatSeconds": 15,
  "onlineUntil": "2026-12-27T18:00:45Z",
  "expiresAt": 1798398000
}
```

Datas são ilustrativas; `expiresAt` é limite de autorização/limpeza definido pelo servidor no contexto real. Não confundir publicId com visitorToken. A escolha de tokens opacos permite revogação e requer digest armazenado; não guardar token bruto na tabela.

Heartbeat request:

```json
{
  "sessionId": "s_opaque",
  "generation": 1,
  "seq": 7,
  "pageId": "raffle-public",
  "visibilityState": "visible"
}
```

O servidor deriva eventId/visitorId/userId da rota validada e credencial; ignora/rejeita userId/lastSeen/connectedAt enviados pelo cliente. Resposta inclui serverNow, lastSeen e onlineUntil. Receber seq antigo é idempotente e não encerra outra lease.

Mensagem: `{ "messageId": "<uuid>", "sessionId": "...", "text": "Boa sorte!" }`; resposta uniforme `{ "messageId": "...", "accepted": true, "createdAt": "..." }` tanto para distribuição pública quanto retida. Erro de validação/rate limit continua real; não mentir sobre falha de rede.

Sync recebe `stateVersion`, `publicCursor`, `selfCursor` e `adminCursor` quando autorizado; limite 50 mensagens/página, corpo máximo proposto 64 KiB. Retorna serverNow, event state, roundId/startAt/revealAt, resultado somente liberado, participantsVersion, onlineCount com asOf, mensagens autorizadas, próximos cursores e hasMore. Não enviar configuração privada mesmo em campos omitidos visualmente.

### 13.2 Administração

Todos exigem JWT válido e administrador ativo na tabela role, além de eventId existente.

| Método e caminho | Corpo/resultado essencial |
|---|---|
| `GET /admin/raffles` | Cards paginados, próximos cursores; não carrega presença de todos os eventos |
| `POST /admin/raffles` | Título, configurações, winnerCount, requestId; retorna eventId/publicId/url |
| `GET /admin/raffles/:eventId` | Detalhe administrativo/configuração com trilha de revisão |
| `PATCH /admin/raffles/:eventId` | expectedVersion, campos permitidos, requestId; só em estado editável |
| `POST /admin/raffles/:eventId/participants` | sourceType, sourceId ou displayName manual; valida origem no backend |
| `DELETE /admin/raffles/:eventId/participants/:participantId` | expectedVersion; impedir remoção de reservado/ganhador sem ação de correção |
| `PUT /admin/raffles/:eventId/predefined-winners` | Lista de posição/participantId, expectedVersion; somente antes da rodada correspondente |
| `POST /admin/raffles/:eventId/actions` | action: open/pause/resume/close/cancel; motivo em ações excepcionais |
| `POST /admin/raffles/:eventId/rounds` | requestId, expectedVersion, modo manual/continuação automática |
| `GET /admin/raffles/:eventId/presence` | Pessoas deduplicadas + sessões, presença, horários e totais/asOf |
| `GET /admin/raffles/:eventId/chat` | Feed público e retido, paginação privada |
| `POST /admin/raffles/:eventId/moderation` | visitorId, action: mute/unmute/block-token/block-ip/unblock; motivo/validade |
| `GET /admin/raffles/:eventId/audit` | Histórico paginado de operações administrativas |

Para excluir evento publicado, preferir arquivamento/status em actions; exclusão de auditoria e dados fica em política de retenção separada. Não inventar remoção em cascata de usuários/clientes.

HTTP comum: 400 validação, 401 credencial ausente/expirada, 403 autorização/bloqueio, 404 evento inexistente/não publicado, 409 versão/estado/idempotência divergente, 410 evento encerrado quando aplicável, 429 rate limit com Retry-After e 503 indisponibilidade. Um mesmo requestId com outro payload retorna conflito, não reutiliza silenciosamente resposta anterior. Respostas privadas e de presença têm `Cache-Control: no-store`.

### 13.3 Mensagens B

Envelope recebido: `{ "action": "presence|chat.send|hello|sync", "requestId": "...", "payload": {} }`. Servidor usa connectionId do requestContext, nunca aceita connectionId/visitorId livre para representar outra pessoa. Mensagens enviadas: `presence.ack`, `chat.message`, `round.scheduled`, `round.result`, `event.closed`, `sync.snapshot` e `error`, com messageId/roundId/version/cursor e serverNow. `$default` rejeita action desconhecida, tamanho excessivo e schema inválido. Ack é aceitação, não prova de recebimento por todos os destinatários.

## 14. Arquivos existentes que precisarão ser alterados

Todos os caminhos abaixo foram identificados no projeto. Alterações são futuras, restritas ao módulo e aos pontos de integração; nenhuma feita nesta etapa.

| Caminho real | Responsabilidade e alteração proposta |
|---|---|
| `site/src/app/app-routing.module.ts` | Registrar rota pública lazy `sorteio` antes do wildcard; evitar incluir identificadores de visitante/segredos em analytics |
| `site/src/app/app.component.ts` | Ocultar navbar e margem global na rota marcada como layout público do sorteio; preservar demais páginas |
| `site/src/app/features/account/account-routing.module.ts` | Adicionar rotas admin listagem/detalhe com AdminGuard, preferencialmente lazy load do módulo de sorteios admin |
| `site/src/app/shared/components/user-sidebar/user-sidebar.component.ts` | Item “Sorteio gerenciar” somente no conjunto admin |
| `site/src/app/core/interceptors/spinner.interceptor.ts` | Respeitar HttpContext de background para heartbeat/sync; manter comportamento existente nas outras requisições |
| `site/src/app/core/services/auth.service.ts` | Expor sinal Observable de logout/alteração de autenticação para serviços de sorteio; interromper sessões vinculadas ao sair, sem refatorar login geral |
| `site/src/environments/environment.ts` | Configurações de intervalos/feature flag e websocketUrl do serviço novo; base REST continua apiUrl |
| `site/src/environments/environment.prod.ts` | Mesmos campos para produção; nenhum segredo no bundle |
| `back/deploy_lambdas.py` | Reutilizar descoberta/build atuais para sorteios e sorteios_fanout, ordenar dependências, propagar outputs necessários e publicar estágio REST quando sorteios mudar; build bootstrap/ZIP separado por diretório |
| `back/test_deploy_lambdas.py` | Cobrir descoberta, empacotamento e publicação de rotas do módulo novo sem chamar AWS |
| `back/DEPLOY_LAMBDAS.md` | Documentar novo módulo, ordem, variáveis, versões e rollback após implementação |
| `site/version_local` | Incrementar somente ao preparar release futura; version_update é atualizado pelo deploy, não neste plano |
| `back/dynamoDB/version_local` | Incrementar na release futura que adicionar a tabela; version_update permanece controle do deploy |
| `back/dynamoDB/outputs.tf` | Acrescentar somente outputs da tabela/Stream de sorteios, mantendo os outputs atuais |

Arquivos existentes apenas reutilizados/consultados, sem mudança necessária prevista: `site/src/app/core/services/credit-colore.service.ts`, `manual-orders.service.ts`, `core/guards/admin.guard.ts`, `core/guards/auth.guard.ts`, `core/core.module.ts`, `back/lambdas_gateway_externo/infra/main.tf` e `infra/terraform/main.tf`. Se a implementação escolher DTO mais enxuto para busca de usuários, uma alteração localizada em `back/credit_colore/internal/creditcolore/handlers.go`/routes e seu serviço pode ser justificada; não é requisito para a primeira entrega.

A análise encontrou alterações locais já em `account-routing.module.ts`, `account.module.ts`, sidebar e módulos de pedidos. Conciliar sobre o conteúdo atual e não substituir arquivos inteiros com versões antigas. Não alterar `account.module.ts` se o admin de sorteios for módulo lazy independente; esse desenho evita declarations desnecessárias no módulo já grande.

## 15. Novos arquivos previstos e suas responsabilidades

Os caminhos são propostas concretas, ainda inexistentes na análise. Arquivos listados nesta seção **não estão autorizados a serem criados nesta etapa**.

| Caminho proposto | Responsabilidade |
|---|---|
| `site/src/app/features/raffle/raffle.module.ts` | NgModule lazy público |
| `site/src/app/features/raffle/raffle-routing.module.ts` | Rota `:publicId` e metadados de layout |
| `site/src/app/features/raffle/raffle-page/raffle-page.component.ts` | Entrada, estados públicos, ciclo de vida e coordenação |
| `site/src/app/features/raffle/raffle-page/raffle-page.component.html` | Template público, chat, conexão, ganhadores e acessibilidade |
| `site/src/app/features/raffle/raffle-page/raffle-page.component.scss` | Layout responsivo e estados visuais |
| `site/src/app/features/raffle/raffle-animation/raffle-animation.component.ts` | Nomes animados e fogos/canvas locais, limpeza em OnDestroy |
| `site/src/app/features/raffle/raffle-animation/raffle-animation.component.html` | Palco visual e alternativa textual |
| `site/src/app/features/raffle/raffle-animation/raffle-animation.component.scss` | Movimento e prefers-reduced-motion |
| `site/src/app/features/account/raffle-admin/raffle-admin.module.ts` | NgModule lazy administrativo |
| `site/src/app/features/account/raffle-admin/raffle-admin-routing.module.ts` | Listagem e detalhe admin |
| `site/src/app/features/account/raffle-admin/raffle-admin.component.ts` | Cards, formulário de evento, participantes, comandos e moderação |
| `site/src/app/features/account/raffle-admin/raffle-admin.component.html` | Tela de gerenciamento e painel de presença |
| `site/src/app/features/account/raffle-admin/raffle-admin.component.scss` | Estilos do gerenciamento |
| `site/src/app/core/models/raffle.model.ts` | DTOs separados público/admin, presença, chat e versões |
| `site/src/app/core/http/background-request.context.ts` | HttpContextToken compartilhado para dispensar spinner |
| `site/src/app/core/services/raffle-api.service.ts` | Contratos HttpClient e headers corretos para cada credencial |
| `site/src/app/core/services/raffle-presence.service.ts` | Lease, timer único, visibilidade, saída best effort, reconexão |
| `site/src/app/core/services/raffle-sync.service.ts` | Recuperação REST na entrada/reconexão/lacunas, cursores e deduplicação dos eventos recebidos via WS |
| `site/src/app/core/services/raffle-identity.service.ts` | Persistência por evento, retomada, rotação/revogação e identidade de aba |
| `site/src/app/core/services/raffle-websocket.service.ts` | B escolhida: transporte socket/tickets/ack/reconexão |
| `back/sorteios/go.mod` | Novo módulo Go e dependências isoladas |
| `back/sorteios/go.sum` | Lock de dependências Go gerado na implementação |
| `back/sorteios/main.go` | Entry point Lambda HTTP; B também faz dispatch de eventos WS |
| `back/sorteios/internal/sorteios/routes.go` | Roteamento público, visitante e admin |
| `back/sorteios/internal/sorteios/auth.go` | JWT admin/site, credenciais visitantes, escopo e bloqueios |
| `back/sorteios/internal/sorteios/events.go` | CRUD, catálogo, transições e configurações |
| `back/sorteios/internal/sorteios/participants.go` | Importação, inclusão manual e deduplicação |
| `back/sorteios/internal/sorteios/draw.go` | Elegibilidade, pré-definição, reserva/finalização transacional e idempotência |
| `back/sorteios/internal/sorteios/presence.go` | Heartbeat, leases, visibilidade, duração e agregação |
| `back/sorteios/internal/sorteios/chat.go` | Mensagens, cursores, limite e distribuição autorizada |
| `back/sorteios/internal/sorteios/moderation.go` | Mute/bans e trilha administrativa |
| `back/sorteios/internal/sorteios/store.go` | Get/Query/Update/transactions com condições e paginação |
| `back/sorteios/internal/sorteios/models.go` | Entidades internas e DTOs públicos separados |
| `back/sorteios/infra/main.tf` | Lambda, role IAM específica, rotas REST, MOCK OPTIONS e settings do módulo |
| `back/sorteios/infra/variables.tf` | Nomes de tabelas, JWT via variável sensível, origens e configurações |
| `back/sorteios/infra/outputs.tf` | Identificadores necessários ao deploy, sem saída de segredos |
| `back/sorteios/infra/version_local` | Versão do módulo a publicar |
| `back/sorteios/infra/version_update` | Controle de versão publicada pelo deploy |
| `back/sorteios/README.md` | Contratos, variáveis e operação do módulo |
| `back/dynamoDB/sorteios.tf` | Tabela isolada, chaves, TTL, PITR opcional e Streams de outbox; ownership somente neste estado |
| `back/sorteios/internal/sorteios/fanout.go` | Audiência, lotes, retries e recuperação, compartilhados com o entrypoint do worker por fachada Go exportada |
| `back/sorteios/pkg/worker/handler.go` | Fachada exportada do processamento Streams/SQS; permite reusar domínio interno sem duplicar regras ou importar pacote internal de outro módulo |
| `back/sorteios/infra/websocket.tf` | Gateway WS exclusivo, rotas, integrações, deployment/stage e permissões de invocação/gestão de conexão |
| `back/sorteios/infra/queues.tf` | Fila de jobs, DLQ e política de redrive do serviço; outputs consumidos pelo worker |
| `back/sorteios_fanout/main.go` | Entry point independente da Lambda worker Streams/SQS, mantendo padrão bootstrap por diretório |
| `back/sorteios_fanout/go.mod` | Dependências e referência local explícita ao módulo sorteios para a fachada worker; sem mudança nos módulos existentes |
| `back/sorteios_fanout/go.sum` | Lock das dependências do worker |
| `back/sorteios_fanout/infra/main.tf` | Lambda worker, IAM próprio e event source mappings DynamoDB/SQS |
| `back/sorteios_fanout/infra/variables.tf` | Nomes/ARNs da tabela, stream, gateway e filas; entradas sem segredos no frontend |
| `back/sorteios_fanout/infra/outputs.tf` | Nome/ARN do worker e identificadores operacionais |
| `back/sorteios_fanout/infra/version_local` | Versão do worker a publicar pelo script atual |
| `back/sorteios_fanout/infra/version_update` | Versão do worker publicada, controlada pelo deploy |
| `back/sorteios_fanout/README.md` | Contratos, dependências e operação do worker |
| `back/sorteios/load/presence.js` | Carga futura de 50/100/200 usuários HTTP |
| `back/sorteios/load/event.js` | Carga futura de chat/comandos/presença WS e recuperação REST |

Testes novos previstos junto aos módulos: `raffle-presence.service.spec.ts`, `raffle-sync.service.spec.ts`, `raffle-identity.service.spec.ts`, `raffle-websocket.service.spec.ts`, `features/raffle/raffle-page/raffle-page.component.spec.ts`, `features/account/raffle-admin/raffle-admin.component.spec.ts`; backend `auth_test.go`, `draw_test.go`, `presence_test.go`, `chat_test.go`, `moderation_test.go`, `fanout_test.go` e `store_integration_test.go`, dentro de `back/sorteios/internal/sorteios/`, além de `back/sorteios_fanout/main_test.go` para dispatch dos eventos no entrypoint.

## 16. Recursos AWS a provisionar futuramente

| Recurso | A | B | Observação |
|---|---|---|---|
| Tabela `mundocolore-sorteios` | 1 | 1 | PAY_PER_REQUEST, TTL e chaves específicas; nenhum banco dedicado |
| Lambda de domínio | 1 | 1 | Go, provided.al2023, inicialmente 256 MB e 10 s, arquitetura x86 igual ao build atual |
| Worker Lambda | 0 | 1 para evento completo | B: Streams/SQS/fanout, timeout curto e lotes/retries; nenhum worker contínuo |
| Rotas e integrações REST | Adicionar | Adicionar | Gateway existente; publicar novo deployment do estágio |
| API Gateway WebSocket | 0 | 1 | Rotas connect/disconnect/default e de aplicação, estágio e logs |
| SQS + DLQ | 0 | 1 + 1 | B: entrega/revelação/retry; menor privilégio e retenção curta |
| Streams/mappings | 0 | Conforme B | Stream de outbox e mapeamento SQS; filtrar entidades e tratar falhas por registro |
| IAM roles/policies | Específicas | Específicas | Nenhum acesso irrestrito a todas as tabelas |
| Log groups | Explícitos | Explícitos | Retenção inicial 14 dias e sem payload/credenciais; logs de acesso mínimos |
| Throttling REST/WS | Sim | Sim | Por rota/estágio, sem reduzir limites globais da loja inadvertidamente |
| Alarmes opcionais | Poucos, avaliados | Poucos, avaliados | Preferir métricas nativas; contabilizar tarifa se fora de franquia |

Não criar nova distribuição CloudFront, Cognito, Function URL, Redis, container ou servidor para A. Não criar tabela extra só para connectionId em B; a modelagem de tabela única suporta o mapeamento. Nenhum desses recursos foi criado nesta etapa.

IAM mínimo da Lambda A: GetItem/Query/PutItem/UpdateItem/DeleteItem/TransactWriteItems nos ARNs específicos da nova tabela; GetItem em role/users/customer-manual somente para validar origem/autorização, sem escrita; logs apenas no grupo do módulo. Operação de importação por ID deve ler chave real da base de origem — o backend não confia no nome do frontend. Buscar candidatos continua pelos endpoints administrativos existentes. Se BatchGet for usado, autorizar explicitamente o método nos recursos necessários.

Em B, separar permissões de gestão de conexão `execute-api:ManageConnections` restritas à nova API/stage, SQS send/receive/delete/get attributes, Stream read no ARN específico, e escrita da outbox necessária. Não conceder `dynamodb:Scan`, `AmazonDynamoDBFullAccess`, `iam:*` ou `Resource:*` para funções de negócio. Retenção de log/rotas/políticas novas devem ter ownership Terraform definido para não conflitar com estados existentes do gateway.

### 16.1 Modelo Terraform escolhido: seguir a organização atual

Usar provider HashiCorp AWS compatível com `~> 5.0`, região `sa-east-1` e trava `allowed_account_ids` conforme os módulos atuais. Fixar lock ao implementar; não atualizar providers dos demais módulos. Manter build Linux AMD64, `provided.al2023`, binário `bootstrap`, ZIP por Lambda e `version_local`/`version_update`. Não introduzir CDK, SAM, Serverless Framework, um Terraform raiz para toda a aplicação ou migração global de estado.

Organização proposta, ainda apenas documental:

```text
back/
  dynamoDB/
    sorteios.tf                   # tabela e stream do domínio
    outputs.tf                    # acrescentar outputs do domínio
    version_local
    version_update
  sorteios/
    main.go                       # entrada HTTP/WS
    go.mod
    go.sum
    internal/sorteios/            # domínio e handlers
    pkg/worker/handler.go          # fachada compartilhada do worker
    infra/
      main.tf                     # Lambda, IAM e rotas REST novas
      websocket.tf                # API WS, rotas, stage/deployment
      queues.tf                   # SQS e DLQ
      variables.tf
      outputs.tf
      version_local
      version_update
  sorteios_fanout/
    main.go                       # entrada Streams/SQS
    go.mod                        # referência local à fachada worker
    go.sum
    infra/
      main.tf                     # worker, IAM e mappings
      variables.tf
      outputs.tf
      version_local
      version_update
```

Não executar comandos de criação/apply para produzir essa árvore nesta revisão. O próximo passo de implementação criará os arquivos somente quando essa etapa estiver autorizada.

### 16.2 Ownership dos recursos: um único estado por recurso

| Estado/módulo atual ou novo | Recursos que gerencia | Como se integra aos demais |
|---|---|---|
| `back/lambdas_gateway_externo/infra/` existente | Gateway REST `mundocolore-gateway` | Continua proprietário da API REST; o novo módulo apenas a consulta por data source, igual a analytics/DANFE |
| `back/dynamoDB/` existente | Nova tabela sorteios, TTL, criptografia, Stream NEW_IMAGE e PITR se aprovado | Acrescentar somente recursos/outputs novos; não mudar chaves, billing mode, TTL ou streams de tabelas existentes |
| `back/sorteios/infra/` novo | Lambda HTTP/WS, IAM próprio, recursos/métodos/integrações REST novos, gateway WS e rotas, stage/deployment WS, SQS/DLQ e log groups do módulo | Consome nome/ARN da tabela; exporta API ID/endpoints WS e ARNs das filas |
| `back/sorteios_fanout/infra/` novo | Worker Lambda/IAM/log group, mapping Stream e mapping SQS | Consome Stream ARN, filas e endpoint de gestão de conexão; não recria tabela/API/filas |
| `infra/terraform/` existente | Hospedagem Angular S3/CloudFront | Continua sem alteração estrutural obrigatória; websocketUrl vai na configuração pública do build |

Dois arquivos `.tf` dentro da mesma pasta participam do mesmo estado Terraform; `websocket.tf` e `queues.tf` organizam o novo módulo, sem criar stacks separados por arquivo. Não declarar novamente o recurso do gateway REST já gerenciado por outro estado. Não criar um segundo `aws_api_gateway_stage` para o estágio REST `prod` existente. Para rotas com pai compartilhado, verificar existência/ownership antes de declarar o recurso `/admin`; reutilizar o pai quando já existir, evitando conflito de path.

Comunicação entre módulos: usar outputs não sensíveis e data sources por nome/ID; o script de deploy obtém outputs e os passa como variáveis somente à etapa que precisa deles. Não é necessário acoplar os estados por `terraform_remote_state`, ler arquivos tfstate brutos nem copiar credenciais. Segredo JWT permanece variável sensível no fluxo já existente; `websocketUrl` é endereço público, sem segredo.

### 16.3 Recursos Terraform concretos previstos

- DynamoDB: um `aws_dynamodb_table` novo, separado dos loops de tabelas atuais, com `pk`/`sk`, `billing_mode = PAY_PER_REQUEST`, TTL `expiresAt` e `stream_enabled = true`, `stream_view_type = NEW_IMAGE`. Outputs de table name/ARN/stream ARN no módulo central.
- REST: `data aws_api_gateway_rest_api` pelo nome atual; novos `aws_api_gateway_resource`, `aws_api_gateway_method`, `aws_api_gateway_integration` e `aws_lambda_permission` somente para endpoints do sorteio. CORS/OPTIONS e throttling exclusivos das rotas novas. Reusar o gateway, não duplicar sua definição.
- WebSocket: `aws_apigatewayv2_api` com protocolo WEBSOCKET, nome exclusivo como `mundocolore-sorteios-ws` e seleção de rota por action. Adicionar `aws_apigatewayv2_integration`, `aws_apigatewayv2_route`, `aws_apigatewayv2_deployment` e `aws_apigatewayv2_stage`, além de permissões Lambda específicas. Routes connect/disconnect/default e as de aplicação pertencem somente a essa API.
- Deployment WS: dependências explícitas das rotas/integrações e trigger derivado das definições relevantes; stage novo referencia o deployment correto. Alterar/voltar esse deployment não publica o estágio REST da loja.
- Fila: `aws_sqs_queue` Standard de jobs e `aws_sqs_queue` de DLQ, com redrive e retenção definidas. Delay por mensagem somente para pequenas esperas até revealAt; não usar fila para agendar evento com dias de antecedência. Delay de até 15 minutos é o limite documentado; o desenho usa segundos. Fonte: [SQS delay queues](https://docs.aws.amazon.com/AWSSimpleQueueService/latest/SQSDeveloperGuide/sqs-delay-queues.html).
- Worker: `aws_lambda_function`, role/policies e dois `aws_lambda_event_source_mapping`, um para o stream e outro para SQS. Stream filtra somente INSERT de entidade outbox, não cada heartbeat, não mensagens já materializadas e não exclusões TTL. Usar resposta parcial de lote, limites de retry/idade e destino de falha; entrega ao menos uma vez exige idempotência. Fonte: [Lambda e DynamoDB Streams](https://docs.aws.amazon.com/lambda/latest/dg/with-ddb.html).
- SQS mapping: visibilidade da fila calculada em função do timeout/batching do worker, lotes pequenos e tratamento de falha por registro. Não usar uma única mensagem bloqueando a Lambda por toda a duração da animação.
- Observabilidade: `aws_cloudwatch_log_group` por Lambda/API com retenção explícita, logs sem tokens/query sensível e métricas nativas. Não habilitar logs de payload completo.

Configurações mínimas exportadas pelo módulo sorteios: `api_gateway_id` do REST usado pelo deploy, `websocket_api_id`, `websocket_url` WSS para o navegador, `websocket_management_endpoint` HTTPS para o SDK no backend, `jobs_queue_arn/url` e `dlq_arn`. Gerar endpoints a partir dos recursos/region/stage; não espalhar IDs fixos novos pelo código. Documentação de referência: [desenvolvimento WebSocket API Gateway](https://docs.aws.amazon.com/apigateway/latest/developerguide/websocket-api-develop.html) e [provider Terraform AWS 5.100 — API Gateway v2](https://registry.terraform.io/providers/hashicorp/aws/5.100.0/docs/resources/apigatewayv2_api). A sintaxe final deve ser validada contra a versão travada na implementação; não houve terraform init/validate/plan nesta revisão.

### 16.4 Ordem de build e publicação no modelo existente

```text
1. back/dynamoDB          -> tabela nova e Stream
2. back/sorteios          -> Lambda, REST novo, WS e filas
3. back/sorteios_fanout   -> worker e mappings dos recursos anteriores
4. site                  -> build com websocketUrl e publicação atual
```

Manter a ordem relativa exigida pelos módulos existentes e inserir essas dependências no script. A descoberta atual já reconhece cada nova pasta se houver go.mod, main.go e infra/main.tf; não é necessário adaptar o empacotamento para buscar cmd/fanout dentro da mesma pasta. O worker pode usar require/replace local explícito para o módulo sorteios, importando somente a fachada pública `pkg/worker`; não importar pacote `internal` de fora. Build deve acontecer com o checkout completo e não exige migração para go.work. Se código compartilhado do worker mudar, incrementar e publicar ambas as versões dependentes; testes do deploy precisam impedir worker antigo com domínio novo incompatível.

O script atual só faz create-deployment REST explicitamente para payments/orders_danfe. Incluir sorteios nessa condição é uma alteração localizada necessária. Esse deployment deve ser executado apenas depois da aplicação das novas integrações, com revisão do diff e coordenação sobre o gateway compartilhado. Flags de seleção de módulo precisam detectar pré-requisitos ausentes e não acionar publicação ampla de módulos pendentes sem necessidade.

Se worker/mappings ainda não estiverem saudáveis, a feature flag pública permanece desligada. Criar o stream não significa que o consumo está pronto; validar mapping antes de aceitar outbox de eventos reais. Não depender de LATEST na criação de mapping para não perder registros entre habilitação e consumo; avaliar TRIM_HORIZON com filtro/idempotência e janela de retenção apropriada, conforme [orientação de Streams](https://docs.aws.amazon.com/lambda/latest/dg/with-ddb.html).

### 16.5 Critérios de revisão do Terraform e proteção da loja

Na fase de implementação, aprovar somente plano aditivo esperado: recursos novos e integrações novas, sem destroy/replacement da API REST, tabelas da loja, Lambdas existentes, CloudFront ou bucket. Verificar que IAM/limits/configurações do sorteio têm escopo próprio. Não adicionar GSI/Stream/TTL a tabela de negócio existente para facilitar o módulo novo.

O isolamento é de recursos e permissões, não de conta: cotas regionais de Lambda e consumo da conta continuam compartilhados. Configurar limites após verificar disponibilidade, sem reservar capacidade excessiva que prejudique checkout. Teste de regressão deve incluir login, catálogo e checkout, além do sorteio, após a publicação REST. Rollback pode desabilitar feature flag/mappings e voltar artefatos/deployment WS sem destruir dados; mudanças REST precisam preservar rotas de outras funcionalidades.

**Escopo desta autorização documental:** incorporar a opção B e seu desenho Terraform. Não foram criados `.tf`, Lambdas, filas, gateways ou dependências, e não foi executado deploy. Permanecem válidas as restrições da etapa original até autorização para implementação.

## 17. Autenticação, autorização e moderação

### 17.1 Admin e usuário do site

Reutilizar JWT atual somente para identidades do site, com HS256 explicitamente aceito, expiração obrigatória e claim user_id/sub não vazia. Validar administrador ativo em role no backend para toda operação privilegiada. Não aceitar `isAdmin`, role ou userId do localStorage/body como autorização. No módulo novo, falhar fechado se segredo não estiver configurado; não copiar fallback de segredo de desenvolvimento encontrado em alguns handlers existentes.

AdminGuard protege navegação, mas o atacante pode chamar a API diretamente; repetir verificação no backend. O indicador de admin e permissão de receber chat retido não podem ser enviados livremente pelo cliente. JWT expirado ou usuário removido da role perde acesso administrativo. Sem refresh implementado, exibir necessidade de novo login; não inventar renovação automática. O evento público continua disponível com credencial anônima se o usuário decidir reentrar como espectador, sem preservar privilégios administrativos.

Na página pública, login existente é opcional. Join com JWT válido pode vincular verifiedUserId; join com JWT inválido retorna erro ou permite explicitamente nova entrada anônima, nunca atribui o userId alegado. Logout em sessão vinculada encerra/revoga aquela associação e para seus timers; uma nova sessão anônima só nasce por fluxo explícito de reentrada. Outra aba observa evento storage/sinal de logout.

### 17.2 Visitante sem login

Gerar credenciais opacas com aleatoriedade padrão segura e tamanho suficiente, armazenar digest no servidor, escopo por evento, expiração e versão para revogação. Usar header Bearer nos endpoints de visitante, nunca ID de visitante como segredo. O código exibido ao admin é um identificador de moderação separado da credencial.

Guardar token de sessão preferencialmente em memória/sessionStorage; credencial de retomada por evento no localStorage para continuidade, com risco de XSS documentado. Manter o padrão local sem transformar isso em autorização admin. Não pôr Bearer, resumeCredential ou IP em URL de compartilhamento, analytics, console ou logs. Segredo JWT fica somente no backend e no fluxo seguro já usado pelo deploy, não em environment Angular. CORS com origens permitidas e Cache-Control no-store; CORS não é autenticação nem impede clientes externos.

Uma aba nova cria lease própria. Gerar identificador de montagem em memória evita reutilizar sessão de aba duplicada que herdou sessionStorage. Inicialização concorrente de credencial anônima deve usar coordenação entre abas quando disponível e join idempotente; se ocorrer corrida sem armazenamento compartilhável, mostrar a limitação de unicidade em vez de prometer identificar pessoas físicas. Credencial estável permite bloquear o visitante enquanto ela existir; limpeza do navegador pode permitir nova identidade. Bloqueio absoluto de anônimo persistente não é garantível apenas por token local/IP.

### 17.3 Moderação silenciosa e bloqueio

- Mute mantém confirmação normal para o remetente; novas mensagens vão ao canal moderado e ao canal SELF, e somente administradores recebem a versão moderada de todos. Nunca enviar mensagem retida aos demais e ocultar apenas por CSS.
- Ao silenciar, também impedir que mensagens antigas desse autor voltem a ser servidas ao público. Publicar invalidação/remoção por messageId aos demais destinatários e reconstruir janela autorizada de chat quando necessário; preservar a visão do próprio remetente. Isso não recupera texto já visto/copiadado antes da ação.
- Leituras públicas verificam estado atual de moderação e autoria, inclusive em histórico/paginação/reconexão. Não revelar flags muted, motivo, canal moderado ou contadores privados ao remetente. API response, cache e fanout devem obedecer à mesma política.
- Bloqueio por credencial revoga visitante/sessões de todo o evento, impede join de retomada, sync e envio. A página passa a informar indisponibilidade/bloqueio de acesso; a exigência de silêncio aplica-se ao mute de mensagens, não ao acesso negado.
- Bloqueio IP usa IP obtido do contexto confiável do API Gateway, normalizado com IPv4/IPv6. Não confiar em `ip` no body nem em X-Forwarded-For arbitrário. Se houver proxy futuro, definir cadeia confiável antes de alterar a extração.
- IP é sinal auxiliar: NAT pode bloquear família/empresa inteira; IP móvel/VPN muda. Interface admin deve mostrar escopo/duração e exigir motivo, com reversão. Preferir bloquear credencial primeiro, sem impedir a opção solicitada de bloquear IP.
- B: negar connect e fechar conexões existentes quando bloqueadas, além de revalidar mensagens. A: próximas requisições recebem 403, com limite normal de sync de aproximadamente 3 s em aba visível.

### 17.4 Proteção contra excesso e dados pessoais

Limites propostos a validar na carga: payload de entrada 4 KiB, nome 1–40 caracteres visíveis com trim/controle removido, chat até 500 caracteres; limite por visitante de seis mensagens/minuto com burst de duas e limite total inicial da sala de 30/minuto. Volume financeiro típico assumido é 12/minuto. Usar contador curto/condicional por janela para rotas de escrita sujeitas a abuso, contabilizando suas escritas adicionais na margem. Não armazenar histórico infinito desses contadores.

Avaliar limites por transporte: REST cobre rajadas de join/tickets/admin/recuperação; WS cobre cerca de 13,3 heartbeats/s para 200 conexões e fanout de mensagens/rodadas. O modelo A de comparação geraria perto de 80 requests HTTP/s com sync3, mas esse polling não faz parte de B. Um ponto inicial para teste de rajada REST é 200 req/s e burst 400, ajustado após medir uso compartilhado; não alterar limites globais do gateway sem revisão. Reservar concorrência da Lambda apenas após verificar capacidade compartilhada para não prejudicar checkout. Join deve suportar 200 entradas com jitter de 0–3 s, inclusive uma rede NAT; não aplicar limite IP baixo que exclua todo o evento. Penalizações progressivas por IP/credencial apenas após detectar excesso. Gateway throttling é proteção de estágio, não rate limit individual garantido. WAF é opção posterior, com custo/ownership próprios; não pressupor que já existe nem criar por padrão.

Dados públicos limitados a apelidos e nomes de participantes expressamente cadastrados para exibição. Acesso à lista completa de presença e atributos internos fica com admin; o público recebe total e nomes do palco/ganhadores conforme regras do evento. Retenção de IP mínima para o bloqueio; hashes de IP também podem ser dados pessoais e devem receber controles. Sem fingerprint invasivo. Auditoria de ganhadores pré-definidos/moderação acessível apenas a admins.

## 18. Estratégia de testes unitários, integração e falhas

### 18.1 Unitários relevantes

Angular, com Jasmine/Karma já disponíveis e HttpTestingController/fakeAsync:

- Timer único por lease, jitter limitado, sem requests concorrentes e sem vazamento após OnDestroy/troca de rota.
- Retry/backoff não mata o timer; falha não conserva status Conectado após prazo; 401/403 não geram retry infinito.
- Visibilitychange não cria segundo timer; bfcache/pagehide/pageshow; storage/logout entre abas.
- Separação de credenciais visitante/admin e requests de background sem spinner.
- Máquina de estados da animação com relógio falso; ausência de winner antes da revelação e confirmação; efeitos uma vez por rodada e recuperação após F5.
- AdminGuard/menu, lista de elegíveis e regra de vários ganhadores; integração dos DTOs sem dados privados.

Go, com relógio/gerador/repositorio injetáveis:

- JWT inválido/expirado, ausência de exp, algoritmo não permitido, role desativada e ID alegado no body.
- Sessões de pessoas diferentes, mesma pessoa em duas abas, seq duplicado/fora de ordem, geração antiga e heartbeat atrasado após leave.
- Limite exato de 45 s e TTL atrasado; duração estimada/união de intervalos.
- Pré-definido válido/inválido, quantidade de vencedores maior que elegíveis, não repetição, distribuição de seleção por construção correta e concorrência de rodadas.
- Idempotência com mesmo requestId/payload e rejeição de payload diferente; conflito de revisão retorna 409.
- Shadow mute em POST/GET/histórico/sync e retomada, mensagem antiga removida para terceiros, admin e próprio autor mantêm visão autorizada.
- Bloqueio token/IP, IPv6 normalizado, headers forjados ignorados e expiração lógica de credencial/ban.
- DTO público com whitelist não contém vencedor reservado/predefinedWinners/PII/flags privadas em nenhuma fase.

Não testar apenas que métodos foram chamados: validar estados, conteúdo autorizado e concorrência. Testes não serão criados nem executados nesta fase documental.

### 18.2 Integração

Ambiente isolado com tabela de teste e prefixos próprios, JWT de teste e stack de homologação. Validar transações condicionais, paginação, TTL configurado sem esperar sua remoção física, cabeçalhos CORS/no-store, stage deployment e IAM. DynamoDB Local, se usado, não substitui teste de IAM/Gateway na AWS. Não reutilizar clientes reais, tokens ou tabelas de produção em carga.

Fluxo ponta a ponta: admin cria evento, importa os dois tipos de base e cria participante avulso; abre link anônimo; conversa; testa mute/bans; executa três vencedores sem repetição, incluindo um pré-definido; público acompanha nome/estado/efeitos; encerra; reconecta e consulta resultados finais. Validar link compartilhável em acesso direto/F5 e layout sem navbar/menu.

B adicional: conexão expirada aos 10 min sem tráfego/2 h, ticket reutilizado negado, hello após connect, disconnect ausente/duplicado, 410 e remoção de órfão, reconexão sem duplicar pessoa, fila duplicada/fora de ordem, DLQ/replay e worker que não publica antes de revealAt.

### 18.3 Tratamento obrigatório dos cenários de falha

| Cenário | Opção A | Opção B | Identidade/estado resultante |
|---|---|---|---|
| Fechar navegador | Leave pode falhar; expirar por lastSeen | Disconnect pode chegar; lease é fallback | Offline lógico até 45 s desde última confirmação |
| Fechar aba | Encerrar apenas lease correspondente | Remover apenas connectionId/geração correspondente | Outra aba mantém a pessoa online |
| F5 | Join retoma visitorId e emite lease nova | Novo ticket/connectionId | Deduplicar pessoa; lease velha expira |
| Navegar para outra rota | OnDestroy cancela streams e tenta leave | Fecha socket e tenta leave | Sem timers globais sobreviventes |
| Perder internet | Request timeout/backoff e UI sem confirmação | close/error/retry; não confiar só no evento close | Servidor expira lease; UI informa reconexão |
| Recuperar internet | Revalidar credencial e join/heartbeat/sync | Ticket novo, reconectar e recuperar cursor | Estado atual, sem reiniciar rodada |
| Múltiplas abas | Leases diferentes | Conexões/leasing diferentes | Contar uma identityKey |
| Múltiplos dispositivos | UserId verificado deduplica; anônimo não identifica mesma pessoa | Igual | Não prometer deduplicação civil de anônimos |
| Celular bloqueado | Timer pode suspender | Socket/keepalive pode suspender | Sem confirmação, preservar último estado hidden se recebido |
| Aba em segundo plano | Visibility API; heartbeat pode ser limitado | Mesmo problema | Não garantir execução exata do JavaScript |
| Token expira | 401 encerra ciclo autenticado; reentrada controlada | Verificar authExpiresAt em cada mensagem; desconectar | Não renovar privilégio silenciosamente |
| Logout | Sinal local e storage encerram associação | Invalidar conexão/autorização vinculadas | Admin perde acesso; visitante opcional reentra sem privilégio |
| 200 entradas simultâneas | Jitter, limites e tabela sob demanda | Jitter também na conexão/tickets | Evitar rajadas repetitivas sincronizadas |
| Evento encerrado inesperadamente | State/closeAt no backend limita heartbeat/sync/chat | Emitir event.closed quando possível e rejeitar novas ações | Pausar animação; recuperar resultado persistido se já finalizado |

Expiração automática lógica do evento usa closesAt + política de tolerância. Fechar a aba do admin não encerra o evento automaticamente. Em pane geral, não declarar vencedor que não esteja persistido; exibir indisponibilidade e retomar o estado durável. Nenhuma alternativa prova que um usuário está olhando para a tela.

## 19. Estratégia de teste de carga com 200 usuários

Carga somente após aprovação da implementação, em ambiente isolado e com limite de gasto. k6 ou equivalente externo; nenhum pacote Angular novo.

1. Smoke com 10 usuários por 5 min, validar métricas e ausência de gravações em tabelas de negócio.
2. Execuções de 50 e 100, depois 200 usuários, por 30 e 60 min; entrada em uma rajada de 200 e também entrada distribuída em 3 s. Usar credenciais diferentes e incluir uma mesma rede NAT simulada.
3. Perfil de presença: usuários inativos com heartbeat15; painel15; 20% hidden; duplicar abas de 20 usuários sem contar como pessoas novas; parte autenticada no mesmo userId em outro dispositivo.
4. Perfil completo B: conexões WS, heartbeat15, 12 mensagens/minuto por sala em média e rajadas até limite proposto, cinco rodadas/um pré-definido, moderação/bloqueios e recuperação REST durante a carga. Sync HTTP3 pertence somente ao benchmark comparativo A, não à operação normal B.
5. Derrubar rede de 20%, suprimir leave/disconnect, retomar depois de 2 min, gerar F5, latência 2–5 s, 429/5xx injetados, seq fora de ordem e expiração de credencial.
6. B escolhida: fanout para 200, destinatários retidos, 410, retries, fila duplicada, conexão silenciosa órfã, recuperação de gaps e REST existente sob operação normal da loja.

Métricas: invocações/duração/concurrency/cold starts Lambda, 4xx/5xx/429 e latência API, consumed RRU/WRU/throttling DDB, tamanho de Query/páginas, volume de logs, bytes de saída, erro de contagem e atraso observado de chat/resultado. B inclui minutos/mensagens WS, backlog, DLQ e tempo de fanout.

Critérios de aceite propostos: nenhuma identidade falsificada ou mensagem retida vazada; zero ganhador duplicado/alterado por concorrência; contagem converge após perdas dentro de 60 s + latência no painel; p95 de heartbeat abaixo de 1 s e de sync abaixo de 1,5 s na região/rota de teste, a validar contra localização real; atraso de chat em A p95 até 5 s; todos recebem estado agendado antes de startAt com rede saudável, ou recuperam sem anunciar resultado falso; efeitos de vitória consistentes com o resultado oficial. Relatar erros transitórios e recuperação, não esconder falhas por retry. Não fazer spam em canais externos nem contatar participantes reais.

## 20. Implantação e rollback

Planejamento apenas: nenhum comando de build/deploy/AWS foi executado. A sequência futura precisa respeitar os arquivos já modificados localmente.

1. Aprovar escopo/premissas, especialmente latência3, regra de elegibilidade e pré-definição. Isolar diff do novo módulo e registrar baseline das alterações locais existentes.
2. Implementar/testar localmente; preparar feature flag de sorteio desabilitada. Validar Terraform plan sem alteração das tabelas atuais nem recursos substituídos da loja.
3. Provisionar tabela/Stream, depois sorteios com handlers/REST/WS/filas, e depois sorteios_fanout com mappings; confirmar saúde antes de publicar frontend, conforme seção16. Adaptar `back/deploy_lambdas.py` para deployment REST também com sorteios e dependências entre módulos. Coordenar deployment do gateway compartilhado para não publicar mudanças alheias sem revisão.
4. Validar endpoints e CORS em homologação com usuários sintéticos e fazer teste de carga. Configurar limites/retentividade antes do link público ser divulgado.
5. Publicar frontend por último pelo fluxo de versões existente; invalidar apenas assets/HTML conforme fluxo atual, sem cache de respostas privadas.
6. Habilitar flag para admin de teste, criar evento pequeno e fazer smoke. Depois habilitar evento público e observar métricas no período; não confundir ativação com publicação automática de qualquer evento draft.
7. B escolhida: seguir ordem tabela → sorteios/REST/WS/filas → sorteios_fanout/mappings → frontend, conforme seção 16; validar replay/DLQ antes de liberar o evento público.

Rollback: fechar/pausar evento com registro, desabilitar flag e novas entradas; restaurar build frontend anterior e ZIP/código Lambda anterior compatível com esquema aditivo. Restaurar deployment REST anterior se a falha estiver nas rotas, cuidando das demais mudanças da API. Não destruir a tabela ou apagar ganhadores/chat/auditoria durante rollback. Mensagens/credenciais de schema novo precisam continuar rejeitadas com erro compreensível por versões antigas; preferir avanço corretivo se já houver rodada publicada.

Não há alias/versionamento Lambda uniforme identificado nos módulos; para rollback concreto guardar artefatos imutáveis de release e versão anterior. Aliases podem ser introduzidos somente no módulo novo se aprovados, sem presumir pipeline existente. O deployment script marca version_update após sucesso; não forçar versões para fingir deploy concluído. Restaurar versões de controle de modo compatível com o mecanismo `version_local > version_update`, sem executar deploy amplo de outros módulos pendentes.

## 21. Estimativa de esforço

Horas de engenharia para implementação futura por profissional familiar com o projeto, incluindo validação; não é prazo corrido nem trabalho executado. Faixas consideram reutilização dos componentes de busca e sem grandes mudanças na loja.

| Etapa | Horas A |
|---|---:|
| Fechar regras, DTOs e desenho das telas | 4–6 |
| Tabela, IAM, Lambda-base, rotas e integração de deploy | 6–10 |
| Backend CRUD de eventos, importação e deduplicação | 8–12 |
| Identidade anônima, leases, presença, bloqueios e duração | 8–12 |
| Rodadas, pré-definidos, várias posições, concorrência e auditoria | 10–16 |
| Chat incremental, moderação silenciosa e idempotência | 10–16 |
| Tela administrativa, participantes, links e painel | 12–18 |
| Tela pública, estados, animação, fogos e acessibilidade | 12–18 |
| Serviços Angular, ciclo de vida e integração auth/interceptor | 6–10 |
| Unitários/integração dos casos críticos e carga | 12–18 |
| Homologação, release documentada e rollback | 4–6 |
| **Total evento completo A** | **92–142 h** |

O subtotal A equivale aproximadamente a 12–18 dias úteis de 8 h, como referência. **Para B escolhida, usar o total de 112–174 h, aproximadamente 14–22 dias úteis**, acrescentando 20–32 h de socket/tickets, gateway, fanout/outbox/fila, integração entre os dois módulos Terraform e testes de recuperação ao subtotal da tabela. Presença isolada B seria 28–44 h. O uso do modelo atual de Terraform reduz mudanças estruturais, mas não elimina o trabalho de conexão/reentrega. SDK somente nos módulos novos cabe na margem de backend; migração de SDK/framework da aplicação inteira não está incluída.

## 22. Riscos e mitigações

| Risco ou limite | Mitigação concreta |
|---|---|
| Confundir espectador com inscrito | participantId separado de visitorId; UI mostra elegibilidade e presença separadamente |
| Anônimo reentra depois de limpar token | Limite conhecido; bloquear credencial/IP, expiração, rate limit e convite/login para elegibilidade quando necessário |
| Ganhador pré-definido aparece antes | Item/DTO privados separados e testes de todos os endpoints/estados; sem resultado oculto no bundle |
| Dois admins iniciam ao mesmo tempo | expectedVersion, reserva condicional e recibo de idempotência na mesma transação |
| Confete anuncia pessoa errada por timeout | Nunca inferir resultado pelo último nome; aguardar winner oficial e deduplicar por roundId |
| Mobile suspende timer/socket | Lease lógica, visible/hidden e recuperação de snapshot; mensagem honesta de confirmação |
| IP compartilhado causa bloqueio coletivo | Token preferencial, duração/motivo, normalização e opção de reversão |
| Mute vaza no histórico ou cache | Autorização no backend por destinatário, feeds privados, no-store e testes GET/replay/old messages |
| Múltiplas abas inflam contagem/duração | Leases por aba, identityKey deduplicada e união de intervalos |
| Timer/RxJS se multiplica | Serviço por página, start idempotente, stop em OnDestroy e takeUntil na cadeia externa |
| Polling mostra spinner a cada chamada | HttpContext de background e modificação mínima do interceptor |
| Scan de usuários domina custo | Busca explícita paginada/debounce no admin; nunca em heartbeat/sync; medir custo da base |
| DDB TTL atrasado mantém usuário online | Não usar TTL como critério; lastSeen/expiração/autorização lógicos |
| Presença gera histórico enorme | Atualizar lease existente; logs mínimos sem payload; retenção explícita |
| Rajada interfere no checkout | Limites específicos do módulo, jitter, medição de concurrency da conta e carga isolada |
| REST novo não publicado pelo script | Corrigir branch de deployment e teste em back/test_deploy_lambdas.py |
| Angular antigo/SDK legado | Código compatível com 14, teste no build atual e SDK do módulo novo avaliado isoladamente |
| Ausência de tarefa em background em A | Revelação/finalização preguiçosa no primeiro sync; timestamps duráveis; nenhuma promessa de execução sem usuários |
| Eventos perdidos em B | Outbox, fila, DLQ, idempotência e sync por cursor; não depender apenas de push |
| Estimativa AWS difere da fatura | Tarifas regionais, colunas sem franquia, medir bytes/duração, saldo de Billing e margem |

## 23. Pseudocódigo da solução B escolhida

Trechos conceituais para orientar implementação; não são código inserido no projeto e omitem DTOs/erros acessórios. Usar APIs disponíveis no Angular 14/RxJS 7.5.

### 23.1 Um ciclo WebSocket por montagem

```text
onPageEnter(publicId):
  stopPreviousRun()
  criar runId e Subject stop$ exclusivos desta montagem
  REST join com resumeCredential opcional e nome escolhido
  persistir apenas credenciais desta identidade/evento e obter ticket curto
  instalar visibilitychange, pagehide, pageshow e storage/logout
  abrir WebSocket com ticket; onopen enviar hello com cursores/version
  aguardar snapshot/ack do servidor; onopen isolado não confirma presença
  marcar Conectado somente com serverNow/onlineUntil confirmados
  criar um único timer de 15 s com fase/jitter limitado:
    se socket aberto e sem presença anterior aguardando ack:
      enviar presence com sessionId, generation, seq e visibilityState
    receber presence.ack e atualizar lastSeen/onlineUntil
    se prazo onlineUntil venceu: exibir Sem confirmação recente
  processar chat.message, round.scheduled, round.result e event.closed:
    deduplicar por messageId/version; recuperar lacuna por REST sync
  ao visibilitychange/online:
    coordenar confirmação no mesmo fluxo e recuperar snapshot quando necessário
  ao close/error inesperado:
    invalidar socket/ack pendentes; parar timer anterior
    backoff com jitter 1–30 s; REST ticket novo; reconectar e hello
    se credencial expirou/bloqueada: parar sem retry infinito

onPageLeave():
  invalidar runId e emitir stop$; remover todos listeners
  fechar socket; cancelar timer, backoff e requests desta montagem
  tentar fetch keepalive POST leave com Bearer e body pequeno
  ignorar falha de saída; expiração lógica cobre o caso
```

Manter uma conexão e um timer por montagem. Uma reconexão cria geração/socket novo e invalida callbacks antigos; resposta de socket/runId anterior não altera a sessão atual. Requests REST de tickets/snapshot podem usar exhaustMap e retry limitado no inner Observable; timers e backoff terminam com OnDestroy/Subject, compatíveis com Angular 14. Não enviar heartbeat HTTP e WS em paralelo como dois relógios independentes da mesma lease.

`sendBeacon` não permite definir Authorization arbitrário; não colocar Bearer no body/URL só para usá-lo. O fetch keepalive permite headers, mas ainda está sujeito a CORS, quotas e encerramento do navegador. Saída Angular normal pode usar HttpClient se houver tempo; nenhuma modalidade de leave é garantia de desconexão. Não usar beforeunload como mecanismo principal.

### 23.2 Heartbeat e painel

```text
handlePresence(request):
  identity = buscar connectionId do contexto WS -> sessão e visitante existentes
  validar também prazo de autorização e geração da conexão
  validar evento aberto, token não expirado, ban de visitante/IP
  validar sessionId pertence à identity e generation é atual
  now = relogioServidor()
  se lastSeen venceu por 45 s: retornar 409 REJOIN_REQUIRED e criar nova lease no join
  Update lease:
    condição: generation correta, não encerrada, seq > lastSeq
    connectedAt = if_not_exists(connectedAt, now)
    lastSeen = now; lastSeq = seq; visibilityState = valor validado
    accumulatedSeconds += min(now - ultimoLastSeen, 45 segundos)
    expiresAt = prazo de limpeza de 7 dias
  se seq duplicada: retornar confirmação atual sem duplicar duração
  se sessão fechada: exigir novo join, não ressuscitar com ping atrasado
  retornar serverNow e onlineUntil = lastSeen + 45 segundos

adminPresence(eventId, jwt):
  exigir JWT válido e role ativa
  consultar todas as páginas de EVENT#eventId#PRESENCE
  selecionar leases não encerradas e recentes ao relógio do servidor
  agrupar por verifiedUserId ou visitorId
  contar grupos, calcular visibilidade e união de intervalos
  retornar total, pessoas, sessões e asOf; sem credentialHash
```

### 23.3 Rodada, revelação e próxima posição

```text
startRound(admin, eventId, requestId, expectedVersion):
  validar admin, versão e estado
  se recibo idempotente existe com mesmo payload: retornar resposta anterior
  candidatos = snapshot de inscritos elegíveis menos reservados/ganhadores
  alvo = pré-definido válido da posição OU crypto/rand.Int(candidatos)
  transação:
    exigir versão e estado de evento
    exigir alvo elegível e não reservado
    reservar alvo; gravar round privado e timestamps
    atualizar estado/version do evento
    gravar outbox de rodada agendada e job de revelação
    gravar recibo requestId
  retornar somente roundId, startAt, revealAt e estado público

workerReveal(job):
  validar job/outbox, eventId, roundId e geração
  se serverNow < revealAt:
    reenfileirar com delay calculado e finalizar esta invocação
  transação idempotente publica alvo reservado, elegibilidade e próxima posição
  gravar outbox do resultado na mesma transação
  retornar; broadcast é feito pelo fluxo de entrega da outbox

syncREST(visitor, cursors):
  validar visitante, evento e bans
  se rodada pendente E serverNow >= revealAt:
    transação idempotente:
      publicar mesmo alvo reservado
      marcar participante ganhador e removê-lo da elegibilidade
      avançar posição/version
      se automático e faltam posições: agendar próxima rodada futura
  montar DTO público com whitelist
  ler apenas mensagens permitidas para este destinatário
  nunca retornar ganhador privado antes do relógio do servidor liberar
```

### 23.4 Chat e moderação

```text
sendMessage(visitor, messageId, text):
  validar credencial/bans/tamanho/rate limit
  se recibo existe: retornar a mesma confirmação
  canal = visitor.muted ? MODERATED : PUBLIC
  ler versão/contador do canal
  transação com condição de contador e messageId ausente:
    avançar contador
    gravar mensagem no canal autorizado
    gravar recibo idempotente
    se muted: gravar cópia SELF do visitante
    gravar outbox para entrega dirigida pelo worker
  retornar accepted e createdAt uniformes

readMessages(viewer):
  publico = Query incremental no canal PUBLIC
  filtrar autores atualmente muted para terceiros
  incluir SELF apenas do próprio visitor
  se role admin ativa: incluir MODERATED
  retornar cursores independentes, sem flags de moderação ao remetente
```

### 23.5 Outbox, fila e fanout sem espera contínua

```text
onStream(records):
  aceitar apenas INSERT de entity_type = outbox
  para cada registro:
    montar job com messageId, eventId, tipo e notBefore
    enviar SQS com delay limitado se necessário
  retornar falhas parciais; duplicatas serão idempotentes

onQueue(job):
  se job já processado: confirmar sem repetir transição
  se notBefore ainda está no futuro: reprogramar sem dormir na Lambda
  se reveal: executar a mesma finalização transacional do domínio
  se broadcast:
    obter conexões/leases válidas do evento por Query
    selecionar destinatários conforme permissão atual e canal
    enviar via PostToConnection em lotes com concorrência limitada
    410: invalidar somente conexão/geração correspondente
    falha transitória: repetir destinatários pendentes, com limite/DLQ
  registrar progresso/entrega e retornar
```

O worker reutiliza a fachada de domínio exportada por `back/sorteios/pkg/worker/handler.go`; sua Lambda, pacote e Terraform ficam em `back/sorteios_fanout/`. Duplicatas de transporte ainda podem chegar: o navegador deduplica por messageId/roundId, e transações impedem repetir uma vitória. Cursores REST corrigem perda de mensagens, sem reiniciar o sorteio.

## 24. Plano em etapas pequenas e respostas finais

### 24.1 Sequência futura de implementação

1. Fechar DTOs, regras de elegibilidade, tempos e critérios de aceite, com este documento aprovado. Produzir testes dos invariantes de identidade/ganhador antes de expor rotas.
2. Criar módulo Go, tabela nova e contratos base de evento, com validação JWT/admin e DTO público. Primeiro incremento verificável: criar draft e consultar metadados públicos sem vazar configuração.
3. Implementar participantes de três origens e deduplicação por origem/pessoa canônica. Incremento verificável: mesma importação não gera concorrente duplicado.
4. Implementar join anônimo, tickets, gateway WS, conexão/lease, heartbeat de aplicação, leave e painel; verificar F5, duas abas e desconexão silenciosa. Expor indicador de conexão confiável somente após confirmação.
5. Implementar gerenciamento Angular e item de menu admin. Conferir acesso direto à rota/API por não admin.
6. Implementar reserva transacional, resultados pré-definidos, várias posições e máquina de estados com testes de concorrência. Verificar que vencedor não sai antes do prazo.
7. Implementar worker, stream de outbox, fila/DLQ e publicação dirigida de rodada/resultado; testar job duplicado e reconexão antes da liberação pública.
8. Implementar página pública com palco/animação/fogos, eventos WS e recuperação REST; chat dirigido, mute, bans token/IP e auditoria. Validar modo reduzido, celular e isolamento entre público, autor e admin, inclusive mensagens antigas/reconexão.
9. Integrar contexto sem spinner, logout/visibilidade e compartilhamento do link. Concluir testes unitários e integração de fluxos críticos.
10. Executar carga escalonada, ajustar memória/limites por métricas e atualizar orçamento. Homologar release/rollback.
11. Publicar B na ordem e ownership Terraform da seção 16 somente após autorização da implementação/implantação cabível, habilitar gradualmente e observar um evento piloto. A permanece documentada como comparação e não será provisionada em paralelo.

Não é necessário concluir etapas futuras em produção para revisar cada incremento; usar ambiente isolado. Não instalar bibliotecas ou criar recursos antes da aprovação desta fase de planejamento.

### 24.2 Respostas objetivas

| Pergunta | Resposta |
|---|---|
| Qual solução foi escolhida? | **B híbrida**, por orientação do usuário: WS exclusivo do sorteio para presença/chat/notificações e REST existente para cadastro/admin/entrada/recuperação |
| Qual exige menos alterações no Angular? | **A**; reutiliza HttpClient/RxJS já presentes |
| Qual reutiliza mais recursos? | **A**, especialmente gateway REST, deploy e padrão de página pública com timer |
| Qual tem menor custo mensal de consumo AWS? | **B** no perfil modelado; aproximadamente US$ 0,63 completo contra US$ 2,39 em A para 200/60, antes de benefícios e margem |
| Melhor equilíbrio para a prioridade definida? | **B híbrida**, com heartbeat de aplicação15, expiração lógica45, chat/rodadas por push e recuperação REST; A continua exigindo menos esforço inicial |
| É possível dentro do Free Tier? | Parte do consumo pode caber, mas saldo/elegibilidade não foram confirmados. DDB sob demanda continua pago; desembolso zero exige créditos elegíveis ou desenho provisionado/benefícios suficientes, com limitações de pico |
| Quantas Lambdas novas? | **2 em B completo**, nos módulos sorteios e sorteios_fanout, sem Lambda contínua; 1 tabela e 1 gateway WS novos |
| Nova tabela é realmente necessária? | Não por limitação da AWS, mas **1 nova tabela é recomendada** pelo esquema/retenção/permissões atuais; ela atende sorteio+presença+chat. Não precisa de segunda tabela só de presença |
| Quais bibliotecas Angular instalar? | **Nenhuma**. Novos módulos Go usam dependências equivalentes às existentes e avaliadas na implementação |
| Tempo de implementação? | **B completo: 112–174 h**, aproximadamente 14–22 dias úteis de 8 h; estimativa inclui infraestrutura no modelo Terraform atual |
| Como o Terraform seguirá o modelo atual? | Tabela em back/dynamoDB, uma pasta Go/infra por Lambda, provider/região/trava de conta existentes, gateway REST consultado por data source e WS gerenciado pelo módulo novo; detalhes na seção16 |
| Tempo máximo para identificar desconexão? | Janela lógica **até cerca de 45 s desde a última confirmação**; painel pode refletir em **até cerca de 60 s + latência**, com serviço saudável. Leave/disconnect podem antecipar, sem garantia; indisponibilidade geral não tem teto absoluto |

**Atualização em 28/12/2026:** implementação e publicação autorizadas pelo usuário e concluídas via `back/Publicar atualizacoes.bat`, com teste funcional na AWS e limpeza do evento técnico. As restrições documentais acima registram a fase anterior. Consultar `docs/PUBLICACAO-SORTEIOS.md` para versões, endereços e limites operacionais atuais.
