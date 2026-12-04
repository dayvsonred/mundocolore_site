@echo off
setlocal
cd /d "%~dp0"
if exist "APP\.venv\Scripts\pythonw.exe" (
    start "" "APP\.venv\Scripts\pythonw.exe" "APP\abrir_cadastrador.pyw"
    exit /b 0
)
if exist ".venv\Scripts\pythonw.exe" (
    start "" ".venv\Scripts\pythonw.exe" "APP\abrir_cadastrador.pyw"
    exit /b 0
)
echo O ambiente Python do cadastrador nao foi encontrado.
echo Consulte a instalacao em APP\README.md.
pause
exit /b 1
