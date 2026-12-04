@echo off
setlocal
cd /d "%~dp0"
title Publicar atualizacoes - Mundo Colore
set "DEPLOY_PYTHON="
set "DEPLOY_PYTHON_ARGS="
if exist ".venv\Scripts\python.exe" set "DEPLOY_PYTHON=%~dp0.venv\Scripts\python.exe"
if not defined DEPLOY_PYTHON if exist "..\cadastrador\APP\.venv\Scripts\python.exe" set "DEPLOY_PYTHON=%~dp0..\cadastrador\APP\.venv\Scripts\python.exe"
if defined DEPLOY_PYTHON goto executar
where py >nul 2>nul
if not errorlevel 1 (
    set "DEPLOY_PYTHON=py"
    set "DEPLOY_PYTHON_ARGS=-3"
    goto executar
)
where python >nul 2>nul
if not errorlevel 1 (
    set "DEPLOY_PYTHON=python"
    goto executar
)
echo Python nao foi encontrado. Instale o Python 3.10 ou superior.
pause
exit /b 1

:executar
echo Executando deploy_lambdas.py. Acompanhe o resultado nesta janela.
echo O script publica todos os componentes com versao local pendente.
echo.
"%DEPLOY_PYTHON%" %DEPLOY_PYTHON_ARGS% -u "%~dp0deploy_lambdas.py" %*
set "DEPLOY_RESULT=%ERRORLEVEL%"
echo.
if "%DEPLOY_RESULT%"=="0" (
    echo Operacao concluida com sucesso.
) else (
    echo A operacao terminou com erro. Confira as mensagens acima.
)
pause
exit /b %DEPLOY_RESULT%
