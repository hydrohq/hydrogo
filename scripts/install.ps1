# Install the hydro CLI on Windows without the Setup.exe (per-user, adds to PATH):
#   irm https://github.com/hydrohq/hydrogo/releases/latest/download/install.ps1 | iex
# Set $env:HYDRO_VERSION (for example v0.10.0) to pin a version.
# Set $env:HYDRO_INSTALL_GO='1' to install Go automatically if missing, or '0' to skip prompting.
$ErrorActionPreference = 'Stop'
$repo = 'hydrohq/hydrogo'
$version = if ($env:HYDRO_VERSION) { $env:HYDRO_VERSION } else { (Invoke-RestMethod "https://api.github.com/repos/$repo/releases/latest").tag_name }
$goVersion = if ($env:HYDRO_GO_VERSION) { $env:HYDRO_GO_VERSION } else { '1.27.5' }
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
$name = "hydrogo_${version}_windows_$arch"
$base = "https://github.com/$repo/releases/download/$version"
$tmp = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid())
New-Item -ItemType Directory $tmp | Out-Null

function Add-UserPathDir([string]$PathDir) {
  $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
  $entries = @()
  if ($userPath) { $entries = $userPath -split ';' }
  if ($entries -notcontains $PathDir) {
    $newPath = if ($userPath) { "$userPath;$PathDir" } else { $PathDir }
    [Environment]::SetEnvironmentVariable('Path', $newPath, 'User')
    Write-Host "Added $PathDir to your PATH. Open a new terminal to use it."
  }
}

function Install-GoToolchain([string]$GoVer, [string]$CpuArch, [string]$WorkDir) {
  $archive = "go${GoVer}.windows-${CpuArch}.zip"
  $url = "https://dl.google.com/go/$archive"
  Write-Host "Downloading Go $GoVer (windows/$CpuArch)..."
  Invoke-WebRequest $url -OutFile "$WorkDir\$archive"
  $expectedSha = (Invoke-RestMethod "$url.sha256").Trim().ToLower()
  $actualSha = (Get-FileHash "$WorkDir\$archive" -Algorithm SHA256).Hash.ToLower()
  if (-not $expectedSha -or $expectedSha -ne $actualSha) { throw 'Go checksum mismatch, aborting' }

  $installRoot = Join-Path $env:LOCALAPPDATA 'HydroGo'
  $goRoot = Join-Path $installRoot 'go'
  if (Test-Path $goRoot) { Remove-Item $goRoot -Recurse -Force }
  Expand-Archive "$WorkDir\$archive" -DestinationPath $installRoot -Force
  $goBinDir = Join-Path $goRoot 'bin'
  Add-UserPathDir $goBinDir
  $verText = & (Join-Path $goBinDir 'go.exe') version
  Write-Host "Installed Go $GoVer to $goRoot ($verText)"
}

function Set-CustomGoPath([string]$RawPath) {
  if ([string]::IsNullOrWhiteSpace($RawPath)) {
    Write-Host 'No path entered; skipping Go setup.'
    return
  }
  $resolved = $RawPath.Trim()
  if (Test-Path $resolved -PathType Container) {
    if (Test-Path (Join-Path $resolved 'go.exe')) {
      $resolved = Join-Path $resolved 'go.exe'
    } elseif (Test-Path (Join-Path $resolved 'bin\go.exe')) {
      $resolved = Join-Path $resolved 'bin\go.exe'
    }
  }
  if (-not (Test-Path $resolved -PathType Leaf)) {
    Write-Warning "go.exe not found at: $resolved"
    return
  }
  $verText = & $resolved version
  Write-Host "Using Go: $verText ($resolved)"
  $goDir = Split-Path -Parent $resolved
  Add-UserPathDir $goDir
  Write-Host "Tip: you can also pass --go-bin `"$resolved`" or set `$env:HYDRO_GO_BIN=`"$resolved`"."
}

try {
  Write-Host "Downloading HydroGo $version (windows/$arch)..."
  Invoke-WebRequest "$base/$name.zip" -OutFile "$tmp\$name.zip"
  Invoke-WebRequest "$base/SHA256SUMS" -OutFile "$tmp\SHA256SUMS"
  $expected = ((Get-Content "$tmp\SHA256SUMS" | Where-Object { $_ -match " \*?$([regex]::Escape($name)).zip$" }) -split '\s+')[0]
  $actual = (Get-FileHash "$tmp\$name.zip" -Algorithm SHA256).Hash.ToLower()
  if (-not $expected -or $expected -ne $actual) { throw 'checksum mismatch, aborting' }
  Expand-Archive "$tmp\$name.zip" -DestinationPath $tmp
  $dir = Join-Path $env:LOCALAPPDATA 'HydroGo\bin'
  New-Item -ItemType Directory $dir -Force | Out-Null
  Copy-Item "$tmp\$name\hydro.exe" "$dir\hydro.exe" -Force
  Add-UserPathDir $dir
  Write-Host "Installed $dir\hydro.exe"

  $existingGo = Get-Command go -ErrorAction SilentlyContinue
  if ($existingGo) {
    Write-Host "Go toolchain detected: $(& $existingGo.Source version)"
  } else {
    $fallbackGo = @((Join-Path $env:LOCALAPPDATA 'HydroGo\go\bin\go.exe'), 'C:\Program Files\Go\bin\go.exe') | Where-Object { Test-Path $_ -PathType Leaf } | Select-Object -First 1
    if ($fallbackGo) {
      Write-Host "Go toolchain found at $fallbackGo ($(& $fallbackGo version)), outside current PATH."
      Write-Host "Add $(Split-Path -Parent $fallbackGo) to PATH or set `$env:HYDRO_GO_BIN=`"$fallbackGo`"."
    } else {
      Write-Host "Go toolchain not found in PATH (only needed if you compile custom Go plugins with 'hydro build --with')."
      if ($env:HYDRO_INSTALL_GO -eq '1' -or $env:HYDRO_INSTALL_GO -eq 'true') {
        Install-GoToolchain $goVersion $arch $tmp
      } elseif ($env:HYDRO_INSTALL_GO -eq '0' -or $env:HYDRO_INSTALL_GO -eq 'false') {
        Write-Host "Skipped Go installation (HYDRO_INSTALL_GO=$($env:HYDRO_INSTALL_GO))."
      } elseif ($env:CI -or -not [Environment]::UserInteractive) {
        Write-Host "Tip: re-run with `$env:HYDRO_INSTALL_GO='1' to install Go automatically, or pass --go-bin / `$env:HYDRO_GO_BIN to 'hydro build'."
      } else {
        $choice = Read-Host "Choose Go setup: [1] Install Go $goVersion into $env:LOCALAPPDATA\HydroGo\go  [2] Enter custom go.exe path  [3] Skip [3]"
        if ($choice -eq '1') {
          Install-GoToolchain $goVersion $arch $tmp
        } elseif ($choice -eq '2') {
          $customPath = Read-Host 'Enter path to go.exe or its bin directory'
          Set-CustomGoPath $customPath
        } else {
          Write-Host "Skipped Go setup. Set `$env:HYDRO_INSTALL_GO='1' or pass --go-bin to 'hydro build' later."
        }
      }
    }
  }

  Write-Host 'Next: hydro serve (zero-config) or hydro new mysite --preset saas'
} finally {
  Remove-Item $tmp -Recurse -Force -ErrorAction SilentlyContinue
}
