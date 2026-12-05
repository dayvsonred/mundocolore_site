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

CSV: `CÓD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE`. UTF-8 ou Windows-1252, separador
`;`, vírgula ou tabulação. Valores monetários em centavos; cada linha é uma
unidade e repetições são mantidas. Colunas extras não vazias viram observações.
Erros retornam na prévia e impedem a gravação integral do arquivo.

Tamanho vazio, nulo (`null`, `nulo`, `none`) ou zero é convertido para `U`
(tamanho único). Letras dos demais tamanhos ficam em maiúsculas. Preço vazio ou
nulo é cadastrado como `0`, inclusive na prévia; textos monetários inválidos
continuam sendo rejeitados. A normalização do tamanho também é usada na relação
com `cProd`, preservando os campos fiscais originais do XML.
O marcador anterior `X` também é convertido para `U` ao importar.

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
