$ErrorActionPreference = "Stop"
$startupTokens = $null
$startupErrors = $null
$Root = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$startupAst = [System.Management.Automation.Language.Parser]::ParseFile((Join-Path $PSScriptRoot "dev.ps1"), [ref]$startupTokens, [ref]$startupErrors)
if ($startupErrors.Count) { throw "Startup script has syntax errors" }
foreach ($name in @("Info", "Warn", "Format-StarAIDockerProgress", "Invoke-External", "Test-PortListening", "Get-StarAIDevPort", "Start-StarAIServiceWindow")) {
  $functionNode = $startupAst.FindAll({ param($node) $node -is [System.Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -eq $name }, $false)[0]
  Invoke-Expression $functionNode.Extent.Text
}

$listener = New-Object System.Net.Sockets.TcpListener([System.Net.IPAddress]::Loopback, 0)
try {
  $listener.Start()
  $probePort = $listener.LocalEndpoint.Port
  if (-not (Test-PortListening $probePort)) { throw "Listening port was not detected" }
} finally { $listener.Stop() }
if (Test-PortListening $probePort) { throw "Closed port was reported as listening" }

$script:progressSeen = $false
function Write-Host { param($Object, $ForegroundColor) if ([string]$Object -eq "first-progress") { $script:progressSeen = $true } }
$exitCode = Invoke-External {
  Write-Output "first-progress"
  if (-not $script:progressSeen) { throw "Progress was buffered until command completion" }
  & $env:ComSpec /d /c "exit 7"
}
if ($exitCode -ne 7) { throw "Native exit code was lost: $exitCode" }

$script:dockerLines = @()
function Write-Host { param($Object, $ForegroundColor) $script:dockerLines += [string]$Object }
$first = " 7a8eb5c0fa20 Downloading [====>   ]   36.7MB/56.31MB"
$second = "f13777ce9bf7 Downloading [=>      ]  12.58MB/114.2MB"
$exitCode = Invoke-External {
  Write-Output $first, $second, $first, $second, "7a8eb5c0fa20 Extracting [>   ] 1MB/56.31MB", "7a8eb5c0fa20 Pull complete"
  & $env:ComSpec /d /c "echo pull failed 1>&2 & exit 9"
} -DockerProgress
if ($exitCode -ne 9 -or $script:dockerLines.Count -ne 5 -or
    $script:dockerLines[0] -ne "7a8eb5c0fa20 Downloading 36.7MB/56.31MB" -or
    $script:dockerLines[1] -notmatch "f13777ce9bf7" -or $script:dockerLines[2] -notmatch "Extracting" -or
    $script:dockerLines[3] -notmatch "Pull complete" -or $script:dockerLines[4] -notmatch "pull failed") {
  throw "Unexpected Docker output or exit code $exitCode ($script:dockerLines)"
}
$layers = @{}
$now = [datetime]::UtcNow
$next = $first.Replace("36.7MB", "37.7MB")
$null = Format-StarAIDockerProgress $first $layers $now
if (Format-StarAIDockerProgress $next $layers $now.AddSeconds(1)) { throw "Rapid progress was not throttled" }
if ((Format-StarAIDockerProgress $next $layers $now.AddSeconds(3)) -notmatch "37.7MB") { throw "Progress update missing" }
if ((Format-StarAIDockerProgress $next $layers $now.AddSeconds(63)) -notmatch "Waiting for Docker") { throw "Slow pull notice missing" }
if (Format-StarAIDockerProgress $next $layers $now.AddSeconds(64)) { throw "Slow pull notice repeated too soon" }

$script:launchOptions = $null
function Start-Process {
  param($FilePath, $WindowStyle, $WorkingDirectory, $ArgumentList, $RedirectStandardOutput, $RedirectStandardError, [switch]$PassThru)
  $script:launchOptions = $PSBoundParameters
  return [pscustomobject]@{ Id = 123 }
}
Start-StarAIServiceWindow "Worker" (Join-Path $Root "services/worker") "go run ./cmd/worker"
if ($script:launchOptions.WindowStyle -ne "Hidden") { throw "Service launch must stay in the background" }
if ($script:launchOptions.ArgumentList -contains "-NoExit") { throw "Failed service must not leave an idle shell" }
if (-not $script:launchOptions.RedirectStandardError.EndsWith("worker.err.log")) { throw "Service error log is missing" }
if (-not $script:launchOptions.RedirectStandardOutput.EndsWith("worker.log")) { throw "Service output log is missing" }

function Wait-HttpOk { param($Url) return $Url -notmatch ":8080/" }
function Test-StarAIWorkerRunning { return $false }
function Fail { param($Message) throw $Message }
$devHost = "127.0.0.1"
$webPort = 3100
$adminPort = 3101
$apiPort = 8080
$mockPort = 3102
if ((Get-StarAIDevPort "STARAI_TEST_DEV_PORT" 3100) -ne 3100) { throw "Default development port missing" }
try {
  [Environment]::SetEnvironmentVariable("STARAI_TEST_DEV_PORT", "8180", "Process")
  if ((Get-StarAIDevPort "STARAI_TEST_DEV_PORT" 8080) -ne 8180) { throw "Configured development port ignored" }
  foreach ($invalidPort in @("0", "65536", "invalid")) {
    [Environment]::SetEnvironmentVariable("STARAI_TEST_DEV_PORT", $invalidPort, "Process")
    try {
      Get-StarAIDevPort "STARAI_TEST_DEV_PORT" 8080 | Out-Null
      throw "Invalid development port was accepted"
    } catch {
      if ($_.Exception.Message -notmatch "^Invalid STARAI_TEST_DEV_PORT port:") { throw }
    }
  }
} finally { [Environment]::SetEnvironmentVariable("STARAI_TEST_DEV_PORT", $null, "Process") }
$startupStatements = $startupAst.EndBlock.Statements
$healthIndex = 0
while ($healthIndex -lt $startupStatements.Count -and $startupStatements[$healthIndex].Extent.Text -notmatch '^\$checks\s*=') { $healthIndex++ }
if ($healthIndex -eq $startupStatements.Count) { throw "Startup health checks were not found" }
$healthTail = ($startupStatements[$healthIndex..($startupStatements.Count - 1)] | ForEach-Object { $_.Extent.Text }) -join "`n"
try {
  Invoke-Expression $healthTail
  throw "Failed startup was reported as success"
} catch {
  if ($_.Exception.Message -notmatch "Startup failed: API, Worker") { throw }
}
Write-Output "PASS: startup syntax, open/closed ports, streamed progress, Docker layer updates, exit code, service logs and failed health checks"
