# Thermal Printer Dashboard

Aplicação desktop Windows para etiquetas em impressora ESC/POS de 58 mm e 384 dots, com CustomTkinter, prévia real, envio RAW via Windows Print Spooler, histórico SQLite e simulador.

## Instalar e executar

Recomendado: Windows 10/11, Python 3.12 ou superior com Tcl/Tk. Também compatível e testado neste ambiente com Python 3.11. Nenhum QZ Tray é necessário. No PowerShell, dentro da pasta do projeto:

```powershell
python -m venv .venv
.\.venv\Scripts\python.exe -m pip install -r requirements.txt
.\.venv\Scripts\python.exe -m src.main
```

Após instalar, dê dois cliques em **Abrir Etiquetas.bat** para iniciar o código atual
com o ambiente `.venv` do projeto. O atalho funciona mesmo quando iniciado de outra
pasta. Se o ambiente não existir, ele usa o executável de `dist`, quando disponível;
caso contrário, mostra as instruções de instalação. Erros ficam visíveis na janela.

Para verificar o atalho sem interface nem impressão física, execute
`& ".\Abrir Etiquetas.bat" --smoke` no PowerShell. `run.cmd`, o executável em
`dist\ThermalPrinterDashboard\ThermalPrinterDashboard.exe` e `run.ps1` também
continuam disponíveis. O projeto não exige ativar o ambiente virtual nem alterar
a política de execução do Windows.

## Integração Mundo Colore

A página inicial **Mundo Colore** usa o mesmo login administrativo do site.
**Manter conectado** salva token e credenciais com DPAPI, protegidos pelo usuário
do Windows, em `mundocolore-auth.bin` no diretório de dados do aplicativo.
**Sair / trocar usuário** remove esse arquivo. Uma sessão expirada pode ser
autenticada novamente com as credenciais protegidas. Não existe segredo no código.

Digite ou leia o código de barras e pressione Enter para buscar o documento do modo
selecionado (etiqueta quando não houver modo automático). **Buscar pedido completo** prepara o comprovante com todos os itens do cliente no
pedido selecionado. Se houver mais de um cliente/pedido, escolha a opção correta.
Preencha o nome no cadastro de clientes manuais antes de emitir a etiqueta.
O bairro é opcional: quando não cadastrado, sua linha é impressa vazia.

**Buscar automaticamente** espera 4 segundos sem digitação e exige mais de 6
caracteres. Cada novo caractere reinicia a espera. O código localizado aparece
abaixo do campo; respostas de códigos anteriores são descartadas quando o campo muda.
As opções **Imprimir etiqueta automaticamente** e **Imprimir pedido completo
automaticamente** são exclusivas: marcar uma desmarca a outra. Ambas podem ficar
desmarcadas para imprimir manualmente. As preferências ficam salvas neste computador.
A impressão automática usa a impressora conectada depois de resolver a seleção.
Todas as opções ficam acima de **Buscar etiqueta** e **Buscar pedido completo**.
**Reimprimir bipada** permite imprimir novamente uma unidade já conferida quando
todas as correspondentes já estiverem bipadas. Unidades pendentes são priorizadas;
reservas em andamento não são contornadas. A preferência também fica salva.
O modo online imprime em raster com nomes completos, código informado e QR público.
A etiqueta individual continua sem valores. No **pedido completo**, cada unidade
mostra descrição, roupa/cor/tamanho, uma linha em branco, o código de barras em
texto, outra linha em branco e apenas o valor de venda (por exemplo `R$ 47,50`).
Depois de todos os itens, imprime **VALOR TOTAL** e a soma dos valores de venda,
antes do QR. Os valores usam centavos inteiros e formatação brasileira.
O comprovante é numerado, tem altura variável e não marca produtos.
Quando um item não possui EAN vinculado, aparece `Código de barras não informado`.
Preço ausente ou total divergente impede a impressão; faça uma nova busca.
Preços e EANs vêm do snapshot autenticado do backend. Alterar spread depois de uma
busca não modifica aquela prévia/reimpressão; busque o pedido novamente para usar
o novo preço. O QR público continua sem valores, custo ou spread.

Após selecionar o cliente e pedido, **Imprimir bipados** emite só as unidades
atualmente conferidas. **Imprimir bipados últimos** usa o campo de quantidade:
`5` imprime as 5 últimas confirmações; vazio ou acima do total disponível imprime
todos os bipados. Zero, negativos e decimais são rejeitados. Sem bipados, nada é
enviado à impressora. O pedido completo continua incluindo todas as peças.
A seleção, os preços e a ordem dos itens são fixados antes do envio. Esses
relatórios não marcam novas peças nem alteram a conferência existente.

**Parcelamento** e seu botão **Atualizar** salvam a preferência daquele cliente no
pedido e atualizam o documento aberto. O padrão da nota XML pode ser configurado
em **Notas DANFE** no site; uma preferência específica do cliente/pedido tem
prioridade. Sem configuração são 3 parcelas (inteiros de 1 a 360).
Confirme a edição pelo botão Atualizar antes de imprimir. Após `VALOR TOTAL`, os
três relatórios imprimem `VALOR PARCELA` com uma linha por parcela. A distribuição
é em centavos, sem diferença no total: R$ 250,55 em 3 vezes resulta em
`1X R$ 83,52`, `2X R$ 83,52` e `3X R$ 83,51`.

A seção **Configuração da impressão** permite ajustar cliente, bairro e nome do
pedido, com atualização da prévia. O botão **Atualizar** ao lado de bairro salva
esse campo no cadastro e no documento daquele QR. Os demais ajustes valem para o
papel e o histórico local. Na etiqueta, depois do bairro, aparecem o código da
roupa, o tamanho e a cor do produto localizado pelo EAN, sem preço.
Código de barras, QR e identificação da conferência vêm do pedido selecionado.
Depois de um envio confirmado pelo transporte ou simulado, **Reimprimir com os
campos atuais** envia a mesma unidade com as edições e nova data de impressão.

Cada impressão individual real reserva e confirma uma unidade. Repetições do CSV
continuam unidades separadas. O simulador registra `simulated` e não marca `bipado`.
O histórico online deve ser reimpresso pelo fluxo autenticado; reimpressões não
conferem outra unidade. O backend registra busca, seleção, preparo e resultado.

O SQLite conserva resultados pendentes de sincronização. O botão **Sincronizar
confirmações pendentes** e a entrada na sessão reenviam somente resultados, sem
repetir a impressão. Uma interrupção durante o envio vira `uncertain`; confira o
spooler/equipamento e resolva a tentativa em **Verificações e impressões** no site.
Reservas incertas não são liberadas automaticamente. O aceite pelo spooler não
é confirmação de saída física do papel.

API alternativa: variável `MUNDOCOLORE_API_URL`. As credenciais locais são ignoradas
pelo Git. O QR não exige login e apresenta apenas nome, bairro, pedido, itens e
estado atual de conferência; links podem ser revogados pelo administrador.

## Configurar a impressora física

1. Conecte a 58-LL/ZOSMLVR à USB, ligue e coloque papel térmico de 58 mm na posição correta.
2. Instale o driver fornecido pelo fabricante/distribuidor. Confirme em **Configurações do Windows → Impressoras e scanners** a fila e sua porta USB (por exemplo `USB001`). O nome pode ser `POS-58`; não depende do nome comercial.
3. Abra **Impressoras → Buscar impressoras**. Selecione a fila do equipamento com o transporte `windows`, verifique nome/porta/driver e clique em **Conectar**. Filas PDF, XPS, Fax e OneNote não são destinos ESC/POS.
4. Use **Testar comunicação** para verificar acesso à fila sem imprimir. O teste não confirma que papel/cabo ou mecanismo estejam respondendo: o driver pode informar status desatualizado.
5. Em **Configurações**, mantenha `raster` para aproximar a impressão da prévia. Preencha o formulário ou use **Gerar dados de teste** e clique em **Imprimir etiqueta personalizada**. **Imprimir etiqueta de teste** substitui o formulário pelo exemplo inicial com nova data e UUID v4 antes de enviá-lo.
6. Confira fisicamente texto, separadores, UUID completo e leitura dos códigos. A aplicação informa **Enviado ao spooler**, com Job ID no histórico, e não afirma conclusão física.

O envio RAW não abre a caixa de impressão do Windows e ignora formatação do driver. Configure o dispositivo para ESC/POS, 384 dots e página 16/WPC1252. Se houver caracteres incorretos, teste `raster`. Se houver bytes impressos literalmente ou folhas em branco, confirme o driver/fila e a compatibilidade ESC/POS. Se o trabalho ficar preso, verifique a fila do Windows, cabo, alimentação, tampa e papel antes de reimprimir.

## Usar sem equipamento

1. Abra **Impressoras**, selecione **Simulador · 58 mm** e clique em **Conectar**. O indicador amarelo mostra **Modo de simulação**.
2. Preencha e imprima. O histórico registra **Simulado** e mostra o caminho do PNG.
3. Para testar falhas, marque **Simular falha na próxima impressão pelo MockPrinter** em **Configurações** e envie outra etiqueta. A opção é consumida por uma solicitação; o histórico registra o erro.

Também há um teste completo sem GUI nem equipamento:

```powershell
.\.venv\Scripts\python.exe -m src.main --smoke
```

## Formulário e prévia

- Nome e sobrenome: até 10 caracteres cada; bairro: até 20. Identificador: exatamente 10, incluindo letras, números e símbolos imprimíveis Windows-1252.
- EAN13 exige 13 dígitos e verificador válido. O exemplo `7891234567895` é válido. CODE128 é a alternativa numérica de até 20 dígitos. Zeros à esquerda são preservados.
- QR configurável, até 500 bytes UTF-8; vazio usa o UUID. Novos exemplos geram UUID v4. O UUID fixo da referência aparece somente no formulário inicial.
- Data/hora locais automáticas, atualizadas ao enviar uma nova impressão. A prévia utiliza os valores efetivamente enviados. Reimpressões preservam a data e o UUID originais.
- Zoom altera apenas a visualização. **Exportar PNG** salva sempre 384 pixels, sem cabeçalhos, com códigos reais e altura dinâmica.
- A janela tem rolagem para acomodar formulários e etiquetas longas. Nenhum comando de corte automático é enviado.

## Histórico, logs e configurações

Histórico tem filtros por status e busca por UUID, data ISO (`2026-12-03`) ou impressora, mostrando até 500 solicitações por consulta. Selecione uma linha para detalhes e reimpressão na conexão atual. Cada envio tem ID próprio. Os status distinguem processamento, simulação, spooler, USB, erro e interrupção.

Por padrão, banco, logs rotativos e PNGs simulados ficam em `%LOCALAPPDATA%\ThermalPrinterDashboard`. A seleção padrão pertence ao aplicativo e não altera a impressora padrão do Windows. A conexão é manual a cada abertura. Para testes isolados, defina outro diretório antes de iniciar:

```powershell
$env:THERMAL_DASHBOARD_DATA = Join-Path $PWD 'artifacts\test-data'
.\.venv\Scripts\python.exe -m src.main --smoke
```

O banco contém o conteúdo necessário para reimprimir; logs não contêm nomes, bairro, códigos ou conteúdo do QR. Consulte [arquitetura e estratégias](docs/architecture.md) para detalhes de USB direto, limitações do modo nativo e preparação da API local futura. Bluetooth e servidor FastAPI não estão habilitados nesta etapa.

## Atualizar valores salvos no site

Após marcar/desmarcar **Valor planilha** e salvar em **Clientes manuais**, use
**Atualizar valores do pedido** no painel Mundo Colore. A ação busca um documento
novo com os preços calculados pelo backend e mantém o cliente e o pedido
selecionados; ela não imprime automaticamente. Confira a prévia e imprima o
pedido completo. Se a seleção não estiver mais disponível para o código, o app
pede uma nova busca em vez de selecionar outro cliente.

O documento usa `sale_price_cents` da API, inclusive quando o valor escolhido da
planilha é zero. Comprovantes preparados antes de uma alteração de preço exigem
nova busca para uma nova impressão; documentos e tentativas históricos são
preservados. O recurso exige o backend `orders_danfe` atualizado.

## Vencimentos nas parcelas

Pedidos completos, bipados e últimos bipados exibem as datas de vencimento
recebidas em `installment_schedule` da API, por exemplo
`1ª R$264,33  - 10/11/2026`. O app valida os valores inteiros das parcelas e as
datas antes de imprimir. O calendário é calculado pelo backend; documentos
antigos ou sem datas mantêm a apresentação anterior. Após salvar datas no site,
use **Atualizar valores do pedido** e confira a nova prévia. Snapshots históricos
mantêm suas datas originais. Distribuições em executável precisam ser geradas
novamente com os fontes atualizados.

## Testar e gerar executável

```powershell
.\.venv\Scripts\python.exe -m pytest -q
```

Para gerar a distribuição Windows com PyInstaller, use `build.cmd`, inclusive em máquinas com scripts PowerShell desabilitados:

```powershell
.\build.cmd
```

O build executa os testes antes de empacotar. `build.ps1` é a alternativa para ambientes que permitem scripts PowerShell. Distribua a pasta inteira `dist\ThermalPrinterDashboard`, incluindo `_internal`; o `.exe` isolado não é suficiente. O executável deve ser construído no Windows da arquitetura de destino e não instala o driver da impressora.

Para incluir os testes opcionais de leitura independente de QR e código de barras, instale também `requirements-dev.txt` antes de executar pytest.

Os testes cobrem limites, UUID, EAN13, zeros à esquerda, CODE128, QR, layout, largura, bits raster, comandos ESC/POS, falhas, escrita parcial RAW, fechamento/aborto de handles, histórico, reimpressão e recuperação de solicitações interrompidas. Testes automatizados e aceite do spooler não comprovam impressão física; essa validação depende da etiqueta saída no equipamento.
