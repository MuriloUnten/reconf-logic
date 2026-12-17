# Diagnostico cru do protocolo TCP do Chess_HW, sem passar pelo client Go.
# Uso: .\diag_chess_tcp.ps1 -IP 10.3.2.175 -Port 2000
param(
    [Parameter(Mandatory=$true)][string]$IP,
    [int]$Port = 2000
)

function Send-Line($writer, $reader, $line) {
    Write-Host ">> $line"
    $writer.WriteLine($line)
    $resp = $reader.ReadLine()
    Write-Host "<< $resp"
    return $resp
}

$client = New-Object System.Net.Sockets.TcpClient($IP, $Port)
$stream = $client.GetStream()
$writer = New-Object System.IO.StreamWriter($stream)
$writer.NewLine = "`n"
$writer.AutoFlush = $true
$reader = New-Object System.IO.StreamReader($stream)

Write-Host "=== Teste 1: NEW seguido de d2d4 ==="
Send-Line $writer $reader "NEW" | Out-Null
Send-Line $writer $reader "MOVE d2d4" | Out-Null

Write-Host ""
Write-Host "=== Teste 2: NEW de novo, e2e4 (pra comparar) ==="
Send-Line $writer $reader "NEW" | Out-Null
Send-Line $writer $reader "MOVE e2e4" | Out-Null

Write-Host ""
Write-Host "=== Teste 3: NEW de novo, d2d3 (empurrao simples, nao duplo) ==="
Send-Line $writer $reader "NEW" | Out-Null
Send-Line $writer $reader "MOVE d2d3" | Out-Null

Write-Host ""
Write-Host "=== Teste 4: NEW de novo, a2a4 (duplo em outro arquivo) ==="
Send-Line $writer $reader "NEW" | Out-Null
Send-Line $writer $reader "MOVE a2a4" | Out-Null

Write-Host ""
Write-Host "=== Teste 5: NEW de novo, cavalo g1f3 (nao e peao) ==="
Send-Line $writer $reader "NEW" | Out-Null
Send-Line $writer $reader "MOVE g1f3" | Out-Null

$client.Close()
