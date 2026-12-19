# front_sorte_angular
Front sorteios Angular.

## Indicação no cadastro externo

Em `/cadastro-cliente-externo`, o campo opcional **Indicação** aceita o nome livre
de quem indicou a cliente, com até 200 caracteres. O envio usa `referral_name`,
remove espaços nas extremidades e mantém compatibilidade com formulários antigos.
A indicação aparece na conferência de preenchimentos externos e pode ser
incorporada ao cadastro manual pelos campos aprovados pela equipe. Também fica
disponível para consulta e edição no cadastro da cliente.

Publicar primeiro o backend `back/orders_danfe`, depois o frontend, pois a API
anterior rejeita campos desconhecidos. Não é necessária migração do DynamoDB.

## Pedidos manuais

Ao abrir um pedido em `/minha-conta/pedidos-manuais`, os filtros acima da tabela
consultam todos os itens pelo backend, com paginação. É possível combinar cliente,
roupa, cor, tamanho, conferência, intervalos de custo/venda e vínculo/código DANFE.
**Filtrar itens** aplica a busca; **Limpar filtros** restaura a listagem.

**Editar item** abre um modal para corrigir roupa, cor e tamanho de uma única
unidade, com motivo obrigatório. **Conferir alteração** mostra o antes/depois,
preços e DANFEs; **Confirmar alteração** salva. Cancelar preserva os dados.
Itens bipados ou com impressão reservada ficam bloqueados com uma explicação.
Após salvar, os filtros permanecem aplicados e o aplicativo de etiquetas precisa
de uma nova busca. Esta funcionalidade exige publicar também o backend
`back/orders_danfe`; não requer migração das tabelas existentes.

Validação: `npm run test:manual` e `npm run build` no frontend;
`go test ./...` em `back/orders_danfe`.

## Valor planilha nos pedidos de clientes manuais

Em `/minha-conta/clientes-manuais`, clique no nome ou em **Abrir** para consultar
os pedidos. A tabela mostra o custo original, o valor do CSV, **Valor planilha**,
spread e venda. A marcação muda a prévia; **Salvar alterações** persiste a escolha.
CSV vazio vale zero, inclusive se marcado para substituir um custo XML existente.

O checkbox do cabeçalho **Valor planilha** busca todos os itens dos filtros ativos, incluindo as
páginas ainda não carregadas. O salvamento usa lotes de até 90 itens por pedido,
com revisão e auditoria. Se um lote falhar, a tela informa a quantidade já salva
e mantém somente as escolhas restantes. Descarte/atualize para resolver conflitos.
Os filtros permitem pedido, roupa, cor, tamanho, bipados e selecionados em
**Valor planilha**; salve ou descarte a prévia antes de trocar os filtros.

**Exportar pedido** funciona ao abrir o cliente, sem exigir **Filtrar**. Por
padrão inclui todos os pedidos completos do cliente em um único arquivo,
separados por pedido, com totais e parcelamento próprios e total geral. Selecione
um pedido para exportar somente ele, ou escolha os filtros ativos. Os formatos
**XLS**, **CSV** e **PDF** mostram os dados do cliente, produtos e valores de venda;
não incluem custo, valor CSV, valor planilha ou spread. A exportação consulta
todos os itens diretamente no backend e usa os valores salvos.
XLS é BIFF8 com células numéricas e códigos preservados como texto; CSV é UTF-8
com BOM e separador `;`. O PDF usa o modelo de cupom do pedido completo, com
nome, bairro, descrição, roupa/cor/tamanho, código de barras, venda, total e
parcelamento, com continuação em páginas para pedidos longos.

A primeira coluna **Selecionar** marca unidades exclusivamente para exportação.
Ela é independente de **Valor planilha** e da conferência. A seleção permanece
ao filtrar/carregar páginas, com contador dos itens fora da lista carregada;
trocar ou fechar o cliente limpa a seleção. O checkbox do primeiro cabeçalho
marca/desmarca todos os itens dos filtros em todas as páginas. **Limpar seleção**
remove todas as marcações desse cliente.

Em **Exportar**, escolha **Itens selecionados do pedido** para gerar PDF, XLS ou
CSV somente dessas unidades. Não é necessário salvar essa seleção. Os preços
vêm do backend no momento da exportação; os subtotais são calculados somente
para os selecionados, mantendo a quantidade de parcelas original de cada pedido.
Uma seleção vazia impede a exportação. Se houver alterações pendentes de
**Valor planilha**, salve-as ou descarte-as antes de exportar.

O seletor **Modelo do PDF** oferece **Normal** (o cupom existente, preservado)
e **A4** (folha mais larga, tabela com linhas espaçadas, totais, parcelas e
cabeçalhos/numeração em páginas adicionais). Esse seletor só é usado para PDF.
O modelo A4 altera apenas a apresentação, compartilhando os dados e cálculos.

As bibliotecas de exportação são carregadas somente quando necessário.
Esta tela exige os novos endpoints da Lambda `orders_danfe`. No aplicativo de
etiquetas, **Atualizar valores do pedido** abre um novo documento com a base de
preço salva e mantém o cliente/pedido escolhido. A seleção temporária de unidades
e o modelo A4 são exclusivos da exportação no site; não alteram o aplicativo,
bipagens, reservas ou snapshots de impressão.

A lista de clientes permite combinar nome, telefone, bairro, cidade, UF e
situação. A busca aceita nomes sem acentos e telefone sem pontuação; os filtros
consideram todas as páginas. **Limpar filtros** restaura a lista, e **Carregar
mais registros** mantém os filtros aplicados mesmo ao editar os controles.

## Datas das parcelas

Em **Cadastro do cliente**, informe **Data início parcelamento** e, se desejar,
marque **Vencimento dia fixo**. A tela mostra uma prévia de três vencimentos;
**Salvar cliente** persiste a data individual. Sem dia fixo, os intervalos são de
30 dias corridos. Com dia fixo, os vencimentos seguem o mesmo dia mensal, usando
o último dia de meses menores e retornando ao dia original nos meses seguintes.

Na lista de **Pedidos manuais**, **Editar datas do parcelamento** abre o padrão
do grupo, com nome, marca, coleção e quantidade de clientes atingidos. Salvar o
padrão preserva datas individuais; marcar a aplicação aos clientes existentes
substitui as datas apenas nos vínculos daquele grupo. A aplicação usa lotes
versionados e informa falhas parciais. A quantidade de parcelas é preservada.

Cada pedido do cliente indica se usa ajuste específico, data individual, padrão
do grupo ou nenhuma data. **Usar data do cliente/padrão** remove o ajuste
específico. Salvar somente datas não altera os números de parcelas herdados.

PDF Normal, PDF A4, XLS e CSV incluem os vencimentos quando configurados. O
formato impresso é `1ª R$ 264,33  - 10/11/2026`. No A4, as parcelas ficam em uma
única coluna, uma abaixo da outra e alinhadas à esquerda. Sem datas, mantém o formato
anterior. Totais selecionados continuam limitados às unidades marcadas. Atualize
os documentos abertos no app de etiquetas após alterar as datas no site.

## Conferencias Manual

O menu administrativo **Conferencias Manual**, depois de **Notas DANFE**, abre
`/minha-conta/conferencias-manual`. A página consulta todas as páginas dos pedidos
antes de exibir os totais e começa filtrada em **Somente bipados**. Permite filtrar
pedido, cliente, roupa, cor, tamanho, conferência, uso do CSV, ajustes manuais e
intervalos de custo/venda. O rodapé soma todos os resultados dos filtros, não
somente as 100 peças da página visível. Lucro bruto = venda menos custo.

Tabela e modo planilha usam as mesmas células editáveis. É possível colar uma
coluna de custo/venda ou duas colunas a partir de custo, inclusive continuando
nas páginas seguintes. A colagem é validada por inteiro antes de aplicar. O botão
de restauração remove ambos os ajustes manuais e usa as regras atuais do pedido.
Se a venda continuar automática, editar o custo recalcula a venda; com “usar
valor planilha” ativo, a base da venda continua sendo o CSV, inclusive zero.

**Salvar conferência e pedidos** exige um motivo e atualiza também os preços
dos pedidos manuais. Registra as peças dos filtros ainda não conferidas e todas
as alterações locais, inclusive as ocultadas depois por outro filtro. O salvamento
usa lotes de até 40 unidades com versões e auditoria. Se um lote falhar, os lotes
já concluídos são informados e os demais ajustes continuam na tela. Conflitos
exigem recarregar; é possível exportar os ajustes para referência antes disso.
Bipagens e comprovantes históricos são preservados. Preços com impressão
pendente não podem ser alterados. A inclusão usa o fluxo existente de adicionar
peças reais a um cliente/pedido; novas unidades começam como não bipadas.

O Excel `.xlsx` e a cópia para Excel permitem todos os pedidos, os filtros ou os
selecionados, com totais do mesmo escopo. O arquivo tem fórmulas de lucro e totais,
valores monetários numéricos e uma aba de resumo; códigos permanecem texto.
Exportações com ajustes ainda não salvos são identificadas como rascunho.
“A receber” e “a pagar” não descontam pagamentos realizados ou despesas.

Publique a Lambda `orders_danfe` antes do frontend. Não é necessária nova tabela
ou índice DynamoDB. Verificação: `npm run test:manual` e
`npm run build -- --configuration production`.

## Deploy AWS

A infraestrutura Terraform foi movida para:
- `../infra/terraform`

Guia completo:
- `../infra/README.md`

Fluxo resumido:
1. Criar infraestrutura em `../infra/terraform` (S3 + CloudFront).
2. Gerar build Angular (`npm run build -- --configuration production`).
3. Rodar `terraform apply` em `../infra/terraform` para subir build no bucket S3.
4. Invalidar cache da CloudFront.
