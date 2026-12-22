$ErrorActionPreference = "Stop"
# PowerShell 7+: do not treat native stderr (docker/go) as terminating errors.
if ($PSVersionTable.PSVersion.Major -ge 7) {
  $PSNativeCommandUseErrorActionPreference = $false
}

function Info($msg) { Write-Host ("[StarAI] " + $msg) -ForegroundColor Cyan }
function Warn($msg) { Write-Host ("[StarAI] " + $msg) -ForegroundColor Yellow }
function Fail($msg) {
  Write-Host ("[StarAI] " + $msg) -ForegroundColor Red
  exit 1
}

# Piped Compose output repeats every layer on each screen refresh. Track layers
# separately so interleaved downloads don't flood the PowerShell console.
function Format-StarAIDockerProgress([string]$Line, [hashtable]$Layers, [datetime]$Now) {
  if ($Line -notmatch '^\s*([0-9a-f]{12,64})\s+(Downloading|Extracting)\s+(?:\[[^]]*\]\s*)?([\d.]+\s*[a-z]*\s*/\s*[\d.]+\s*[a-z]*)\s*$') {
    return $Line
  }
  $layer = $Matches[1]
  $stage = $Matches[2]
  $amount = $Matches[3]
  $last = $Layers[$layer]
  if ($last -and $last.Stage -eq $stage) {
    $elapsed = ($Now - $last.Time).TotalSeconds
    if ($amount -eq $last.Amount) {
      if ($elapsed -lt 60) { return }
      $last.Time = $Now
      return "[StarAI] Waiting for Docker: $layer $stage $amount (unchanged for 60s)"
    }
    if ($elapsed -lt 3) { return }
  }
  $Layers[$layer] = @{ Stage = $stage; Amount = $amount; Time = $Now }
  return "$layer $stage $amount"
}

# Docker / go / pnpm often write progress to stderr; with $ErrorActionPreference=Stop that looks like a fatal error.
function Invoke-External([scriptblock]$Command, [switch]$DockerProgress) {
  $prev = $ErrorActionPreference
  $ErrorActionPreference = "Continue"
  if ($DockerProgress) { $layers = @{} }
  try {
    & $Command 2>&1 | ForEach-Object {
      $line = $_
      if ($line -is [System.Management.Automation.ErrorRecord]) {
        $line = $line.ToString()
      }
      if ($DockerProgress) {
        $line = Format-StarAIDockerProgress $line $layers ([datetime]::UtcNow)
      }
      if ($null -ne $line) { Write-Host $line }
    }
    return $LASTEXITCODE
  } finally {
    $ErrorActionPreference = $prev
  }
}

function Test-PortListening([int]$Port) {
  $client = $null
  try {
    $client = New-Object System.Net.Sockets.TcpClient
    $iar = $client.BeginConnect("127.0.0.1", $Port, $null, $null)
    if (-not $iar.AsyncWaitHandle.WaitOne(400)) { return $false }
    $client.EndConnect($iar)
    return $client.Connected
  } catch {
    return $false
  } finally {
    if ($client) { $client.Close() }
  }
}

function Test-PostgresReady([string]$ComposeFile) {
  $prev = $ErrorActionPreference
  $ErrorActionPreference = "Continue"
  try {
    & docker compose -f $ComposeFile exec -T postgres pg_isready -U starai -d starai *> $null
    return $LASTEXITCODE -eq 0
  } finally {
    $ErrorActionPreference = $prev
  }
}

function Wait-HttpOk([string]$Url, [int]$Retries = 30, [int]$DelayMs = 1000) {
  for ($i = 0; $i -lt $Retries; $i++) {
    try {
      $resp = Invoke-WebRequest -Uri $Url -UseBasicParsing -TimeoutSec 3
      if ($resp.StatusCode -ge 200 -and $resp.StatusCode -lt 500) { return $true }
    } catch {
      # keep waiting
    }
    Start-Sleep -Milliseconds $DelayMs
  }
  return $false
}

function Test-ServiceHealthy([string]$Name, [int]$Port, [string]$Url) {
  if (-not (Test-PortListening $Port)) {
    return $false
  }
  return Wait-HttpOk -Url $Url -Retries 2 -DelayMs 400
}

function Test-StarAIWorkerRunning {
  $workerDir = (Join-Path $Root "services/worker").ToLowerInvariant()
  try {
    return [bool](Get-CimInstance Win32_Process -ErrorAction Stop | Where-Object {
      $_.CommandLine -and
      $_.CommandLine.ToLowerInvariant().Contains($workerDir) -and
      $_.CommandLine -match "go\s+run\s+\./cmd/worker"
    } | Select-Object -First 1)
  } catch {
    Warn "Unable to inspect the existing Worker process: $($_.Exception.Message)"
    return $false
  }
}

function Stop-StarAIFrontendProcesses([string]$AppDirName) {
  $targetDir = (Join-Path $Root "apps/$AppDirName").ToLowerInvariant()
  $stopped = $false
  try {
    $candidates = Get-CimInstance Win32_Process -ErrorAction Stop |
      Where-Object {
        $_.CommandLine -and
        $_.ProcessId -ne $PID -and
        $_.Name -match "^(node|pnpm|powershell|pwsh)(\.exe)?$" -and
        $_.CommandLine.ToLowerInvariant().Contains($targetDir) -and
        (
          $_.CommandLine -match "next\s+dev" -or
          $_.CommandLine -match "pnpm(\.cmd)?\s+dev"
        )
      }
    foreach ($proc in $candidates) {
      try {
        Stop-Process -Id $proc.ProcessId -Force -ErrorAction Stop
        Info "Stopped stale $AppDirName dev process PID $($proc.ProcessId)"
        $stopped = $true
      } catch {
        Warn "Failed to stop stale $AppDirName process PID $($proc.ProcessId): $($_.Exception.Message)"
      }
    }
  } catch {
    Warn "Unable to inspect stale $AppDirName dev processes: $($_.Exception.Message)"
  }
  return $stopped
}

function Start-StarAIServiceWindow([string]$Title, [string]$WorkingDir, [string]$Command) {
  $goproxy = if ($env:GOPROXY) { $env:GOPROXY } else { "https://goproxy.cn|https://proxy.golang.org|direct" }
  $logDir = Join-Path $Root ".artifacts/dev"
  New-Item -ItemType Directory -Force -Path $logDir | Out-Null
  $logName = Split-Path -Leaf $WorkingDir
  $stdout = Join-Path $logDir "$logName.log"
  $stderr = Join-Path $logDir "$logName.err.log"
  $inner = "`$env:GOPROXY='$($goproxy.Replace("'", "''"))'; Set-Location '$($WorkingDir.Replace("'", "''"))'; $Command; exit `$LASTEXITCODE"
  $process = Start-Process powershell -WindowStyle Hidden -WorkingDirectory $WorkingDir -ArgumentList "-NoProfile","-NonInteractive","-Command",$inner -RedirectStandardOutput $stdout -RedirectStandardError $stderr -PassThru
  Info "Launched $Title (PID $($process.Id)); logs: $stdout / $stderr"
}

function Enable-StarAILocalFFmpeg([string]$RepoRoot) {
  $configured = [Environment]::GetEnvironmentVariable("FFMPEG_PATH", "Process")
  if ($configured) {
    $candidate = $configured
    if (Test-Path -LiteralPath $candidate -PathType Container) {
      $candidate = Join-Path $candidate "ffmpeg.exe"
    }
    if (Test-Path -LiteralPath $candidate -PathType Leaf) {
      $env:FFMPEG_PATH = (Resolve-Path -LiteralPath $candidate).Path
      $env:PATH = (Split-Path -Parent $env:FFMPEG_PATH) + [IO.Path]::PathSeparator + $env:PATH
      Info "FFmpeg ready: $env:FFMPEG_PATH"
      return $true
    }
    Warn "FFMPEG_PATH points to a missing file: $configured"
  }

  $systemFFmpeg = Get-Command ffmpeg -ErrorAction SilentlyContinue
  if ($systemFFmpeg -and $systemFFmpeg.Source) {
    $env:FFMPEG_PATH = $systemFFmpeg.Source
    Info "FFmpeg ready: $env:FFMPEG_PATH"
    return $true
  }

  $toolDir = Join-Path $RepoRoot ".tools/ffmpeg"
  $localFFmpeg = Join-Path $toolDir "ffmpeg.exe"
  if (Test-Path -LiteralPath $localFFmpeg -PathType Leaf) {
    $env:FFMPEG_PATH = $localFFmpeg
    $env:PATH = $toolDir + [IO.Path]::PathSeparator + $env:PATH
    Info "FFmpeg ready: $env:FFMPEG_PATH"
    return $true
  }

  Info "FFmpeg not found; downloading the local media tool (first run only)"
  $archive = Join-Path ([IO.Path]::GetTempPath()) ("starai-ffmpeg-" + [Guid]::NewGuid().ToString("N") + ".zip")
  $checksumFile = $archive + ".sha256"
  $extractDir = Join-Path ([IO.Path]::GetTempPath()) ("starai-ffmpeg-" + [Guid]::NewGuid().ToString("N"))
  $archiveName = "ffmpeg-master-latest-win64-gpl.zip"
  try {
    New-Item -ItemType Directory -Force -Path $toolDir | Out-Null
    Invoke-WebRequest `
      -Uri ("https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/" + $archiveName) `
      -OutFile $archive `
      -UseBasicParsing `
      -TimeoutSec 600
    Invoke-WebRequest `
      -Uri "https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/checksums.sha256" `
      -OutFile $checksumFile `
      -UseBasicParsing `
      -TimeoutSec 60
    $checksumLine = Get-Content -LiteralPath $checksumFile -Encoding UTF8 |
      Where-Object { $_ -match [Regex]::Escape($archiveName) + '$' } |
      Select-Object -First 1
    if (-not $checksumLine) {
      throw "FFmpeg release checksum is unavailable"
    }
    $expectedHash = ([string]$checksumLine -split '\s+')[0].Trim().ToLowerInvariant()
    $actualHash = (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($expectedHash -ne $actualHash) {
      throw "FFmpeg archive checksum verification failed"
    }
    Expand-Archive -LiteralPath $archive -DestinationPath $extractDir -Force
    $downloadedFFmpeg = Get-ChildItem -LiteralPath $extractDir -Filter "ffmpeg.exe" -Recurse -File |
      Select-Object -First 1
    if (-not $downloadedFFmpeg) {
      throw "downloaded archive does not contain ffmpeg.exe"
    }
    Copy-Item -LiteralPath $downloadedFFmpeg.FullName -Destination $localFFmpeg -Force
    $downloadedFFprobe = Get-ChildItem -LiteralPath $extractDir -Filter "ffprobe.exe" -Recurse -File |
      Select-Object -First 1
    if ($downloadedFFprobe) {
      Copy-Item -LiteralPath $downloadedFFprobe.FullName -Destination (Join-Path $toolDir "ffprobe.exe") -Force
    }
    $env:FFMPEG_PATH = $localFFmpeg
    $env:PATH = $toolDir + [IO.Path]::PathSeparator + $env:PATH
    Info "FFmpeg installed for this project: $env:FFMPEG_PATH"
    return $true
  } catch {
    Warn "FFmpeg automatic download failed: $($_.Exception.Message)"
    Warn "Image/video generation remains available, but AI comic and canvas media composition will be unavailable."
    Warn "You can set FFMPEG_PATH in .env.local and run this script again."
    return $false
  } finally {
    if (Test-Path -LiteralPath $archive -PathType Leaf) {
      Remove-Item -LiteralPath $archive -Force -ErrorAction SilentlyContinue
    }
    if (Test-Path -LiteralPath $checksumFile -PathType Leaf) {
      Remove-Item -LiteralPath $checksumFile -Force -ErrorAction SilentlyContinue
    }
    if (Test-Path -LiteralPath $extractDir -PathType Container) {
      Remove-Item -LiteralPath $extractDir -Recurse -Force -ErrorAction SilentlyContinue
    }
  }
}

$BackendOnly = $false
if ($args -contains "-BackendOnly") { $BackendOnly = $true }

$Root = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
Set-Location $Root

Info "Repo: $Root"

# Go module proxy: default proxy.golang.org is often unreachable in CN networks.
if (-not $env:GOPROXY) {
  $env:GOPROXY = "https://goproxy.cn|https://proxy.golang.org|direct"
  Info "GOPROXY not set; using $env:GOPROXY"
}

# 0) Load local development configuration into this process. Every service
# launched below inherits these values, so .env.local is the single source of
# truth for local development. .env remains a compatibility fallback only.
$localEnv = Join-Path $Root ".env.local"
$fallbackEnv = Join-Path $Root ".env"
$envFile = if (Test-Path $localEnv) { $localEnv } elseif (Test-Path $fallbackEnv) { $fallbackEnv } else { $null }
if ($envFile) {
  foreach ($line in Get-Content -Encoding UTF8 $envFile) {
    $text = [string]$line
    if ([string]::IsNullOrWhiteSpace($text) -or $text.TrimStart().StartsWith("#") -or -not $text.Contains("=")) { continue }
    $parts = $text.Split(@("="), 2, [System.StringSplitOptions]::None)
    $key = $parts[0].Trim()
    $value = $parts[1].Trim()
    if (($value.StartsWith('"') -and $value.EndsWith('"')) -or ($value.StartsWith("'") -and $value.EndsWith("'"))) {
      $value = $value.Substring(1, $value.Length - 2)
    }
    if ($key) { [Environment]::SetEnvironmentVariable($key, $value, "Process") }
  }
  Info "Loaded local environment from $([IO.Path]::GetFileName($envFile))"
} else {
  Warn "No .env.local or .env found; services will use development defaults"
}

function Get-StarAIDevPort([string]$Name, [int]$Default) {
  $value = [Environment]::GetEnvironmentVariable($Name, "Process")
  if (-not $value) { return $Default }
  $port = 0
  if (-not [int]::TryParse($value, [ref]$port) -or $port -lt 1 -or $port -gt 65535) {
    Fail "Invalid $Name port: $value"
  }
  return $port
}
$webPort = Get-StarAIDevPort "WEB_PORT" 3000
$adminPort = Get-StarAIDevPort "ADMIN_PORT" 3001
$apiPort = Get-StarAIDevPort "API_PORT" 8080
$mockPort = Get-StarAIDevPort "MOCK_PORT" 3002
$devHost = if ($env:DEV_HOST) { $env:DEV_HOST } else { "localhost" }

# AI comic and infinite-canvas composition require FFmpeg. Keep it local to
# this repository so local one-click startup does not require a system install.
[void](Enable-StarAILocalFFmpeg -RepoRoot $Root)

# 1) Start infra (Postgres/Redis/MinIO)
Info "Starting Docker infrastructure (project $env:COMPOSE_PROJECT_NAME)"
if ((Invoke-External { docker version }) -ne 0) {
  Fail "Docker CLI not available. Please install/start Docker Desktop first."
}

# Docker context on Windows can be wrong (desktop-linux pipe missing). Ensure we use default engine.
try {
  $prev = $ErrorActionPreference
  $ErrorActionPreference = "Continue"
  $ctx = (docker context show 2>$null).Trim()
  $ErrorActionPreference = $prev
  if ($ctx -and $ctx -ne "default") {
    Warn "Docker context is '$ctx' (switching to 'default')"
    Invoke-External { docker context use default } | Out-Null
  }
} catch {
  # ignore
}

$composeFile = Join-Path $Root "infra/docker/docker-compose.yml"
$infraServices = @("postgres", "redis", "minio")
$composeProfileArgs = @()
$searxngEnabled = $env:SEARXNG_ENABLED -eq "true" -or $env:SEARXNG_ENABLED -eq "1"
if ($searxngEnabled) {
  $infraServices += "searxng"
  $composeProfileArgs = @("--profile", "search")
} else {
  Invoke-External { docker compose -f $composeFile --profile search stop searxng } | Out-Null
}
Info "Starting $($infraServices -join ', '). Docker downloads missing image layers before starting containers."
if ((Invoke-External { & docker compose -f $composeFile @composeProfileArgs up -d @infraServices } -DockerProgress) -ne 0) {
  Fail "Docker compose failed. Make sure Docker Desktop is running and can pull images, then re-run this script."
}
if ($searxngEnabled) {
  $searxngPort = if ($env:SEARXNG_BIND_PORT) { $env:SEARXNG_BIND_PORT } else { "8888" }
  Info "Waiting for optional SearXNG"
  if (-not (Wait-HttpOk -Url "http://127.0.0.1:$searxngPort/healthz" -Retries 60 -DelayMs 1000)) {
    Invoke-External { docker compose -f $composeFile --profile search logs --tail=80 searxng } | Out-Null
    Fail "SearXNG failed its health check."
  }
}

# wait for postgres readiness. A fresh volume can open port 5432 before init scripts are fully ready.
Info "Waiting for Postgres readiness"
$ok = $false
for ($i = 0; $i -lt 80; $i++) {
  $ok = Test-PostgresReady $composeFile
  if ($ok) { break }
  Start-Sleep -Milliseconds 750
}
if (-not $ok) {
  Warn "Postgres did not become ready. Recent logs:"
  Invoke-External { docker compose -f $composeFile logs --tail=80 postgres } | Out-Null
  Fail "Postgres is not ready. If Docker just started, wait a bit and retry; otherwise check the logs above."
}

# 2) Download Go deps + run migrations (seeds data)
Info "Downloading Go modules (api / worker / mock-new-api)"
foreach ($svc in @("api", "worker", "mock-new-api")) {
  Push-Location (Join-Path $Root "services/$svc")
  if ((Invoke-External { go mod download }) -ne 0) {
    Pop-Location
    Fail "Go module download failed for services/$svc. Check network or set GOPROXY (e.g. https://goproxy.cn|https://proxy.golang.org|direct)."
  }
  Pop-Location
}

Info "Running DB migrations"
Push-Location (Join-Path $Root "services/api")
if ((Invoke-External { go run ./cmd/migrate up }) -ne 0) {
  Pop-Location
  Fail "DB migrations failed. Verify DATABASE_URL and POSTGRES_BIND_PORT in .env.local."
}
Pop-Location

# Correct the initial seed URL for a checkout using custom development ports.
# Preserve a site address that an administrator has already customized.
if ($env:APP_ENV -ne "production" -and ($webPort -ne 3000 -or $devHost -ne "localhost")) {
  $siteUrl = ("http://$($devHost):$webPort").Replace("'", "''")
  $siteSql = "UPDATE system_configs SET value = to_jsonb('$siteUrl'::text) WHERE key = 'site_base_url' AND value #>> '{}' IN ('http://localhost:3000', 'http://127.0.0.1:3000');"
  if ((Invoke-External { docker compose -f $composeFile exec -T postgres psql -v ON_ERROR_STOP=1 -U starai -d starai -c $siteSql }) -ne 0) {
    Fail "Could not initialize the local frontend address."
  }
}

# 3) Install JS deps (best effort)
if ($BackendOnly) {
  Info "BackendOnly enabled: skip pnpm install / web/admin"
  Info "Launching backend services (logs: .artifacts/dev)"
  Start-StarAIServiceWindow "Mock NEW API (:$mockPort)" (Join-Path $Root "services/mock-new-api") "`$env:PORT='$mockPort'; go run ./cmd/mock"
  Start-StarAIServiceWindow "API (:$apiPort)" (Join-Path $Root "services/api") "go run ./cmd/api"
  if (Test-StarAIWorkerRunning) {
    Warn "Worker already running - reusing existing process"
  } else {
    Start-StarAIServiceWindow "Worker" (Join-Path $Root "services/worker") "go run ./cmd/worker"
  }
  Info "Done."
  Info "API:   http://$($devHost):$apiPort"
  Info "Mock:  http://$($devHost):$mockPort"
  Info "MinIO: http://$($devHost):$(Get-StarAIDevPort "MINIO_CONSOLE_BIND_PORT" 9001)"
  exit 0
}

# Ensure pnpm is available (Node 20+ ships corepack).
if (-not (Get-Command pnpm -ErrorAction SilentlyContinue)) {
  Info "pnpm not found; enabling via corepack"
  corepack enable | Out-Null
  if (-not (Get-Command pnpm -ErrorAction SilentlyContinue)) {
    Fail "pnpm is not installed. Run: corepack enable && corepack prepare pnpm@latest --activate"
  }
}

Info "Installing pnpm deps"
$env:CI = "true"
if ((Invoke-External { pnpm install }) -ne 0) {
  Warn "pnpm install failed (exit $LASTEXITCODE). If EPERM on Windows: close dev servers/IDE locks, then run: Remove-Item -Recurse -Force node_modules; pnpm install"
  Fail "pnpm install failed."
}

# 4) Start long-running services in separate PowerShell windows
Info "Launching services (logs: .artifacts/dev)"
$servicePorts = @{
  "Mock NEW API" = $mockPort
  "API"          = $apiPort
  "Web"          = $webPort
  "Admin"        = $adminPort
}
$serviceHealth = @{
  "Mock NEW API" = "http://$($devHost):$mockPort/health"
  "API"          = "http://$($devHost):$apiPort/health"
  "Web"          = "http://$($devHost):$webPort"
  "Admin"        = "http://$($devHost):$adminPort"
}
foreach ($name in $servicePorts.Keys) {
  $port = $servicePorts[$name]
  $url = $serviceHealth[$name]
  if (Test-PortListening $port) {
    if ($url -and (Test-ServiceHealthy -Name $name -Port $port -Url $url)) {
      Warn "$name port $port already in use - reusing existing healthy process"
    } else {
      Warn "$name port $port is occupied, but $url is not healthy yet"
      if ($name -eq "Web") {
        if (Stop-StarAIFrontendProcesses -AppDirName "web") {
          Start-Sleep -Milliseconds 800
        } else {
          Warn "Could not auto-stop the stale Web process; close the old web dev window if port $webPort stays occupied"
        }
      } elseif ($name -eq "Admin") {
        if (Stop-StarAIFrontendProcesses -AppDirName "admin") {
          Start-Sleep -Milliseconds 800
        } else {
          Warn "Could not auto-stop the stale Admin process; close the old admin dev window if port $adminPort stays occupied"
        }
      } else {
        Warn "You may need to stop the stale process first"
      }
    }
  }
}

if (-not (Test-PortListening $mockPort)) {
  Start-StarAIServiceWindow "Mock NEW API (:$mockPort)" (Join-Path $Root "services/mock-new-api") "`$env:PORT='$mockPort'; go run ./cmd/mock"
}
if (-not (Test-PortListening $apiPort)) {
  Start-StarAIServiceWindow "API (:$apiPort)" (Join-Path $Root "services/api") "go run ./cmd/api"
}
if (Test-StarAIWorkerRunning) {
  Warn "Worker already running - reusing existing process"
} else {
  Start-StarAIServiceWindow "Worker" (Join-Path $Root "services/worker") "go run ./cmd/worker"
}
if (-not (Test-PortListening $webPort)) {
  Start-StarAIServiceWindow "Web (:$webPort)" (Join-Path $Root "apps/web") "pnpm exec next dev -p $webPort"
}
if (-not (Test-PortListening $adminPort)) {
  Start-StarAIServiceWindow "Admin (:$adminPort)" (Join-Path $Root "apps/admin") "pnpm exec next dev -p $adminPort"
}

Info "Waiting for services to become reachable..."
$checks = @(
  @{ Name = "Web";   Url = "http://$($devHost):$webPort" },
  @{ Name = "Admin"; Url = "http://$($devHost):$adminPort" },
  @{ Name = "API";   Url = "http://$($devHost):$apiPort/health" },
  @{ Name = "Mock";  Url = "http://$($devHost):$mockPort/health" }
)
$failedServices = @()
foreach ($c in $checks) {
  if (Wait-HttpOk $c.Url) {
    Info "$($c.Name) ready: $($c.Url)"
  } else {
    $failedServices += $c.Name
    Warn "$($c.Name) not reachable yet: $($c.Url) - check .artifacts/dev/*.err.log"
  }
}
if (-not (Test-StarAIWorkerRunning)) { $failedServices += "Worker" }
if ($failedServices.Count) { Fail "Startup failed: $($failedServices -join ', '). Check .artifacts/dev/*.err.log" }

Info "Done."
Info "Web:   http://$($devHost):$webPort"
Info "Admin: http://$($devHost):$adminPort"
Info "API:   http://$($devHost):$apiPort"
Info "Mock:  http://$($devHost):$mockPort"
Info "MinIO: http://$($devHost):$(Get-StarAIDevPort "MINIO_CONSOLE_BIND_PORT" 9001)"
