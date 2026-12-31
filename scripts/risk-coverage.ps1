$ErrorActionPreference = "Stop"

$vars = @("HYDRO_TEST_POSTGRES_URL", "HYDRO_TEST_MYSQL_URL", "HYDRO_TEST_REDIS_URL", "HYDRO_TEST_POSTGRES_DSN", "HYDRO_TEST_S3_ENDPOINT")
$saved = @{}
foreach ($v in $vars) {
    $saved[$v] = [Environment]::GetEnvironmentVariable($v, "Process")
    Remove-Item "Env:$v" -ErrorAction SilentlyContinue
}
try {
    & go run ./tools/testguard -coverage
    if ($LASTEXITCODE -ne 0) { throw "testguard coverage failed with exit code $LASTEXITCODE" }
} finally {
    foreach ($v in $vars) {
        if ($null -ne $saved[$v]) {
            [Environment]::SetEnvironmentVariable($v, $saved[$v], "Process")
        }
    }
}
