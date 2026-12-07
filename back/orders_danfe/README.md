# DANFE e pedidos manuais

Lambda Go `lb_mundocolore-orders-danfe`, autenticada pelo JWT do login existente.
Todas as rotas de dados verificam o administrador ativo em `mundocolore-role`.
Os pedidos do checkout e seus pagamentos não são alterados.

## Armazenamento

As três tabelas são criadas em `back/dynamoDB/manual.tf`, com cobrança sob demanda,
criptografia e recuperação pontual. Chaves `pk` e `sk` e índices esparsos `g1/g2/g3`:

- `mundocolore-danfe`: `NFE#{chave}/META` e `ITEM#{nItem}`. Índices por EAN
  comercial/tributável e combinação de coleção, roupa, tamanho e cor.
- `mundocolore-orders-manual`: `ORDER#{id}/META`, `IMPORT#{hash}` e
  `ITEM#{hash}#{linha}`. Índices por cliente e combinação de produto.
- `mundocolore-customers-manual`: `CLIENT#{id}/META`. Índices por listagem e nome
  normalizado. Nome não é identificador único; homônimos exigem escolha na prévia.

`internal/danfe/fields.json` é compartilhado pela API e pelo registro de dicionário
`DICTIONARY#NFE#4.00/META` no DynamoDB. Os nomes originais das tags são preservados.
O bucket privado `mundocolore-danfe-documents-{conta}` guarda XML original e PDF
opcional. Downloads exigem administrador e geram links válidos por cinco minutos.

## Rotas

| Método | Rota | Uso |
|---|---|---|
| POST | `/danfe/import-file` | Prévia/importação XML |
| GET | `/danfe` | Notas concluídas |
| GET | `/danfe/fields` | Dicionário |
| GET | `/danfe/{chave}` | Cabeçalho e itens |
| POST | `/danfe/{chave}/pdf` | Anexar PDF após importar XML |
| POST | `/danfe/{chave}/spread` | Atualizar o spread somente desta nota e dos itens vinculados |
| GET | `/danfe/{chave}/document?type=xml` | Download privado (`xml` ou `pdf`) |
| GET | `/danfe/ean/{ean}/orders` | Produtos e clientes que pediram a variante |
| POST | `/orders-manual` | Criar pedido com `name` e `collection_key` existente |
| GET | `/orders-manual` | Pedidos |
| GET | `/orders-manual/{id}` | Itens, vínculos e histórico |
| POST | `/orders-manual/{id}/import-file` | Prévia/importação CSV |
| GET | `/orders-manual/clients/{id}/orders` | Todos os itens do cliente |
| GET/POST | `/customers-manual` | Listar/criar clientes |
| GET/PATCH | `/customers-manual/{id}` | Consultar/editar cadastro |

As listagens e detalhes usam `limit` (1–100), `cursor` e retornam `next_cursor`.
Filtros: `brand`, `year`, `collection_key`, `order_id`; clientes aceitam `q` e
`status`; pedidos aceitam `q` para nome. Filtros são aplicados à página consultada:
uma página vazia com `next_cursor` ainda pode ter resultados nas páginas seguintes.

## Importação

Corpo JSON com `filename`, `content_base64`, `collection_key`, `order_id` opcional
no XML e `dry_run: true` para conferir sem gravar. Máximo de 2 MB, 5.000 linhas CSV
e 200 clientes diferentes por arquivo. As linhas são gravadas em lotes de 25.

CSV: `CÓD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE` (`VALOR` é opcional). UTF-8 ou Windows-1252, separador
`;`, vírgula ou tabulação. Valores monetários em centavos; cada linha é uma
unidade e repetições são mantidas. Colunas extras não vazias viram observações.
Erros retornam na prévia e impedem a gravação integral do arquivo.

Tamanho vazio, nulo (`null`, `nulo`, `none`) ou zero é convertido para `U`
(tamanho único). Letras dos demais tamanhos ficam em maiúsculas. Preço vazio ou
nulo é cadastrado como `0`, inclusive na prévia; textos monetários inválidos
continuam sendo rejeitados. A normalização do tamanho também é usada na relação
com `cProd`, preservando os campos fiscais originais do XML.
O marcador anterior `X` também é convertido para `U` ao importar.
Nos vínculos, tamanhos numéricos com zeros à esquerda são equivalentes (`01` e
`1`, por exemplo). O tamanho de exibição e as tags fiscais originais são mantidos.
Após atualizar uma base antiga, execute `tools/reindex_numeric_sizes.py` para
conferir os índices derivados e `--apply` para aplicar a correção revisada.

Clientes novos são rascunhos. A prévia retorna `client_candidates` por nome;
na confirmação envie `client_resolutions: {"NOME": "id-existente"}` ou `"new"`
para criar um homônimo. Sem candidatos, o rascunho é criado automaticamente.
Para concluir o cadastro: nome, telefone, logradouro, número, bairro, cidade e UF.

O hash do arquivo no pedido evita reenvios duplicados. Para uma nova compra
intencional com o mesmo arquivo, gere `import_nonce` e mantenha o mesmo valor nas
tentativas daquela operação. Falhas parciais ficam ocultas até a conclusão;
aguarde até dois minutos antes de repetir uma operação interrompida. As escolhas
de clientes são preservadas para a recuperação, sem sobrescrever cadastros editados.

O XML é validado como NF-e 4.00, preservando cabeçalho e todos os campos de `prod`.
Não é feita consulta à SEFAZ nem verificação criptográfica da assinatura. O PDF é
anexo para consulta; não há OCR nem captura automática de e-mail nesta versão.

A relação é calculada nas consultas, independentemente da ordem de importação:
coleção + segunda/terceira/quarta partes de `cProd`. Cores numéricas podem ser
equivalentes com zeros à esquerda; os valores originais são mantidos. Se houver
mais de um `cProd` candidato, o item fica pendente de vínculo. O EAN pode identificar
vários clientes; a API retorna todos, sem escolher uma pessoa automaticamente.

## Custo, venda e spread dos pedidos manuais

As prévias, os detalhes de notas/pedidos, os pedidos de um cliente e a busca por
EAN retornam `cost_price_cents`, `sale_price_cents`, `spread_percent` e
`price_source` (`danfe_xml`, `csv` ou `none`). `value`/`value_cents` preservam o
valor original do CSV, sem substituir o custo fiscal. Os preços são unitários.

O custo usa prioritariamente `prod/vUnCom`, inclusive quando explicitamente zero.
Se a tag estiver ausente/vazia, usa o `VALOR` do CSV; sem ambos, zero. O XML aceita
até dez casas decimais e é arredondado para centavos sem usar ponto flutuante.
A venda é `custo × (1 + spread/100)`, arredondada para centavos. Exemplo: custo
R$ 84,90 e spread de 30% resultam em R$ 110,37.

A importação grava os campos de preço como fotografia inicial. As consultas
resolvem os preços efetivos novamente: XML importado depois do CSV passa a ter
prioridade, e notas/pedidos antigos recebem as novas colunas sem migração.
A vinculação continua exigindo coleção e variante compatíveis e não resolve
produtos ambíguos. Havendo várias notas do mesmo produto, uma nota vinculada ao
pedido tem prioridade sobre uma nota da coleção; dentro desse escopo prevalece
a nota importada mais recentemente. `price_invoice_key` identifica a nota usada.

Cada XML novo guarda o spread vigente da coleção. No menu **Notas DANFE**, o botão
**Atualizar spread** permite informar outro percentual apenas para aquela nota ou
usar o spread atual da coleção. A API aceita `{"spread_percent": 30}` ou `{}` para
copiar o spread atual da coleção; zero é válido. O botão **Reprocessar** na coluna
**Ações** da listagem aplica diretamente o spread atual da coleção, recalcula os
valores de venda e recarrega os itens se a nota estiver aberta. Percentuais aceitam até duas
casas decimais, entre 0 e 10000%. A atualização registra usuário/data e usa revisão
para detectar alterações concorrentes. Anexar PDF usa a mesma revisão para não
perder a configuração do spread em operações simultâneas.

O spread é alterado no cabeçalho da nota; preços efetivos de todos os itens
vinculados são recalculados na próxima consulta, em todas as páginas, sem
reescrever unidades, conferências ou histórico de impressão. O XML original e
seus campos fiscais permanecem preservados. Os preços não são enviados ao QR público.

## Impressão, conferência e QR público

Os comprovantes completos aceitam três seleções: pedido inteiro (`all`), somente
unidades atualmente bipadas (`checked`) e últimas unidades bipadas (`latest`).
`POST /printing/verifications/{id}/receipts` recebe `request_id`, `mode` e `limit`
opcional. O limite positivo vale para `latest`; ausente ou maior que a quantidade
disponível seleciona todos os bipados. Sem bipados, a API retorna erro sem criar
tentativa de impressão. A ordenação usa `bipado_received_at` do servidor, com
fallback para `bipado_at` em dados antigos e desempate por ID. A seleção é congelada
em outro documento: novas bipagens/desfazimentos não mudam seus itens na impressão
ou reimpressão. Os relatórios não reservam nem marcam unidades como bipadas.

Parcelamento (`installments`) é um inteiro entre 1 e 360, com padrão 3. A nota
define o padrão dos pedidos vinculados; uma configuração por cliente/pedido tem
prioridade. Se várias notas forem aplicáveis, prevalece a nota vinculada ao pedido
e depois a mais recente. As rotas autenticadas de atualização são:

- `PATCH /danfe/{chave}/installments`: padrão da nota, sem substituir preferências
  específicas dos clientes/pedidos.
- `PATCH /orders-manual/{pedido}/clients/{cliente}/receipt-settings`: configuração
  daquele cliente no pedido. Retornada também nos itens de `ClientOrders`.
- `PATCH /printing/verifications/{id}/installments`: mesma configuração e o
  documento aberto, atualizados juntos com revisão e auditoria.

Os três comprovantes imprimem o total somente dos itens selecionados e o quadro
`VALOR PARCELA`. Os centavos excedentes são distribuídos nas primeiras parcelas,
preservando a soma exata: R$ 250,55 em 3 vezes = R$ 83,52 + R$ 83,52 + R$ 83,51.
O QR público continua sem preços nem parcelamento.

As rotas `/printing/*` exigem administrador ativo. `GET /public-orders/{token}` é
a única consulta anônima, com token aleatório de 256 bits e resposta sem dados
financeiros, endereço completo ou telefone. A página `/pedido-publico/{token}`
não envia o token para analytics e atualiza a conferência periodicamente.

- `POST /printing/verifications`: `request_id`, `ean`, `kind` (`label` ou `order`),
  `order_id` opcional. Cada intenção de busca usa um request_id novo. Tentativas
  de rede da mesma operação mantêm o request_id. Mesmo código pode exigir seleção.
- `POST /printing/verifications/{id}/selection`: `client_id`, `order_id` retornados
  como candidatos. Produz snapshot com todos os itens (incluindo páginas adicionais)
  do cliente naquele pedido. Para `kind: order`, guarda também o EAN e o valor de
  venda de cada unidade, usando a mesma prioridade de XML/CSV e spread dos pedidos.
  A resposta autenticada contém `items[].barcode`, `items[].sale_price_cents` e
  `total_sale_price_cents`. Nome é obrigatório; bairro pode ficar vazio.
- `PATCH /printing/verifications/{id}/neighborhood`: `neighborhood` (texto, inclusive
  vazio). Salva o bairro no cliente e no snapshot daquele QR, com auditoria, sem
  alterar os demais campos. Limpar o bairro de um cadastro completo o torna rascunho.
- `POST /printing/verifications/{id}/prints`: `request_id`, `transport` (`windows`,
  `usb`, `mock`), `device_id`, `reprint` e `item_id` para reimpressão. Reserva uma
  unidade não bipada. `allow_reprint: true` permite reutilizar uma unidade já bipada
  quando todas as unidades correspondentes já estiverem conferidas. Unidades
  pendentes/reservadas impedem esse reaproveitamento. A tentativa fica registrada
  como reimpressão e conserva a bipagem original. Reenvios idempotentes não reservam
  outra unidade. Documentos de etiqueta incluem `product` com código, tamanho e cor
  do item correspondente ao EAN; o preparo inclui a unidade realmente escolhida.
- `PATCH /printing/prints/{print_id}`: `status`, `printed_at` ISO 8601,
  `spooler_id` opcional. `sent_spooler`/`sent_device` confirmam uma unidade real.
  `simulated` e comprovante completo não alteram conferência. `uncertain` mantém
  reserva; resolução administrativa inclui `resolution_reason` e é auditada.
- `POST /printing/items/uncheck`: `order_id`, `item_id`, `reason` obrigatório.
  Não permite desfazer uma unidade reservada por outra tentativa.
- `GET /printing/verifications`: histórico paginado, `type` (`prints`, `events`
  ou vazio para buscas), `day` em America/Sao_Paulo, `ean`, `status`, `q`.
- `GET /printing/verifications/{id}`: resultado e documento da verificação.
- `POST /printing/verifications/{id}/revoke`: revoga o QR daquele documento.

`mundocolore-log` guarda verificações, tentativas, eventos, referências públicas
e snapshots separados por linha. O estado mutável `bipado` fica no item original
do pedido. Transações com revisões alteram reserva/conferência e auditoria juntas.
O QR mantém os itens do snapshot e consulta a conferência atual por BatchGet.
EAN e preço de venda dos pedidos completos ficam congelados na busca para manter
prévia e reimpressão consistentes. Snapshots antigos sem preços são completados a
partir das unidades originais na resposta autenticada. Etiquetas individuais e o
QR público continuam sem dados financeiros; a resposta pública usa uma lista
explícita de campos, mesmo quando o snapshot guarda valores de venda.
O timestamp do evento e o de recebimento são guardados separadamente. Não há
liberação automática de uma reserva cujo envio ficou incerto.

## Verificação e publicação

```powershell
cd back/orders_danfe
go test ./...
go vet ./...
cd ../../cadastrador/APP
.\.venv\Scripts\python -m unittest test_manual_import_panel
cd ../../site
npm run build -- --configuration production
npm run test:manual
cd ../back
python deploy_lambdas.py --dry-run --lambda orders_danfe
python deploy_lambdas.py --lambda orders_danfe
```

O deploy integrado cria as tabelas, compila a Lambda, aplica o Terraform,
republica o estágio `prod` do gateway e publica o frontend pendente. As versões
`version_update` só avançam após sucesso. O perfil continua sendo `mundocolore`,
na região `sa-east-1`, com trava para a conta existente.

Os testes usam os exemplos privados locais quando disponíveis. O CSV fornecido
tem 303 linhas, 58 nomes normalizados e cinco repetições, todas aceitas.
As oito linhas sem `VALOR` recebem `0`; a linha 284 sem `TAMANHO` recebe `U`.
A numeração inclui o cabeçalho do CSV. O arquivo original é mantido.

A suíte Angular do módulo usa uma entrada isolada porque os testes antigos de
guards e pipes já apresentam erros de tipagem incompatíveis com o modo estrito.
