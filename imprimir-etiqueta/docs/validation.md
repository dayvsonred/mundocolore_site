# Validação desta entrega

Executada em 03/12/2026, Windows 10 x64, Python 3.11.4, fuso America/Sao_Paulo.

- 30 testes pytest passaram, incluindo leitura independente dos códigos com zxing-cpp, conteúdo UTF-8 do QR, EAN13 com zeros à esquerda, CODE128, layout monocromático de 384 pixels, encoder raster/nativo, spooler com escrita parcial e falha, histórico e recuperação de interrupções.
- Fluxo `--smoke` do código-fonte gerou PNG e histórico sem equipamento.
- Interface aberta e inspecionada: dashboard, formulário/prévia, seleção/conexão do simulador, envio, histórico, configurações e falha simulada com indicador vermelho.
- Build PyInstaller concluído. O executável Windows executou `--smoke`, retornou código 0 e gerou PNG no diretório isolado `artifacts/packaged-smoke`.
- Descoberta real: fila `POS-58`, porta `USB001`, driver `POS-58 11.3.0.1`. Inventário PnP identificou suporte de impressão USB com VID `0416` e PID `5011`. A fila e o dispositivo PnP são apresentados separadamente, sem inferir associação não comprovada.
- Uma etiqueta em modo raster foi enviada à fila `POS-58` pelo caso de uso de produção. O Windows aceitou o documento RAW e retornou **Job ID 4**, registrado no histórico como `sent_spooler`.

**Saída física não confirmada.** Não houve observação do papel nem confirmação do operador. Aceite pelo spooler não comprova que o mecanismo imprimiu ou que os códigos são legíveis no papel. O modo nativo foi validado por testes de comandos, sem teste físico. O transporte USB direto não foi validado no equipamento: este ambiente não tem backend libusb; o driver convencional foi preservado.

Para concluir o aceite físico: confira a etiqueta de teste no equipamento, o nome/sobrenome, os seis separadores, o identificador, EAN13 e QR com leitor/celular, a data e as duas linhas do UUID. Use `raster` como referência; se o aparelho não imprimiu, verifique a fila e o equipamento antes de reenviar.
