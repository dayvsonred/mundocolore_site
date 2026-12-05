@echo off
cd /d "%~dp0"
if exist "dist\ThermalPrinterDashboard\ThermalPrinterDashboard.exe" (
    start "" "dist\ThermalPrinterDashboard\ThermalPrinterDashboard.exe"
    exit /b 0
)
if not exist ".venv\Scripts\pythonw.exe" (
    echo Crie .venv e instale requirements.txt conforme o README.
    pause
    exit /b 1
)
start "" ".venv\Scripts\pythonw.exe" -m src.main
