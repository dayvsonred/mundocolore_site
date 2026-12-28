# Exportação completa e Cobranca Manual

Em **Pedidos manuais → Abrir**, os botões **Exportar XLS** e **Exportar CSV** ficam depois de **Carregar mais itens**. A exportação sempre busca todas as páginas do pedido e todas as clientes, independentemente dos filtros ou das linhas carregadas na tela.

- **Normal:** Cliente, Roupa, Cor, Tamanho, Conferência, Preço de custo, Valor de venda e DANFE.
- **Web planilha pagamento:** mantém as nove colunas do modelo existente, com uma linha por unidade de produto e parcela, reunindo todas as clientes do pedido.
- XLS usa SpreadsheetML (XML do Excel 2003), com células monetárias numéricas, datas e AutoFilter em cada aba. A implementação usa esse formato porque o gravador BIFF8 da biblioteca existente não grava AutoFilter. Dependendo da versão do Excel, pode aparecer um aviso sobre a extensão `.xls` e o conteúdo XML. Cada aba comporta até 65.535 linhas de dados; pedidos maiores são divididos em abas, com cabeçalhos repetidos, sem truncamento.
- CSV usa UTF-8 com BOM, separador `;`, valores monetários com vírgula e proteção de textos que poderiam ser interpretados como fórmulas.

## Cobrança

O menu administrativo **Cobranca Manual** abre `/minha-conta/cobranca-manual`. A rota usa `AdminGuard`; as consultas usam os endpoints existentes, que verificam administrador ativo no servidor.

Selecione um pedido, filtre as parcelas se necessário e marque as linhas. O checkbox do cabeçalho seleciona somente a página atual. A seleção permanece ao filtrar ou trocar de página, e é limpa ao trocar ou atualizar o pedido. Cada chave de seleção inclui pedido, cliente, unidade do produto e número da parcela, preservando unidades repetidas.

O filtro **Parcela** é um controle deslizante: a posição 0 corresponde a **Todas**, e as demais posições vão até a maior quantidade de parcelas do pedido. O valor escolhido aparece abaixo do controle. Clicar no nome de uma cliente na tabela preenche e focaliza o campo **Cliente**; use **Filtrar parcelas** para aplicar a busca.

O total soma o valor da parcela uma única vez por linha selecionada; não soma as colunas Custo e Valor Real entre si. O nome na saudação vem da última linha selecionada ainda marcada. Ao remover essa linha, volta para a seleção remanescente mais recente.

A mensagem agrupa as linhas por identidade da cliente, número da parcela e vencimento, mantendo clientes homônimas separadas. Cada cliente tem um bloco **Resumo da compra**, com parcelas em ordem numérica, listas de código/cor/tamanho e valor, e **Total a pagar**. A data reaparece quando muda entre os grupos. Quando várias clientes estão selecionadas, há também um **Total geral** ao final. A soma é feita em centavos; os exemplos de quatro itens (R$ 67,48) e de uma segunda parcela de R$ 11,36 (total R$ 78,84) estão cobertos por testes.

O checkbox **Incluir itens da compra na mensagem**, marcado por padrão, controla as listas de itens. Ao desmarcar, a mensagem mantém clientes, vencimentos, números das parcelas e totais. Marcar/desmarcar linhas, selecionar uma página, limpar a seleção e alterar o checkbox atualizam a prévia imediatamente, inclusive removendo blocos de clientes que perderam todas as linhas selecionadas. A preferência do checkbox permanece enquanto a página estiver aberta.

Informe a chave PIX/CNPJ, ajuste a mensagem base se desejar e use **Copiar mensagem**. As variáveis principais são `{{cliente}}`, `{{lembrete}}`, `{{resumo}}` e `{{pix}}`. `{{resumo}}` já inclui os totais por cliente e o total geral, quando aplicável. `{{total}}` insere apenas o valor somado de toda a seleção; `{{itens}}` é um alias de `{{resumo}}` para modelos personalizados. A mensagem padrão usa somente `{{resumo}}`, evitando totais duplicados.

Os vencimentos indicam **Hoje**, **Amanhã**, **Em N dias**, **Vencido há N dia(s)** ou **Sem vencimento definido**. O calendário relativo e a expressão “hoje vence” usam `America/Sao_Paulo`, com comparação de dias de calendário. Edições manuais da chave, telefone, mensagem base e seleção duram enquanto a página estiver aberta; os cadastros salvos e os registros de ações são persistentes.

A coluna Situação segue a planilha atual: `ABERTO` representa as parcelas previstas. Esta tela prepara mensagens; não registra recebimentos nem envia mensagens automaticamente.

## Chaves PIX, contatos e registros

**Chaves cadastradas** fica acima do input PIX/CNPJ. Selecionar uma chave preenche o input, que permanece editável. **Cadastrar chave PIX ou CNPJ** salva identificação, tipo e valor para os administradores da loja. Edições manuais do input atualizam a prévia e não alteram o cadastro. O histórico captura a chave efetivamente usada na mensagem.

**Contato WhatsApp** fica antes da região PIX. O telefone do cadastro da cliente é reaproveitado; com várias clientes ou contatos, um select oferece nome, identificação e número. Um telefone editado é preservado enquanto a cliente destinatária permanecer selecionada. **Cadastrar contato WhatsApp** permite escolher a cliente e salvar um contato adicional, sem substituir o telefone principal. Contatos de clientes unificadas continuam disponíveis na destinatária da unificação.

O botão **WhatsApp**, ao lado de **Copiar mensagem**, abre `https://wa.me/{telefone}?text={mensagem codificada}` em nova aba. Usa o número atual do campo e a mensagem exata da prévia. Números brasileiros com 10/11 dígitos recebem o DDI 55; números internacionais podem ser informados com `+` ou `00`. O envio final é feito no WhatsApp. Selecionar parcelas de várias clientes mantém um único destinatário: o telefone escolhido.

As colunas **Enviado / registro** e **Data/hora do registro** mostram a última ação concluída por unidade de produto e parcela, com origem **Copiar mensagem** ou **Link WhatsApp**. O horário vem do servidor e é exibido em Brasília. O registro é da cópia ou do acionamento do link, e não comprova envio, leitura ou entrega. O histórico preserva data, administrador, mensagem, PIX, telefone, itens, parcelas, valores e vencimentos da ação. A mensagem histórica pode ser consultada em **Histórico de ações de cobrança → Ver mensagem**.

Copiar só inicia o registro quando o clipboard confirma sucesso. Os botões capturam a seleção e a mensagem no momento do clique; alterações posteriores da tela não modificam o registro. A data só aparece na tabela após confirmação do backend. Falhas de rede deixam uma tentativa pendente com botão de repetição, usando o mesmo identificador e a mesma seleção. Rejeições de dados inválidos ou alterados orientam a atualizar o pedido. O histórico concluído permanece após recarregar a página.

No DynamoDB, `mundocolore-orders-manual` contém as configurações PIX (`BILLING#PIXKEYS`) e o índice das ações concluídas por pedido (`BILLING#ORDER#{id}`). `mundocolore-customers-manual` contém contatos em `CLIENT#{id}/WHATSAPP#{telefone}`. `mundocolore-log` guarda o cabeçalho, linhas e mensagem de cada ação em `BILLINGACTION#{request_id}`. As tabelas e índices existentes são reutilizados.

O backend verifica revisões, pertencimento dos itens e parcelas, distribuição de centavos de toda a cliente e vencimentos, sem confiar nos valores enviados pelo navegador. O registro avança em lotes de até 250 linhas de uma cliente por requisição, com checkpoint. O frontend continua automaticamente até `status=complete`. Linhas e trechos da mensagem são preparados em lotes; cabeçalho concluído e publicação no índice do pedido são gravados juntos em transação. Ações parciais ficam invisíveis na tabela e no histórico. Repetições do mesmo identificador retomam o checkpoint; outra mensagem ou administrador não pode reutilizá-lo. Limites explícitos: 20.000 linhas por ação, 1 MB de mensagem e 3 MB de corpo JSON. Nenhuma seleção é truncada.

## Implementação e validação

`ManualOrderCompleteService` lê as páginas até o fim, inclusive páginas vazias com cursor. No modelo de pagamento, carrega um documento completo por cliente e confere identidades e preços. Compara a revisão do pedido entre as páginas e ao final; em conflito ou falha, solicita nova consulta, sem emitir arquivo parcial. Trocar de pedido ou sair da tela cancela consultas pendentes.

As linhas de parcelas são expandidas sob demanda, mantendo a distribuição de centavos e o calendário que a API já fornece. Os testes incluem leitura paginada, cancelamento, revisões divergentes, arquivos com filtros, divisão em abas, seleção de várias clientes, checkbox de detalhamento, agrupamento por cliente/parcela/vencimento, totais e datas relativas nas viradas de mês/ano e em ano bissexto.

Validação local: `npm run test:manual -- --reporters=dots` e `npm run build -- --configuration production` em `site`; `go test ./...` e `go vet ./...` em `back/orders_danfe`.

Publicação: incrementar `site/version_local` e `back/orders_danfe/infra/version_local`, executar `back/Publicar atualizacoes.bat --dry-run`, conferir componentes pendentes e executar o mesmo `.bat` sem `--dry-run`. O script publica a Lambda antes do frontend e invalida o cache do CloudFront; `version_update` é atualizado pelo próprio deploy após sucesso. Não há novas tabelas, índices ou permissões para esta funcionalidade.
