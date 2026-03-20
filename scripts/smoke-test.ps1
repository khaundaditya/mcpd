# MCP E2E Smoke Test
# Usage: powershell -File scripts/smoke-test.ps1
# Requires: mcpd running on localhost:8080 (go run ./cmd/mcpd)

$base = "http://localhost:8080"
$ErrorActionPreference = "Stop"

Write-Host "`n=== MCP Smoke Test ===" -ForegroundColor Cyan

# 1. Health check
Write-Host "`n[1] Health check..." -ForegroundColor Yellow
$health = Invoke-RestMethod "$base/healthz"
if ($health.status -ne "ok") { throw "healthz failed" }
Write-Host "    PASS: $($health.status)" -ForegroundColor Green

# 2. Readiness check
Write-Host "`n[2] Readiness check..." -ForegroundColor Yellow
$ready = Invoke-RestMethod "$base/readyz"
if ($ready.status -ne "ready") { throw "readyz failed" }
Write-Host "    PASS: $($ready.status)" -ForegroundColor Green

# 3. Initialize and capture session ID
Write-Host "`n[3] Initialize (capture session)..." -ForegroundColor Yellow
$initBody = '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"smoke-test","version":"1.0"}}}'
$initRaw = Invoke-WebRequest "$base/mcp" -Method POST -ContentType "application/json" -Body $initBody -UseBasicParsing
$initResp = $initRaw.Content | ConvertFrom-Json
if ($initResp.result.protocolVersion -ne "2025-03-26") { throw "version negotiation failed" }
if ($initResp.result.serverInfo.name -ne "mcpd") { throw "server name mismatch" }
$sid = "$($initRaw.Headers['Mcp-Session-Id'])"
if (-not $sid) { throw "Mcp-Session-Id header missing" }
Write-Host "    PASS: protocol=$($initResp.result.protocolVersion), server=$($initResp.result.serverInfo.name), session=$sid" -ForegroundColor Green

# 4. tools/list on same session
Write-Host "`n[4] tools/list (session reuse)..." -ForegroundColor Yellow
$listBody = '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
$listRaw = Invoke-WebRequest "$base/mcp" -Method POST -ContentType "application/json" -Body $listBody -Headers @{"Mcp-Session-Id"=$sid} -UseBasicParsing
$listResp = $listRaw.Content | ConvertFrom-Json
if (-not $listResp.result.tools) { throw "tools/list returned no tools" }
$toolNames = ($listResp.result.tools | ForEach-Object { $_.name }) -join ", "
Write-Host "    PASS: tools=[$toolNames]" -ForegroundColor Green

# 5. tools/call echo on same session
Write-Host "`n[5] tools/call echo (session reuse)..." -ForegroundColor Yellow
$callBody = '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"message":"hello from smoke test"}}}'
$callRaw = Invoke-WebRequest "$base/mcp" -Method POST -ContentType "application/json" -Body $callBody -Headers @{"Mcp-Session-Id"=$sid} -UseBasicParsing
$callResp = $callRaw.Content | ConvertFrom-Json
$echoText = $callResp.result.content[0].text
if ($echoText -ne "echo: hello from smoke test") { throw "echo returned unexpected: $echoText" }
Write-Host "    PASS: $echoText" -ForegroundColor Green

# 6. Reject re-initialization on same session
Write-Host "`n[6] Reject re-initialization..." -ForegroundColor Yellow
$reinitBody = '{"jsonrpc":"2.0","id":4,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"smoke-test","version":"1.0"}}}'
$reinitRaw = Invoke-WebRequest "$base/mcp" -Method POST -ContentType "application/json" -Body $reinitBody -Headers @{"Mcp-Session-Id"=$sid} -UseBasicParsing
$reinitResp = $reinitRaw.Content | ConvertFrom-Json
if ($reinitResp.error.code -ne -32600) { throw "expected re-init rejection, got: $($reinitRaw.Content)" }
Write-Host "    PASS: re-initialization rejected (code=$($reinitResp.error.code))" -ForegroundColor Green

# 7. Uninitialised session rejects methods
Write-Host "`n[7] Uninitialised session rejects tools/list..." -ForegroundColor Yellow
$listBody2 = '{"jsonrpc":"2.0","id":5,"method":"tools/list"}'
$listResp2 = Invoke-RestMethod "$base/mcp" -Method POST -ContentType "application/json" -Body $listBody2
if ($listResp2.error.code -ne -32600) { throw "expected 'not initialized' error" }
Write-Host "    PASS: uninitialised session correctly rejected (code=$($listResp2.error.code))" -ForegroundColor Green

# 8. Invalid JSON
Write-Host "`n[8] Invalid JSON..." -ForegroundColor Yellow
$badBody = '{"jsonrpc":"2.0", invalid}'
$badResp = Invoke-RestMethod "$base/mcp" -Method POST -ContentType "application/json" -Body $badBody
if ($badResp.error.code -ne -32700) { throw "expected parse error" }
Write-Host "    PASS: parse error returned (code=$($badResp.error.code))" -ForegroundColor Green

# 9. Empty body
Write-Host "`n[9] Empty body..." -ForegroundColor Yellow
$emptyResp = Invoke-RestMethod "$base/mcp" -Method POST -ContentType "application/json" -Body ""
if ($emptyResp.error.code -ne -32600) { throw "expected invalid request error" }
Write-Host "    PASS: empty body rejected (code=$($emptyResp.error.code))" -ForegroundColor Green

# 10. Unknown tool returns tool-level error (isError=true)
Write-Host "`n[10] Unknown tool..." -ForegroundColor Yellow
$unknownBody = '{"jsonrpc":"2.0","id":6,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"smoke-test","version":"1.0"}}}'
$unknownInit = Invoke-WebRequest "$base/mcp" -Method POST -ContentType "application/json" -Body $unknownBody -UseBasicParsing
$sid2 = "$($unknownInit.Headers['Mcp-Session-Id'])"
$unknownCallBody = '{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"nonexistent","arguments":{}}}'
$unknownRaw = Invoke-WebRequest "$base/mcp" -Method POST -ContentType "application/json" -Body $unknownCallBody -Headers @{"Mcp-Session-Id"=$sid2} -UseBasicParsing
$unknownResp = $unknownRaw.Content | ConvertFrom-Json
if ($unknownResp.result.isError -ne $true) { throw "expected isError=true, got: $($unknownRaw.Content)" }
Write-Host "    PASS: unknown tool returned isError=true" -ForegroundColor Green

Write-Host "`n=== All 10 smoke tests passed! ===" -ForegroundColor Green
