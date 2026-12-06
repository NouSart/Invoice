$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $Root
Start-Process "http://127.0.0.1:8000"
& "$Root\.venv\Scripts\uvicorn.exe" app.main:app --host 127.0.0.1 --port 8000
