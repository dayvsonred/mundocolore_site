$ErrorActionPreference = 'Stop'
Set-Location -LiteralPath $PSScriptRoot
$taskPython = Join-Path $PSScriptRoot '.venv\Scripts\python.exe'
if (-not (Test-Path -LiteralPath $taskPython)) { throw 'Crie .venv e instale requirements.txt primeiro.' }
& $taskPython -m pytest -q
if ($LASTEXITCODE -ne 0) { throw 'Testes falharam; build interrompido.' }
& $taskPython -m PyInstaller --noconfirm --clean --windowed --onedir --name ThermalPrinterDashboard --collect-all customtkinter --collect-all escpos --collect-all barcode --hidden-import win32print --hidden-import win32crypt --hidden-import usb.backend.libusb1 src/main.py
if ($LASTEXITCODE -ne 0) { throw 'Falha ao gerar executável.' }
Write-Host 'Executável: dist\ThermalPrinterDashboard\ThermalPrinterDashboard.exe. Distribua a pasta completa.'
