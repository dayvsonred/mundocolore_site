@echo off
setlocal
cd /d "%~dp0"
title Etiquetas - Mundo Colore

if exist ".venv\Scripts\python.exe" goto executar_python
if exist "dist\ThermalPrinterDashboard\ThermalPrinterDashboard.exe" goto executar_programa

echo O ambiente Python do projeto de etiquetas nao foi encontrado.
echo Para instalar, execute nesta pasta:
echo   python -m venv .venv
echo   .venv\Scripts\python.exe -m pip install -r requirements.txt
echo.
echo Consulte o README.md para mais detalhes.
pause
exit /b 1

:executar_python
".venv\Scripts\python.exe" -m src.main %*
set "ETIQUETAS_RESULT=%ERRORLEVEL%"
goto finalizar

:executar_programa
start "" /wait "dist\ThermalPrinterDashboard\ThermalPrinterDashboard.exe" %*
set "ETIQUETAS_RESULT=%ERRORLEVEL%"

:finalizar
if "%ETIQUETAS_RESULT%"=="0" exit /b 0
echo.
echo Nao foi possivel executar o projeto de etiquetas. Confira as mensagens acima.
pause
exit /b %ETIQUETAS_RESULT%
