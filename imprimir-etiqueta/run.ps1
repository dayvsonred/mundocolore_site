$ErrorActionPreference = 'Stop'
Set-Location -LiteralPath $PSScriptRoot
if (-not (Test-Path -LiteralPath '.venv\Scripts\python.exe')) {
    throw 'Crie o ambiente e instale as dependências conforme o README.'
}
& '.\.venv\Scripts\pythonw.exe' -m src.main
