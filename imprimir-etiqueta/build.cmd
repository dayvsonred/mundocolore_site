@echo off
setlocal
cd /d "%~dp0"
if not exist ".venv\Scripts\python.exe" (
    echo Crie .venv e instale requirements.txt conforme o README.
    exit /b 1
)
".venv\Scripts\python.exe" -m pytest -q
if errorlevel 1 exit /b 1
".venv\Scripts\python.exe" -m PyInstaller --noconfirm --clean --windowed --onedir --name ThermalPrinterDashboard --collect-all customtkinter --collect-all escpos --collect-all barcode --hidden-import win32print --hidden-import win32crypt --hidden-import usb.backend.libusb1 src/main.py
if errorlevel 1 exit /b 1
echo Executavel: dist\ThermalPrinterDashboard\ThermalPrinterDashboard.exe
echo Distribua a pasta completa, incluindo _internal.
