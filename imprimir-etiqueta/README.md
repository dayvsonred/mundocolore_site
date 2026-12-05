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
