# Arquitetura e comunicação

`domain` define etiqueta, validações, recibos, exceções e `PrinterInterface`, sem GUI ou APIs Windows. `application` recebe dependências por construtor: renderer, encoder, persistência e transporte. `PrintRequest` é o contrato de entrada; `PrintLabel.execute` é o caso de uso reutilizável por um adaptador futuro. `infrastructure` implementa descoberta, estratégias, SQLite e logs. `presentation` contém componentes, controller e telas CustomTkinter. `src/main.py` é a composição das dependências.

O controller escolhe a estratégia via `PrinterFactory`. Um único worker serializa descoberta, conexão e envio. A interface envia snapshots imutáveis ao worker e recebe resultados por `queue.Queue`; somente a thread principal altera widgets. Não há repetição automática de um envio com erro. Fechar a janela aguarda o trabalho corrente. Uma interrupção do processo deixa a solicitação como `interrupted` na próxima inicialização: verifique a fila antes de repetir.

## Estratégias

| Estratégia | Implementação e confirmação |
|---|---|
| WindowsRawPrinter | Abre a fila instalada, verifica status informado pelo driver, inicia documento RAW, escreve todos os bytes, encerra página/documento e fecha handles. Em falha tenta abortar. Retorna `sent_spooler` com Job ID, sem prometer saída física. |
| UsbEscPosPrinter | Localiza novamente dispositivo por VID/PID e bus/endereço descobertos; verifica configuração/interface de classe 7 e endpoint BULK OUT. Não troca configuração nem desanexa drivers. Envio em blocos com timeout. Retorna `sent_device`, sem prometer saída física. |
| MockPrinter | Conexão local, geração de PNG por solicitação, falha configurável e status `simulated`. Nenhum byte é enviado a equipamento. |
| BluetoothPrinter | Contrato reservado; retorna erro explícito. Transporte não implementado nesta etapa. |

## Drivers e descoberta USB

O inventário PnP lê IDs reais via WMI sem driver adicional; endpoints USB são descobertos separadamente via PyUSB. Um dispositivo no inventário não implica acesso USB direto. VID/PID não são inferidos para uma fila apenas porque há uma única impressora USB. Bus/endereço são voláteis: busque novamente após reconectar.

PyUSB precisa de backend libusb instalado e de driver compatível. No Windows, converter a interface para WinUSB/libusbK pode impedir o uso pelo driver de impressão convencional. A aplicação **não instala ou troca drivers**, não utiliza IDs/endpoints fixos e não faz fallback silencioso. Prefira Windows RAW. Para testar USB direto, use ambiente/dispositivo dedicado, anote o driver original e restaure-o antes de voltar ao spooler. Um driver WinUSB isoladamente não garante descoberta por PyUSB sem libusb.

## Renderização

EAN-13 valida todos os 13 dígitos antes de chamar python-barcode, que poderia corrigir o verificador silenciosamente. CODE128 aceita até 20 dígitos; strings preservam zeros. Módulos são desenhados em escala inteira com quiet zones; QR usa correção M e borda de quatro módulos. O PNG é monocromático de 384 pixels, com altura dinâmica, margens reduzidas e UUID em duas linhas. Não contém títulos de campos.

Raster é o padrão: envia exatamente a imagem da prévia por `GS v 0`, em bandas de 128 linhas. O modo `native` usa texto Windows-1252 (`ESC t 16`), tamanhos e negrito nativos, EAN13/CODE128 por `GS k` e QR nativo de python-escpos. CODE128 utiliza pares numéricos no conjunto C e troca para B no último dígito ímpar para caber em 384 dots. Separadores são linhas raster; o número é impresso separadamente abaixo das barras. Fontes e espaçamentos nativos podem variar do PNG. Alguns firmwares de clones suportam somente parte do ESC/POS; validar cada modo no aparelho é necessário. Nenhum modo envia corte ou abertura de gaveta.

Referências técnicas consultadas: [WritePrinter/pywin32](https://timgolden.me.uk/pywin32-docs/win32print__WritePrinter_meth.html), [comandos ESC/POS Epson](https://download4.epson.biz/sec_pubs/pos/reference_en/escpos/commands.html), [python-escpos](https://python-escpos.readthedocs.io/en/latest/user/usage.html), [CustomTkinter](https://customtkinter.tomschimansky.com/documentation/).

## Persistência e privacidade

SQLite usa conexões curtas por operação e transações. O histórico guarda o snapshot da etiqueta porque a reimpressão deve reconstruir o conteúdo original; nomes e bairro existem no banco local, não nos logs. Não há criptografia da base nesta etapa. Logs rotativos guardam apenas ID da solicitação, status e classe de exceção. Erros internos são resumidos antes da persistência para não vazar dados pessoais. Não há telemetria nem transmissão web.

## API REST futura (não ativada)

Não há servidor ou porta aberta nesta versão. Um adaptador FastAPI poderá construir `Label` e `PrintRequest`, validar no domínio e chamar o mesmo caso de uso em uma fila serializada. O controller atual é de desktop; um futuro gerenciador de transportes compartilhado deve garantir exclusão mútua para chamadas simultâneas.

Rotas previstas: `GET /api/v1/health`, `GET /api/v1/printers`, `GET /api/v1/printers/status`, `POST /api/v1/printers/connect`, `POST /api/v1/print/label`, `POST /api/v1/print/test`.

Antes de habilitar: bind apenas em `127.0.0.1`, token forte provisionado fora do código, validação explícita de Host e Origin, allowlist restrita de origens, CORS fechado por padrão, limite de tamanho/taxa, idempotência por solicitação e nenhum segredo em URL/log. Retornar aceite e ID da solicitação (HTTP 202), mantendo a distinção entre aceitação, spooler e impressão física. O UUID identifica a etiqueta; uma reimpressão autorizada tem novo ID de solicitação e mesmo UUID.
