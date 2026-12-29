# Sorteios — REST existente e WebSocket exclusivo

Implementação da opção B publicada em 28/12/2026 pelo `back/Publicar atualizacoes.bat`. Recursos AWS e frontend disponíveis; o teste funcional com dois visitantes sintéticos passou, e os dados temporários foram removidos. Registro completo em [docs/PUBLICACAO-SORTEIOS.md](../../docs/PUBLICACAO-SORTEIOS.md).

- Página pública: `/sorteio/:publicId`, sem login obrigatório e sem navbar/menu.
- Administração: `/minha-conta/sorteios`, protegida por AuthGuard/AdminGuard e verificação de JWT/role no backend.
- REST: `/raffles/:publicId` e `/admin/raffles`, no gateway `mundocolore-gateway` existente.
- WSS: API própria `mundocolore-sorteios-ws`. O backend informa seu endereço no join; não é preciso inserir um ID de gateway no bundle Angular.

## Organização e dados

`back/sorteios/` contém Lambda HTTP/WS, domínio e fachada exportada do worker. `back/sorteios_fanout/` possui outro bootstrap, ZIP, versões e Terraform, como as demais Lambdas do projeto. Ambos usam SDK AWS Go v2; não há atualização das dependências Go dos módulos antigos nem nova dependência Angular.

Tabela isolada `mundocolore-sorteios`, pk/sk, PAY_PER_REQUEST, criptografia, PITR, TTL e Stream NEW_IMAGE, definida em `back/dynamoDB/sorteios.tf`. Nenhum Scan no domínio novo.

**Ajuste de implementação em relação ao modelo detalhado do plano:** metadados privados, até 200 participantes e até 20 rodadas ficam no agregado versionado EVENT#id/META. Alterações administrativas/finalização usam CAS/transações; catálogo, lookup público, auditoria e outbox são atualizados atomicamente. Isso evita transações de centenas de participantes e permite congelar elegibilidade com uma única revisão. O DTO público é construído campo a campo: não inclui configurações pré-definidas, origem de cadastros ou resultado reservado. Não confundir o agregado privado com o DTO público.

Visitantes, credenciais com digest, tickets descartáveis, leases, conexões, canais de chat, recibos, contadores de rate limit e outbox são itens separados. Leases e mensagens expiram após sete dias; expiração de presença em 45 s é lógica, independente do TTL. Nome não identifica pessoa. Usuários verificados são deduplicados por userId; anônimos por credencial, sem garantia de reconhecer uma pessoa após limpar o navegador.

Cadastros do site e manuais são lidos por ID e copiados para o evento. O admin pode vincular outra origem a participante existente para não dar duas chances à mesma pessoa; nomes iguais não são fundidos automaticamente. Inclusão avulsa não cria conta na loja. Mute mantém histórico e mensagens novas visíveis ao próprio autor e aos administradores; terceiros recebem invalidação e conteúdo filtrado no servidor. Bloqueio por código e IP é por evento, com auditoria e reversão.

## API

Público: `GET /raffles/:publicId`, `POST .../join` com `{displayName,resumeCredential?}`. Join devolve visitorToken, sessionId, ticket curto e websocketUrl. O Bearer de visitante vale somente para esse evento. `GET .../sync` recupera snapshot/cursores, `POST .../tickets` renova ticket para lease recente, `PATCH .../me` altera o próprio nome, `POST .../leave` encerra apenas essa lease.

Admin: `GET/POST /admin/raffles`, `GET/PATCH /admin/raffles/:eventId`, `POST .../participants`, `DELETE .../participants/:participantId`, `POST .../actions`, `POST .../rounds`, `GET .../presence`, `GET .../chat`, `POST .../moderation` e `GET .../audit`. Mutações do agregado exigem expectedVersion. Criação e início de rodada exigem requestId idempotente; mesma chave com payload diferente retorna conflito. Configuração de pré-definidos é enviada no PATCH do evento, não em endpoint separado.

WebSocket: `$connect` consome ticket em transação e valida Origin; `$disconnect` é best effort. Após abrir, cliente envia `{action:'hello',payload:{}}`. Mensagens de aplicação: `presence` com seq/visibilityState e `chat.send` com messageId/text. Respostas incluem `presence.ack`, `chat.ack`, `chat.message`, `sync.required` e `error`. Hello/heartbeat confirmados atualizam estado online; abrir o socket sozinho não mostra Conectado.

O worker envia eventos pequenos e usa `sync.required` para o navegador recuperar estado canônico via REST. Nomes animados são locais, não tráfego por nome. O resultado fica reservado no servidor até revealAt. Fila agenda a revelação em segundos, sem Lambda dormindo. Transação garante uma vitória por posição; vencedores são excluídos das próximas escolhas. Pré-definidos futuros ficam reservados para suas posições. Finalização REST idempotente permite recuperar resultado mesmo se a entrega do worker atrasar.

Chat: até 500 caracteres, seis mensagens/minuto por visitante e 30/minuto na sala. Presence heartbeat15, timeout lógico45; resumo online em15. Fila Standard com DLQ/retentividade, processamento ao menos uma vez, progresso por destinatário e deduplicação de IDs no navegador. Limite de interface/histórico recente: 100 mensagens no público e janela recente no admin. Auditoria pode ser paginada pela API.

## Terraform e publicação

Ordem: **DynamoDB → sorteios → sorteios_fanout → frontend**. O script atual foi adaptado para descobrir ambos os módulos, passar outputs WS ao worker e publicar novas rotas no estágio REST existente. Selecionar um módulo de sorteio inclui sua dependência; mudança no domínio principal força rebuild do worker. Falha de dependência impede publicar o worker/frontend, inclusive com continue-on-error. Selecionar outras Lambdas adia o frontend se o backend de sorteio ainda estiver pendente.

Cada recurso tem um único proprietário: tabela no estado DynamoDB, gateway REST continua no módulo existente, novas rotas/WS/filas no módulo sorteios e worker/mappings no módulo sorteios_fanout. Não há nova definição da API REST ou do estágio REST prod.

Conferir `allowed_origins` em `back/sorteios/infra/variables.tf` ao mudar os endereços do site. A publicação inclui domínio mundocolorestore com/sem www, CloudFront atual e localhost3487. O connect rejeita origens fora da lista. Se já existir `/admin` na API por configuração externa em outro ambiente, informar admin_parent_id para reutilizar esse recurso.

Variáveis: JWT_SECRET via mecanismo sensível já existente do script, TABLE_NAME, ALLOWED_ORIGINS, WEBSOCKET_URL, WS_MANAGEMENT_ENDPOINT e JOBS_QUEUE_URL. Worker consome API ID, management endpoint e stage por outputs/variáveis, além das filas/tabela por data sources. Nenhum token de visitante é incluído em URL de compartilhamento ou log. Não ativar logs de request/query completos: tickets de conexão trafegam temporariamente em query string.

Revisar Terraform plan antes de aplicar, sem replacement/destroy de recursos existentes. Módulos possuem provider AWS5.100 no lock e usam sa-east-1 com trava da conta. Reserved concurrency é opcional (-1), pois reservas retiram capacidade do pool da conta; só definir após medir checkout e cotas. Logs das Lambdas têm retenção14; o módulo não altera a configuração global de logging do API Gateway. Não foi configurado WAF nem limite de gasto garantido.

Somente quando for autorizada publicação, a simulação do fluxo existente pode ser chamada por:

```powershell
python back/deploy_lambdas.py --dry-run --lambda sorteios
```

Esse dry-run usa o mecanismo local de configuração do projeto. Na primeira publicação, o `.bat` executou as quatro etapas e ambos os módulos chegaram a version_update 1.0.0, com frontend 1.2.19 e DynamoDB 1.0.3. A invalidação de CloudFront foi concluída.

## Verificação e limites

Testes locais: Go para concorrência/idempotência, pré-definição/não repetição, DTO privado, leases/deduplicação, tickets, auth/role, chat silencioso/rate limit e IP. Angular possui testes isolados de credenciais e lifecycle, via `npm run test:raffle`; build de produção valida templates. Python valida dependências/publicação com chamadas externas mockadas. Terraform init local sem backend e validate verificam configuração, não existência/permissões remotas.

`load/event.js` prepara teste WS com até200 VUs e opt-in explícito, somente para evento isolado aprovado. Exige RAFFLE_LOAD_APPROVED=yes, RAFFLE_BASE_URL, RAFFLE_PUBLIC_ID, RAFFLE_ORIGIN; RAFFLE_VUS e RAFFLE_DURATION são opcionais. Não executado contra AWS. Testar presença, chat, queda/reconexão, mute/bans e entrega de resultados em homologação antes de liberar evento real.

Custos do plano são estimativas prévias, não medição desta implementação. Transações (inclusive heartbeat), agregado versionado, caches/resumo, leitura de autorização e rate limits alteram WRU/RRU e duração real; calibrar os valores na carga de homologação. A proposta permanece sem instâncias ou Lambda contínua e sem pollingHTTP3 em operação normal.

Mesmo sem evento, o mapping SQS pode realizar consultas gerenciadas à fila vazia; elas podem consumir requisições SQS e saldo compartilhado, sem manter uma Lambda executando. Dados/PITR/logs retidos também continuam contando. Não considerar custo ocioso absolutamente zero nem franquia garantida. Se for decidido desligar mappings entre eventos, reativar e validar consumo antes de abrir outro evento, considerando a retenção do Stream e jobs pendentes.

Rollback: desligar acesso público/pausar, restaurar artefatos/deployments compatíveis e desabilitar mappings se necessário. Não apagar tabela/ganhadores/auditoria; tabela tem prevent_destroy. Conexões, JWT e limitação por IP não provam identidade física nem atenção à tela. Primeiro vínculo entre pessoa e cadastro é administrativo; presença não determina elegibilidade.
