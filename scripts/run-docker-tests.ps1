param(
    [string]$Image = $(if ($env:MIDDEN_TEST_IMAGE) { $env:MIDDEN_TEST_IMAGE } else { "midden-test:local" }),
    [string[]]$TestArgs = @()
)

$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $PSScriptRoot
$Engine = if (Get-Command docker -ErrorAction SilentlyContinue) { "docker" } elseif (Get-Command podman -ErrorAction SilentlyContinue) { "podman" } else { throw "Neither docker nor podman found on PATH" }

& $Engine build -f (Join-Path $Root "Dockerfile.test") -t $Image $Root
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$ArgString = ($TestArgs | ForEach-Object { "'$($_ -replace "'", "'\''")'" }) -join " "
$Cmd = "mkdir -p /workspace && tar -C /src -cf - . | tar -C /workspace -xf - && cd /workspace && python -B scripts/run-docker-tests.py $ArgString"
& $Engine run --rm -v "${Root}:/src:ro" $Image bash -c $Cmd
exit $LASTEXITCODE
